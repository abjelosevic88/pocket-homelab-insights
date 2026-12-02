package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/admin"
)

// fakeBox serves the homelab answers of Errors and Monitoring.
type fakeBox struct {
	mu     sync.Mutex
	rep    map[string]*core.HomelabReport
	tokens []string
}

func (b *fakeBox) server(t *testing.T, app string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if r.URL.Path != core.HomelabPath {
			http.NotFound(w, r)
			return
		}
		b.tokens = append(b.tokens, r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(b.rep[app])
	}))
	t.Cleanup(srv.Close)
	return srv
}

func daysAgo(n int) string { return time.Now().UTC().AddDate(0, 0, -n).Format("2006-01-02") }

// The admins' homelab view (plan 4b, 9.8): admins only, every source through
// its own admin-only link checked on every read, a separate store, the
// release scorecard and upkeep against use, and hosting costs only from a
// Money category its owner shares, gone the moment they stop.
func TestHomelabAdmin(t *testing.T) {
	h := newHarness(t)
	own, kid := "own@x.test", "kid@x.test"
	h.person(own) // the first account: admin
	h.person(kid)
	ctx := context.Background()

	// the store is its own folder with its own file, outside the lake
	if h.s.admin == nil {
		t.Fatalf("admin store: %s", h.s.adminErr)
	}
	if _, err := os.Stat(filepath.Join(h.cfg.AdminDir, admin.FileName)); err != nil {
		t.Fatalf("admin file: %v", err)
	}
	if rel, _ := filepath.Rel(h.cfg.LakeDir, h.cfg.AdminDir); !strings.HasPrefix(rel, "..") {
		t.Fatalf("admin store inside the lake: %s", rel)
	}

	// members never reach it
	for _, p := range []string{"/api/v1/admin/homelab", "/api/v1/admin/homelab/scorecard", "/api/v1/admin/homelab/upkeep"} {
		if c, _ := h.do(kid, "GET", p, nil); c != 403 {
			t.Fatalf("member %s: %d", p, c)
		}
	}
	if c, _ := h.do(kid, "POST", "/api/v1/admin/homelab/pull", nil); c != 403 {
		t.Fatalf("member pull: %d", c)
	}

	// links off: nothing is pulled, the views say what is missing
	_, out := h.do(own, "POST", "/api/v1/admin/homelab/pull", nil)
	if res := out["results"].(map[string]any); !strings.HasPrefix(res["core"].(string), "not pulled") {
		t.Fatalf("pull with links off: %v", res)
	}
	if _, sc := h.do(own, "GET", "/api/v1/admin/homelab/scorecard", nil); sc["available"] != false || sc["missing"] == nil {
		t.Fatalf("scorecard without core: %v", sc)
	}

	// Core: money went from 1.0 to 1.1 ten days ago; use per day
	rel := daysAgo(10)
	coreRep := &core.HomelabReport{SchemaVersion: "1", App: "core", Complete: true, Since: daysAgo(400), Until: daysAgo(0),
		Apps:   []core.HomelabApp{{Slug: "money", Name: "Pocket Money", Version: "1.1", PublicURL: "https://money.test"}, {Slug: "errors", Name: "Pocket Errors"}, {Slug: "games", Name: "Pocket Games"}},
		Events: []core.HomelabEvent{{At: rel + "T09:00:00Z", Target: "money", Name: "1.1", Kind: "deploy", Value: 1, Detail: "from 1.0"}},
	}
	box := &fakeBox{rep: map[string]*core.HomelabReport{}}
	errRep := &core.HomelabReport{SchemaVersion: "1", App: "errors", Complete: true, Since: daysAgo(400), Until: daysAgo(0)}
	for i := 1; i <= 20; i++ {
		d := daysAgo(i)
		coreRep.Days = append(coreRep.Days, core.HomelabDay{Day: d, Target: "money", Name: "Pocket Money", Metric: "sessions", Value: 4},
			core.HomelabDay{Day: d, Target: "money", Metric: "people", Value: 2})
		v := 1.0
		if i <= 10 { // from the release day on
			v = 12
		}
		errRep.Days = append(errRep.Days, core.HomelabDay{Day: d, Target: "", Name: "pocket-money", Metric: "error_events", Value: v},
			core.HomelabDay{Day: d, Target: "", Name: "some-other-container", Metric: "log_errors", Value: 3})
		// Pocket Games: never used, still alerts and errors
		errRep.Days = append(errRep.Days, core.HomelabDay{Day: d, Target: "games", Name: "pocket-games", Metric: "issues_new", Value: 1})
	}
	h.core.coreRep = coreRep
	box.rep["errors"] = errRep
	h.core.urls["errors"] = box.server(t, "errors").URL
	h.core.setAdmin(own, "core", true)
	h.core.setAdmin(own, "errors", true)
	// a member whose Core link would be on still gets nothing here
	h.core.setAdmin(kid, "core", true)

	_, out = h.do(own, "POST", "/api/v1/admin/homelab/pull", nil)
	res := out["results"].(map[string]any)
	if res["core"] != "complete" || res["errors"] != "complete" || !strings.HasPrefix(res["monitoring"].(string), "not pulled") {
		t.Fatalf("pull: %v", res)
	}
	if len(box.tokens) != 1 || box.tokens[0] != "Bearer pcx_admin_errors" {
		t.Fatalf("errors was read with %v", box.tokens)
	}

	// the release scorecard: errors went from 1 to 12 a day → worse
	_, sc := h.do(own, "GET", "/api/v1/admin/homelab/scorecard?days=30", nil)
	if sc["available"] != true {
		t.Fatalf("scorecard %v", sc)
	}
	card := sc["scorecard"].(map[string]any)
	rels := card["releases"].([]any)
	if len(rels) != 1 {
		t.Fatalf("releases %v", rels)
	}
	r0 := rels[0].(map[string]any)
	if r0["app"] != "money" || r0["version"] != "1.1" || r0["from"] != "1.0" || r0["verdict"] != "worse" {
		t.Fatalf("release %v", r0)
	}
	if b := r0["before"].(map[string]any); b["errors"] != 7.0 || b["days"] != 7.0 {
		t.Fatalf("before %v", b)
	}
	if a := r0["after"].(map[string]any); a["errors"] != 84.0 || a["days"] != 7.0 {
		t.Fatalf("after %v", a)
	}
	un := card["unmatched"].([]any)
	if len(un) != 1 || un[0].(map[string]any)["name"] != "some-other-container" {
		t.Fatalf("unmatched %v", un)
	}

	// upkeep against use: Games is unused but needs looking after; no cost shared
	_, up := h.do(own, "GET", "/api/v1/admin/homelab/upkeep?days=30", nil)
	if up["cost_missing"] == nil {
		t.Fatalf("cost side must stay empty: %v", up)
	}
	apps := map[string]map[string]any{}
	for _, a := range up["upkeep"].(map[string]any)["apps"].([]any) {
		apps[a.(map[string]any)["app"].(string)] = a.(map[string]any)
	}
	if apps["games"]["flag"] != "unused" || apps["money"]["sessions"] != 80.0 || apps["money"]["people_max"] != 2.0 || apps["money"]["releases"] != 1.0 {
		t.Fatalf("upkeep %v / %v", apps["games"], apps["money"])
	}

	// hosting costs: only what the owner of the Money data shares
	h.core.set(own, "money", true)
	h.apps.money[own] = []mTx{{ID: 1, Date: daysAgo(5), Amount: 1500, Cat: 3, Desc: "VPS"}, {ID: 2, Date: daysAgo(5), Amount: 900, Cat: 1, Desc: "bread"}}
	h.pull(own, "money")
	c, sh := h.do(own, "GET", "/api/v1/admin-share", nil)
	if c != 200 || sh["money"] != true {
		t.Fatalf("share page %d %v", c, sh)
	}
	if c, _ := h.do(own, "PUT", "/api/v1/admin-share", map[string]any{"categories": []string{"Car"}}); c != 200 {
		t.Fatalf("share %d", c)
	}
	_, up = h.do(own, "GET", "/api/v1/admin/homelab/upkeep?days=30", nil)
	cost, _ := up["upkeep"].(map[string]any)["cost"].(map[string]any)
	if cost == nil || cost["total"] != 1500.0 || cost["currency"] != "EUR" {
		t.Fatalf("cost %v", up["upkeep"].(map[string]any)["cost"])
	}
	// a member sharing without Money linked is refused
	if c, _ := h.do(kid, "PUT", "/api/v1/admin-share", map[string]any{"categories": []string{"Car"}}); c != 409 {
		t.Fatalf("member without money: %d", c)
	}
	// withdrawn: gone at once
	h.do(own, "PUT", "/api/v1/admin-share", map[string]any{"categories": []string{}})
	if cs, _ := h.s.admin.Costs(ctx); len(cs) != 0 {
		t.Fatalf("withdrawn share still there: %v", cs)
	}
	// shared again, then Money switched off: gone at the next read
	h.do(own, "PUT", "/api/v1/admin-share", map[string]any{"categories": []string{"Car"}})
	if cs, _ := h.s.admin.Costs(ctx); len(cs) != 1 {
		t.Fatalf("shared again: %v", cs)
	}
	h.core.set(own, "money", false)
	h.do(own, "GET", "/api/v1/views/car-costs", nil)
	if cs, _ := h.s.admin.Costs(ctx); len(cs) != 0 {
		t.Fatalf("money off, shared totals still there: %v", cs)
	}

	// a contract Insights does not know is not kept; the previous answer stays
	box.rep["errors"] = &core.HomelabReport{SchemaVersion: "2", App: "errors", Complete: true, Since: daysAgo(3)}
	_, out = h.do(own, "POST", "/api/v1/admin/homelab/pull", nil)
	if res := out["results"].(map[string]any); !strings.Contains(res["errors"].(string), "contract") {
		t.Fatalf("unknown contract: %v", res)
	}
	if !h.s.admin.Holds(ctx, "errors") {
		t.Fatal("the previous answer must stay")
	}

	// the admin switches Errors off: hidden at once, then deleted at the next round
	h.core.setAdmin(own, "errors", false)
	_, sc = h.do(own, "GET", "/api/v1/admin/homelab/scorecard?days=30", nil)
	r0 = sc["scorecard"].(map[string]any)["releases"].([]any)[0].(map[string]any)
	if r0["verdict"] != "no_signals" || sc["hidden"].(map[string]any)["errors"] == nil {
		t.Fatalf("errors still shown: %v", r0)
	}
	h.s.adminSt.last = time.Time{}
	h.s.adminRound(ctx)
	if h.s.admin.Holds(ctx, "errors") {
		t.Fatal("no admin allows Errors any more: its numbers must be deleted")
	}
	if !h.s.admin.Holds(ctx, "core") {
		t.Fatal("core is still allowed")
	}
}

// A round while every link is still off must not wait 20 hours: once an
// admin switches a link on, the next hourly round pulls.
func TestHomelabRoundAfterSwitchOn(t *testing.T) {
	h := newHarness(t)
	own := "own@x.test"
	h.person(own)
	ctx := context.Background()
	h.s.adminRound(ctx)
	if h.core.homelabN != 0 {
		t.Fatal("pulled with the link off")
	}
	h.core.setAdmin(own, "core", true)
	h.s.adminRound(ctx)
	if h.core.homelabN != 1 {
		t.Fatalf("the round after switching on did not pull: %d", h.core.homelabN)
	}
	h.s.adminRound(ctx) // within 20 hours of a real pull: nothing
	if h.core.homelabN != 1 {
		t.Fatalf("pulled again too soon: %d", h.core.homelabN)
	}
}
