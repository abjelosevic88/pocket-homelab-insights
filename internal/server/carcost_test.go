package server

import (
	"context"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

const ana = "ana@example.com"

// seedCar is the 9.0 fixture: an €80 repair in Garage booked as Money
// transaction 345 (shared id both ways), plus groceries that are not car costs.
func seedCar(h *harness, who string) {
	h.person(who)
	h.core.set(who, "garage", true)
	h.core.set(who, "money", true)
	h.apps.mu.Lock()
	h.apps.garage[who] = []gRecord{{ID: 12, Vehicle: 1, Kind: "repair", Date: "2026-03-04", Desc: "Wiper motor", Cost: 8000, MoneyTx: 345}}
	h.apps.money[who] = []mTx{
		{ID: 345, Date: "2026-03-04", Amount: 8000, Cat: 3, Source: "garage", Ext: "record:12", Desc: "Octavia Wiper motor"},
		{ID: 400, Date: "2026-03-04", Amount: 8000, Cat: 1, Desc: "Groceries"}, // same day, same amount, not a car cost
	}
	h.apps.mu.Unlock()
}

func pullBoth(t *testing.T, h *harness, who string) {
	t.Helper()
	for _, app := range []string{"garage", "money"} {
		if p := h.pull(who, app); p.State != store.StateComplete {
			t.Fatalf("pull %s: %s (%s)", app, p.State, p.Reason)
		}
	}
}

// The whole 9.0 acceptance test, in order.
func TestCarCostAcceptance(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	pullBoth(t, h, ana)

	// 1. linked by a shared id: counted once, confirmed €80
	v := viewOf(t, h.view(ana))
	if num(v["confirmed"]) != 8000 || num(v["unresolved"]) != 0 {
		t.Fatalf("1: confirmed %v unresolved %v, want 8000 / 0", v["confirmed"], v["unresolved"])
	}
	lines := v["lines"].([]any)
	if len(lines) != 1 {
		t.Fatalf("1: %d lines, want one cost", len(lines))
	}
	line := lines[0].(map[string]any)
	with := line["with"].([]any)
	if len(with) != 1 || with[0].(map[string]any)["record_id"] != "tx:345" {
		t.Fatalf("1: the Money twin is not listed with the Garage record: %v", line["with"])
	}

	// 4. both originals open from the view
	if line["url"] != "https://garage.test/vehicles/1/service" || with[0].(map[string]any)["url"] != "https://money.test/transactions/345" {
		t.Fatalf("4: links %v / %v", line["url"], with[0].(map[string]any)["url"])
	}

	// 2. an unlinked €80 car expense the same day: €80 unresolved beside the total
	h.apps.mu.Lock()
	h.apps.money[ana] = append(h.apps.money[ana], mTx{ID: 346, Date: "2026-03-04", Amount: 8000, Cat: 3, Desc: "Car repair"})
	h.apps.mu.Unlock()
	if p := h.pull(ana, "money"); p.State != store.StateComplete {
		t.Fatal(p.Reason)
	}
	v = viewOf(t, h.view(ana))
	if num(v["confirmed"]) != 8000 || num(v["unresolved"]) != 8000 {
		t.Fatalf("2: confirmed %v unresolved %v, want 8000 / 8000", v["confirmed"], v["unresolved"])
	}
	pending := v["pending"].([]any)
	if len(pending) != 1 {
		t.Fatalf("2: %d pending, want 1", len(pending))
	}
	pair := pending[0].(map[string]any)["key"].(string)
	if pair != "garage:record:12|money:tx:346" {
		t.Fatalf("2: pair %q", pair)
	}
	// the queue shows the same
	if _, q := h.do(ana, "GET", "/api/v1/queue", nil); len(q["pending"].([]any)) != 1 {
		t.Fatalf("2: queue %v", q)
	}

	// 3a. reviewed as the same record: total stays €80, listed as counted once
	if code, out := h.do(ana, "PUT", "/api/v1/views/car-costs/review", map[string]string{"pair": pair, "outcome": "same"}); code != 200 {
		t.Fatalf("review: %d %v", code, out)
	}
	v = viewOf(t, h.view(ana))
	if num(v["confirmed"]) != 8000 || num(v["unresolved"]) != 0 || len(v["decided"].([]any)) != 1 {
		t.Fatalf("3a: confirmed %v unresolved %v decided %d", v["confirmed"], v["unresolved"], len(v["decided"].([]any)))
	}
	with = v["lines"].([]any)[0].(map[string]any)["with"].([]any)
	if len(with) != 2 || !strings.Contains(with[1].(map[string]any)["note"].(string), "counted once") {
		t.Fatalf("3a: the duplicate is not listed as counted once: %v", with)
	}

	// 3b. reviewed as a separate repair: €160
	h.do(ana, "PUT", "/api/v1/views/car-costs/review", map[string]string{"pair": pair, "outcome": "separate"})
	v = viewOf(t, h.view(ana))
	if num(v["confirmed"]) != 16000 || num(v["unresolved"]) != 0 || len(v["lines"].([]any)) != 2 {
		t.Fatalf("3b: confirmed %v unresolved %v lines %d, want 16000 / 0 / 2", v["confirmed"], v["unresolved"], len(v["lines"].([]any)))
	}
	// the review survives a rebuild (a new pull)
	h.pull(ana, "money")
	if v = viewOf(t, h.view(ana)); num(v["confirmed"]) != 16000 {
		t.Fatalf("3b after a pull: %v", v["confirmed"])
	}

	// 5. a failed Money pull with a valid grant: the previous total stays, dated
	before := h.view(ana)
	asOf := stamp(before, "money")["as_of"]
	h.apps.mu.Lock()
	h.apps.fail["money"] = 500
	h.apps.mu.Unlock()
	if p := h.pull(ana, "money"); p.State != store.StateMissing {
		t.Fatalf("5: pull state %s", p.State)
	}
	after := h.view(ana)
	if v = viewOf(t, after); num(v["confirmed"]) != 16000 {
		t.Fatalf("5: confirmed %v after a failed pull", v["confirmed"])
	}
	ms := stamp(after, "money")
	if ms["stale"] != true || ms["as_of"] != asOf || ms["as_of"] == "" {
		t.Fatalf("5: money stamp %v, want stale with the previous date %v", ms, asOf)
	}
	h.apps.mu.Lock()
	h.apps.fail["money"] = 0
	h.apps.mu.Unlock()

	// 6. switching the Money link off hides the view at once (no pull needed)
	h.core.set(ana, "money", false)
	out := h.view(ana)
	if out["available"] != false {
		t.Fatalf("6: view still available after the link went off")
	}
	if snaps, _ := h.st.ListSnapshots(context.Background(), h.person(ana).ID, "money"); len(snaps) != 0 {
		t.Fatalf("6: %d Money snapshots kept after revocation", len(snaps))
	}
	if _, err := os.Stat(filepath.Join(h.cfg.LakeDir, "1", "money")); !os.IsNotExist(err) {
		t.Fatalf("6: Money's lake folder still there (%v)", err)
	}
	notices, _ := h.st.ListNotices(context.Background(), h.person(ana).ID, 10)
	if len(notices) == 0 || notices[0].Kind != "revoked" {
		t.Fatalf("6: no revocation notice: %v", notices)
	}
	// switched back on, a pull brings it back
	h.core.set(ana, "money", true)
	h.pull(ana, "money")
	if v = viewOf(t, h.view(ana)); num(v["confirmed"]) != 16000 {
		t.Fatalf("6: after switching back on: %v", v["confirmed"])
	}
}

func stamp(out map[string]any, app string) map[string]any {
	for _, s := range out["sources"].([]any) {
		m := s.(map[string]any)
		if m["app"] == app {
			return m
		}
	}
	return nil
}

// 9.0 #7: restoring a backup taken before a deletion does not bring the
// deleted record back.
func TestRestoreBeforeDeletion(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	h.apps.mu.Lock()
	h.apps.money[ana] = append(h.apps.money[ana], mTx{ID: 346, Date: "2026-03-04", Amount: 8000, Cat: 3, Desc: "Car repair"})
	h.apps.mu.Unlock()
	pullBoth(t, h, ana)
	if v := viewOf(t, h.view(ana)); num(v["unresolved"]) != 8000 {
		t.Fatalf("setup: unresolved %v", v["unresolved"])
	}

	// the backup: the database and the lake, as Pocket Backups would copy them
	backup := t.TempDir()
	if err := h.st.Backup(context.Background(), filepath.Join(backup, "t.db")); err != nil {
		t.Fatal(err)
	}
	copyDir(t, h.cfg.LakeDir, filepath.Join(backup, "lake"))

	// tx 346 is deleted in Money; the next pull tombstones and compacts it
	h.apps.mu.Lock()
	h.apps.money[ana] = h.apps.money[ana][:2]
	h.apps.mu.Unlock()
	h.pull(ana, "money")
	if v := viewOf(t, h.view(ana)); num(v["unresolved"]) != 0 {
		t.Fatalf("after deletion: unresolved %v", v["unresolved"])
	}
	for _, sn := range mustSnaps(t, h, "money") {
		if ids, _ := h.s.lake.IDs(context.Background(), sn.Dir, "money"); contains(ids, "tx:346") {
			t.Fatalf("tx:346 still in snapshot %d after compaction", sn.ID)
		}
	}

	// restore: the old database and lake come back, Insights starts again
	h.s.Close()
	h.st.Close()
	dir2 := t.TempDir()
	copyFile(t, filepath.Join(backup, "t.db"), filepath.Join(dir2, "t.db"))
	copyDir(t, filepath.Join(backup, "lake"), filepath.Join(dir2, "lake"))
	if err := os.WriteFile(filepath.Join(dir2, "RESTORED"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	h2 := startHarness(t, dir2, h.core, h.apps, h)
	h2.apps.mu.Lock()
	h2.apps.who = ana
	h2.apps.mu.Unlock()
	h2.core.mu.Lock()
	h2.core.down = true // Core silent at first: everything stays hidden
	h2.core.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := h2.s.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		srcs, _ := h2.st.ListSources(context.Background(), h.person(ana).ID)
		by := map[string]store.Source{}
		for _, s := range srcs {
			by[s.App] = s
		}
		return by["garage"].Hidden && by["money"].Hidden && strings.Contains(by["money"].HiddenReason, "did not answer")
	})
	if out := h2.view(ana); out["available"] != false {
		t.Fatalf("restored data shown before the gate ran")
	}

	// Core answers again: the gate pulls in full, tombstones tx 346, shows the data
	h2.core.mu.Lock()
	h2.core.down = false
	h2.core.mu.Unlock()
	h2.s.runGate(ctx)
	v := viewOf(t, h2.view(ana))
	if num(v["unresolved"]) != 0 || num(v["confirmed"]) != 8000 {
		t.Fatalf("after the gate: confirmed %v unresolved %v, want 8000 / 0 (tx 346 must stay deleted)", v["confirmed"], v["unresolved"])
	}
	for _, sn := range mustSnaps(t, h2, "money") {
		if ids, _ := h2.s.lake.IDs(context.Background(), sn.Dir, "money"); contains(ids, "tx:346") {
			t.Fatalf("tx:346 came back in snapshot %d", sn.ID)
		}
	}
	if _, err := os.Stat(filepath.Join(dir2, "RESTORED")); !os.IsNotExist(err) {
		t.Fatalf("the RESTORED marker was not cleared")
	}
}

// After a restore, a link that is now off deletes that app's restored data.
func TestRestoreGateRevokedLink(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	pullBoth(t, h, ana)
	h.s.Close()
	h.st.Close()
	if err := os.WriteFile(filepath.Join(h.dir, "RESTORED"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h2 := startHarness(t, h.dir, h.core, h.apps, h)
	h2.core.set(ana, "money", false)
	h2.apps.who = ana
	if err := h2.s.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	h2.s.runGate(context.Background())
	if snaps := mustSnaps(t, h2, "money"); len(snaps) != 0 {
		t.Fatalf("restored Money data kept although the link is off")
	}
	if out := h2.view(ana); out["available"] != false {
		t.Fatalf("view shown with the Money link off")
	}
}

// A long gap since the last heartbeat counts as a restore too.
func TestRestoreByHeartbeatGap(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	pullBoth(t, h, ana)
	old := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339Nano)
	if err := h.st.CachePut(context.Background(), "heartbeat", old); err != nil {
		t.Fatal(err)
	}
	h.core.mu.Lock()
	h.core.down = true
	h.core.mu.Unlock()
	if !h.s.restoreCheck(context.Background()) {
		t.Fatal("a two-hour gap did not trigger the restore gate")
	}
	if out := h.view(ana); out["available"] != false {
		t.Fatal("data shown during the gate")
	}
}

func TestPullFailuresKeepPrevious(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	pullBoth(t, h, ana)
	base := num(viewOf(t, h.view(ana))["confirmed"])

	cases := []struct {
		name  string
		setup func()
		want  string
	}{
		{"cut off in transfer", func() { h.apps.cutOff["money"] = true }, "ended early"},
		{"bigger than the cap", func() {
			h.apps.extra["money"] = `"padding":"` + strings.Repeat("x", 2<<20) + `"`
		}, "cut short"},
		{"unknown contract", func() { h.apps.schema["money"] = "2" }, "newer than this Insights knows"},
		{"forbidden content", func() {
			h.apps.extra["money"] = `"attachment_data":"data:image/jpeg;base64,` + strings.Repeat("QUJD", 300) + `"`
		}, "forbidden content"},
	}
	for _, c := range cases {
		h.apps.mu.Lock()
		h.apps.cutOff, h.apps.extra, h.apps.schema = map[string]bool{}, map[string]string{}, map[string]string{}
		c.setup()
		h.apps.mu.Unlock()
		p := h.pull(ana, "money")
		if p.State != store.StateMissing || !strings.Contains(p.Reason, c.want) {
			t.Fatalf("%s: state %s reason %q", c.name, p.State, p.Reason)
		}
		if got := num(viewOf(t, h.view(ana))["confirmed"]); got != base {
			t.Fatalf("%s: total changed to %d", c.name, got)
		}
	}
	h.apps.mu.Lock()
	h.apps.cutOff, h.apps.extra, h.apps.schema = map[string]bool{}, map[string]string{}, map[string]string{}
	h.apps.mu.Unlock()
	if p := h.pull(ana, "money"); p.State != store.StateComplete {
		t.Fatalf("clean pull after failures: %s", p.Reason)
	}
	_, insp := h.do(ana, "GET", "/api/v1/sources/money/inspection", nil)
	if insp["verdict"] != "clean" {
		t.Fatalf("inspection %v", insp["verdict"])
	}
}

// A link switched off while a pull runs: the publish is rejected.
func TestRevokedDuringPull(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	h.pull(ana, "garage")
	h.apps.mu.Lock()
	h.apps.hook["money"] = func() { h.core.set(ana, "money", false) }
	h.apps.mu.Unlock()
	p := h.pull(ana, "money")
	if p.State != store.StateRevoked {
		t.Fatalf("state %s (%s), want revoked", p.State, p.Reason)
	}
	if snaps := mustSnaps(t, h, "money"); len(snaps) != 0 {
		t.Fatalf("a snapshot was published under a revoked grant")
	}
}

// Only the declared fields are written: notes, parts, attachments and
// receipts never reach the Parquet files.
func TestIntakeKeepsOnlyDeclaredFields(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	pullBoth(t, h, ana)
	err := filepath.Walk(h.cfg.LakeDir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		b, _ := os.ReadFile(p)
		for _, secret := range []string{"private notes", "wiper motor\"", "receipt.jpg", "FISCAL RECEIPT", "TMB123", "BG-123-AA"} {
			if strings.Contains(string(b), secret) {
				t.Errorf("%s holds %q", p, secret)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Each person sees only their own data; another person's pair is not theirs.
func TestPerPersonIsolation(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	pullBoth(t, h, ana)
	bob := "bob@example.com"
	h.person(bob)
	out := h.view(bob)
	if out["available"] != false {
		t.Fatalf("Bob sees a view without any links of his own")
	}
	_, srcs := h.do(bob, "GET", "/api/v1/sources", nil)
	for _, s := range srcs["sources"].([]any) {
		if s.(map[string]any)["snapshot_id"] != nil {
			t.Fatalf("Bob's source points at a snapshot: %v", s)
		}
	}
	if code, _ := h.do(bob, "GET", "/api/v1/sources/money/inspection", nil); code != 404 {
		t.Fatalf("Bob reads Ana's inspection: %d", code)
	}
	// Bob links his own apps: his export, his totals
	h.core.set(bob, "garage", true)
	h.core.set(bob, "money", true)
	h.apps.mu.Lock()
	h.apps.garage[bob] = []gRecord{{ID: 1, Vehicle: 1, Kind: "service", Date: "2026-05-05", Desc: "Service", Cost: 20000}}
	h.apps.money[bob] = []mTx{}
	h.apps.mu.Unlock()
	pullBoth(t, h, bob)
	if v := viewOf(t, h.view(bob)); num(v["confirmed"]) != 20000 {
		t.Fatalf("Bob's total %v", v["confirmed"])
	}
	if v := viewOf(t, h.view(ana)); num(v["confirmed"]) != 8000 {
		t.Fatalf("Ana's total changed to %v", v["confirmed"])
	}
}

func TestCoverageCalendar(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	today := store.Today()
	h.apps.mu.Lock()
	h.apps.money[ana] = append(h.apps.money[ana], mTx{ID: 500, Date: today, Amount: 100, Cat: 1})
	h.apps.mu.Unlock()
	pullBoth(t, h, ana)
	_, out := h.do(ana, "GET", "/api/v1/coverage?days=7", nil)
	apps := out["apps"].([]any)
	money := apps[1].(map[string]any)
	days := money["days"].([]any)
	if days[len(days)-1] != "records" || days[0] != "zero" {
		t.Fatalf("money days %v", days)
	}
	h.core.set(ana, "garage", false)
	_, out = h.do(ana, "GET", "/api/v1/coverage?days=7", nil)
	garage := out["apps"].([]any)[0].(map[string]any)
	if garage["days"].([]any)[0] != "hidden" {
		t.Fatalf("revoked garage days %v", garage["days"])
	}
}

func TestDemoSeed(t *testing.T) {
	h := newHarness(t)
	h.cfg.DemoData = true
	u := h.person(ana)
	if err := h.s.seedDemo(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	v := viewOf(t, h.view(ana))
	if num(v["confirmed"]) <= 0 || len(v["pending"].([]any)) != 2 || num(v["left_out"]) != 1 {
		t.Fatalf("demo: confirmed %v pending %d left out %v", v["confirmed"], len(v["pending"].([]any)), v["left_out"])
	}
	// seeding twice changes nothing
	if err := h.s.seedDemo(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	// Money as Insights would have held it at the end of each of the last
	// 12 months, and today's
	if snaps := mustSnaps(t, h, "money"); len(snaps) != 13 {
		t.Fatalf("%d demo snapshots", len(snaps))
	}
	// every view works on the demo, and the forecast can be backtested
	_, out := h.do(ana, "GET", "/api/v1/views", nil)
	for _, c := range out["combined"].([]any) {
		if c := c.(map[string]any); c["state"] == "not_ready" {
			t.Fatalf("demo: %s not ready: %v", c["id"], c["missing"])
		}
	}
	for _, a := range out["apps"].([]any) {
		if a := a.(map[string]any); intake.Specs[a["app"].(string)] == nil && (a["readable"] != true || num(a["records"]) == 0) {
			t.Fatalf("demo app %v", a)
		}
	}
	_, out = h.do(ana, "GET", "/api/v1/views/cash-flow", nil)
	bt := viewOf(t, out)["backtest"].(map[string]any)
	if bt["available"] != true || len(bt["rows"].([]any)) != 11 {
		t.Fatalf("demo backtest %v", bt["why"])
	}
	_, out = h.do(ana, "GET", "/api/v1/views/spending", nil)
	if items := viewOf(t, out)["items"].([]any); len(items) < 3 {
		t.Fatalf("demo unusual spending: %d items", len(items))
	}
	// switched off: everything demo is gone
	if code, out := h.do(ana, "POST", "/api/v1/demo", map[string]any{"on": false}); code != 200 || out["on"] != false || out["can"] != true {
		t.Fatalf("demo off %d %v", code, out)
	}
	if snaps := mustSnaps(t, h, "money"); len(snaps) != 0 {
		t.Fatalf("%d snapshots after demo off", len(snaps))
	}
	// a person with real data cannot switch it on
	seedCar(h, ana)
	pullBoth(t, h, ana)
	if code, _ := h.do(ana, "POST", "/api/v1/demo", map[string]any{"on": true}); code != 409 {
		t.Fatalf("demo over real data: %d", code)
	}
}

// ---- helpers ----

func mustSnaps(t *testing.T, h *harness, app string) []store.Snapshot {
	t.Helper()
	s, err := h.st.ListSnapshots(context.Background(), h.person(ana).ID, app)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if fi.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		copyFile(t, p, filepath.Join(dst, rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Core 0.59.0 asks an admin to confirm bulk reads (move:export). A missing
// grant is not the person switching Insights off: the app's data is hidden
// until the grant is back, and nothing is deleted.
func TestNeedsConfirmationKeepsData(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	pullBoth(t, h, ana)
	before := len(mustSnaps(t, h, "money"))
	if before == 0 {
		t.Fatal("no Money snapshot to keep")
	}
	h.core.mu.Lock()
	h.core.on[ana+"/money"] = false
	h.core.state = map[string]string{ana + "/money": "needs_confirmation"}
	h.core.mu.Unlock()
	if out := h.view(ana); out["available"] != false {
		t.Fatalf("view shown without the admin's grant")
	}
	if n := len(mustSnaps(t, h, "money")); n != before {
		t.Fatalf("a missing grant deleted Money snapshots: %d → %d", before, n)
	}
	h.core.set(ana, "money", true)
	if out := h.view(ana); out["available"] != true {
		t.Fatalf("view not back with the grant: %+v", out)
	}
}
