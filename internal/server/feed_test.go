package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// fakeFeed plays an app built with the SDK change feed: its records are the
// export's own elements; a cursor names the state it was given at, and the
// changes since are the difference (deletions included).
type fakeFeed struct {
	states map[int]map[string]string // cursor n → kind/id → record
	next   int
	reset  bool   // the next "since" answers reset
	extra  string // a member added to every record (forbidden content test)
	asked  []string
	page   int // answer at most this many changes per page (0 = all)
}

func (f *fakeApps) feedOn(app string) *fakeFeed {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.feeds == nil {
		f.feeds = map[string]*fakeFeed{}
	}
	ff := &fakeFeed{states: map[int]map[string]string{}}
	f.feeds[app] = ff
	return ff
}

// exportBody is the app's whole export for the current person (f.mu held).
func (f *fakeApps) exportBody(app string) string {
	switch app {
	case "garage":
		return f.garageJSON(f.who)
	case "money":
		if raw := f.raw["money"][f.who]; raw != "" {
			return raw
		}
		return f.moneyJSON(f.who)
	}
	return f.raw[app][f.who]
}

func (f *fakeApps) serveFeed(w http.ResponseWriter, r *http.Request, app string) {
	ff := f.feeds[app]
	if ff == nil {
		http.NotFound(w, r)
		return
	}
	body := f.exportBody(app)
	spec := intake.Feeds[app]
	now := map[string]string{}
	var top map[string]json.RawMessage
	_ = json.Unmarshal([]byte(body), &top)
	meta := map[string]json.RawMessage{}
	for k, v := range top {
		if len(v) > 0 && v[0] != '[' {
			meta[k] = v
		}
	}
	handlers := map[string]intake.Handler{}
	for kind, path := range spec.Paths {
		handlers[path] = func(rec json.RawMessage) error {
			var ids struct {
				ID json.Number `json:"id"`
			}
			_ = json.Unmarshal(rec, &ids)
			if ff.extra != "" {
				rec = json.RawMessage(strings.TrimSuffix(string(rec), "}") + "," + ff.extra + "}")
			}
			now[kind+"/"+ids.ID.String()] = string(rec)
			return nil
		}
	}
	_ = (&intake.Walker{Handlers: handlers}).Walk(strings.NewReader(body), 1<<30)

	ff.next++
	cur := ff.next
	ff.states[cur] = now
	out := map[string]any{"format": intake.FeedFormat, "since": r.URL.Query().Get("since"), "cursor": fmt.Sprintf("v1.fake.%d.0", cur), "meta": meta}
	type change struct {
		Kind   string          `json:"kind"`
		ID     string          `json:"id"`
		Op     string          `json:"op"`
		Record json.RawMessage `json:"record,omitempty"`
	}
	changes := []change{}
	add := func(key, op string) {
		kind, id, _ := strings.Cut(key, "/")
		c := change{Kind: kind, ID: id, Op: op}
		if op == "upsert" {
			c.Record = json.RawMessage(now[key])
		}
		changes = append(changes, c)
	}
	switch {
	case r.URL.Query().Get("full") == "1":
		ff.asked = append(ff.asked, "full")
		out["full"] = true
		for k := range now {
			add(k, "upsert")
		}
	default:
		ff.asked = append(ff.asked, "since")
		var n int
		if p := strings.Split(r.URL.Query().Get("since"), "."); len(p) == 4 {
			n, _ = strconv.Atoi(p[2])
		}
		before, ok := ff.states[n]
		if !ok || ff.reset {
			ff.reset = false
			out["reset"], out["reason"] = true, "the cursor is not one this feed gave"
			break
		}
		for k, v := range now {
			if before[k] != v {
				add(k, "upsert")
			}
		}
		for k := range before {
			if _, ok := now[k]; !ok {
				add(k, "delete")
			}
		}
		if ff.page > 0 && len(changes) > ff.page {
			// a page: the rest comes with the next cursor (a state that
			// still lacks the changes not yet sent)
			rest := changes[ff.page:]
			changes = changes[:ff.page]
			mid := map[string]string{}
			for k, v := range now {
				mid[k] = v
			}
			for _, c := range rest {
				k := c.Kind + "/" + c.ID
				if b, ok := before[k]; ok {
					mid[k] = b
				} else {
					delete(mid, k)
				}
			}
			ff.states[cur] = mid
			out["more"] = true
		}
	}
	out["changes"] = changes
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func moneyFor(h *harness, who string, txs ...mTx) {
	h.apps.mu.Lock()
	h.apps.money[who] = txs
	h.apps.mu.Unlock()
}

func txIDs(t *testing.T, h *harness, u *store.User) map[string]int64 {
	t.Helper()
	src, err := h.st.GetSource(context.Background(), u.ID, "money")
	if err != nil || src.SnapshotID == nil {
		t.Fatalf("no snapshot: %v", err)
	}
	sn, err := h.st.GetSnapshot(context.Background(), u.ID, *src.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	txs, err := h.s.lake.Txs(context.Background(), sn.Dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, x := range txs {
		out[x.RecordID] = x.Amount
	}
	return out
}

// The first pull lists everything through the feed; the next ones read only
// what changed, deletions included, and give the snapshot a full export
// would; a deleted record is tombstoned as with a full export.
func TestFeedPulls(t *testing.T) {
	h := newHarness(t)
	who := "ana@example.com"
	u := h.person(who)
	h.core.set(who, "money", true)
	ff := h.apps.feedOn("money")
	moneyFor(h, who, mTx{ID: 1, Date: "2026-11-01", Amount: 1000, Cat: 3}, mTx{ID: 2, Date: "2026-11-02", Amount: 2000, Cat: 3}, mTx{ID: 3, Date: "2026-11-03", Amount: 3000, Cat: 1})

	p1 := h.pull(who, "money")
	if p1.State != store.StateComplete || p1.Mode != "full" || p1.Records != 3 {
		t.Fatalf("first pull: %+v", p1)
	}
	path, _ := h.s.mirrorPath(u.ID, "money")
	held, _ := os.ReadFile(path)
	m := intake.LoadMirror(path)
	if m == nil || m.Records() != 5 || m.FullAt == "" { // 3 transactions + 2 categories
		t.Fatalf("mirror = %+v", m)
	}
	raw, _ := json.Marshal(m)
	for _, s := range []string{"private", "receipt.jpg", "FISCAL", "AutoServis\",\"notes"} {
		if bytes.Contains(raw, []byte(s)) {
			t.Fatalf("the mirror keeps %q", s)
		}
	}
	_ = held

	// an update, a deletion, an addition
	moneyFor(h, who, mTx{ID: 1, Date: "2026-11-01", Amount: 1500, Cat: 3}, mTx{ID: 3, Date: "2026-11-03", Amount: 3000, Cat: 1}, mTx{ID: 4, Date: "2026-11-04", Amount: 4000, Cat: 1})
	p2 := h.pull(who, "money")
	if p2.State != store.StateComplete || p2.Mode != "changes" || p2.Records != 3 {
		t.Fatalf("second pull: %+v", p2)
	}
	if p2.Bytes >= p1.Bytes {
		t.Errorf("only what changed (%d bytes) is not smaller than everything (%d)", p2.Bytes, p1.Bytes)
	}
	got := txIDs(t, h, u)
	if len(got) != 3 || got["tx:1"] != 1500 || got["tx:4"] != 4000 || got["tx:2"] != 0 {
		t.Fatalf("after the changes: %v", got)
	}
	tomb, _ := h.st.Tombstones(context.Background(), u.ID, "money")
	if strings.Join(tomb, ",") != "tx:2" {
		t.Fatalf("tombstones = %v", tomb)
	}

	// nothing changed: a tiny read, the same records
	p3 := h.pull(who, "money")
	if p3.Mode != "changes" || p3.Records != 3 {
		t.Fatalf("third pull: %+v", p3)
	}

	// the same as a full export: switch the feed off and compare
	h.apps.mu.Lock()
	delete(h.apps.feeds, "money")
	h.apps.mu.Unlock()
	p4 := h.pull(who, "money")
	if p4.Mode != "export" || p4.State != store.StateComplete {
		t.Fatalf("export pull: %+v", p4)
	}
	if again := txIDs(t, h, u); fmt.Sprint(again) != fmt.Sprint(got) {
		t.Fatalf("export %v vs feed %v", again, got)
	}
	if strings.Join(ff.asked, " ") != "full since since" {
		t.Fatalf("asked %v", ff.asked)
	}
}

// Pages are followed to the end before anything is published.
func TestFeedPages(t *testing.T) {
	h := newHarness(t)
	who := "ana@example.com"
	u := h.person(who)
	h.core.set(who, "money", true)
	ff := h.apps.feedOn("money")
	moneyFor(h, who, mTx{ID: 1, Date: "2026-11-01", Amount: 100, Cat: 3})
	h.pull(who, "money")
	var txs []mTx
	for i := 2; i <= 9; i++ {
		txs = append(txs, mTx{ID: int64(i), Date: "2026-11-05", Amount: int64(i * 100), Cat: 1})
	}
	moneyFor(h, who, txs...) // tx 1 gone, eight new
	ff.page = 3
	p := h.pull(who, "money")
	if p.Mode != "changes" || p.Records != 8 {
		t.Fatalf("pull: %+v", p)
	}
	if got := txIDs(t, h, u); len(got) != 8 || got["tx:1"] != 0 || got["tx:9"] != 900 {
		t.Fatalf("after pages: %v", got)
	}
	if n := strings.Count(strings.Join(ff.asked, " "), "since"); n != 3 {
		t.Fatalf("asked %v (want 3 pages)", ff.asked)
	}
}

// A reset, a weekly full listing, a restore gate and a failing feed.
func TestFeedFullListings(t *testing.T) {
	h := newHarness(t)
	who := "ana@example.com"
	u := h.person(who)
	h.core.set(who, "money", true)
	ff := h.apps.feedOn("money")
	moneyFor(h, who, mTx{ID: 1, Date: "2026-11-01", Amount: 100, Cat: 3})
	h.pull(who, "money")

	ff.reset = true // the app's database was restored
	if p := h.pull(who, "money"); p.Mode != "full" || p.State != store.StateComplete {
		t.Fatalf("after a reset: %+v", p)
	}
	if strings.Join(ff.asked, " ") != "full since full" {
		t.Fatalf("asked %v", ff.asked)
	}

	// a week later: everything again
	path, _ := h.s.mirrorPath(u.ID, "money")
	m := intake.LoadMirror(path)
	m.FullAt = time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339)
	if err := intake.SaveMirror(path, m); err != nil {
		t.Fatal(err)
	}
	if p := h.pull(who, "money"); p.Mode != "full" {
		t.Fatalf("weekly: %+v", p)
	}
	if p := h.pull(who, "money"); p.Mode != "changes" {
		t.Fatalf("the day after: %+v", p)
	}

	// the restore gate asks for everything
	h.apps.mu.Lock()
	h.apps.who = who
	h.apps.mu.Unlock()
	if p, err := h.s.pull(context.Background(), u, "money", "gate"); err != nil || p.Mode != "full" {
		t.Fatalf("gate: %+v %v", p, err)
	}

	// the feed fails: the export is read instead, and the mirror stays
	h.apps.mu.Lock()
	h.apps.feeds["money"] = nil
	h.apps.mu.Unlock()
	if p := h.pull(who, "money"); p.Mode != "export" || p.State != store.StateComplete {
		t.Fatalf("no feed: %+v", p)
	}
	if intake.LoadMirror(path) == nil {
		t.Fatal("the mirror went with a pull of the export")
	}
}

// Switching the link off deletes the mirror with everything else; a pull
// that fails keeps the previous mirror and cursor.
func TestFeedRevokeAndFailure(t *testing.T) {
	h := newHarness(t)
	who := "ana@example.com"
	u := h.person(who)
	h.core.set(who, "money", true)
	ff := h.apps.feedOn("money")
	moneyFor(h, who, mTx{ID: 1, Date: "2026-11-01", Amount: 100, Cat: 3})
	h.pull(who, "money")
	path, _ := h.s.mirrorPath(u.ID, "money")
	before := intake.LoadMirror(path)

	// forbidden content in a change: not published, mirror unchanged
	moneyFor(h, who, mTx{ID: 1, Date: "2026-11-01", Amount: 200, Cat: 3})
	ff.extra = `"body_html":"` + strings.Repeat("<p>mail</p>", 200) + `"`
	p := h.pull(who, "money")
	if p.State != store.StateMissing || !strings.Contains(p.Reason, "forbidden") {
		t.Fatalf("forbidden: %+v", p)
	}
	if after := intake.LoadMirror(path); after.Cursor != before.Cursor {
		t.Fatal("a pull that was not published moved the cursor")
	}
	ff.extra = ""
	if p := h.pull(who, "money"); p.State != store.StateComplete || p.Mode != "changes" {
		t.Fatalf("after: %+v", p)
	}
	if got := txIDs(t, h, u); got["tx:1"] != 200 {
		t.Fatalf("the change was lost: %v", got)
	}

	h.core.set(who, "money", false)
	if p := h.pull(who, "money"); p.State != store.StateRevoked {
		t.Fatalf("revoked: %+v", p)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the mirror is still there after the link went off: %v", err)
	}
}
