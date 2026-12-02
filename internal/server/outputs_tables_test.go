package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTables is Pocket Tables behind tables:publish: bases, tables with
// fields, and rows by id (with the ref that keeps a row from being added
// twice).
type fakeTables struct {
	mu     sync.Mutex
	bases  map[int64]string         // id → template
	tables map[int64][]string       // id → field names
	of     map[int64]int64          // table → base
	rows   map[int64]map[string]any // id → values
	in     map[int64]int64          // row → table
	refs   map[string]int64         // ref → row
	calls  int
}

func newFakeTables(t *testing.T) (*fakeTables, *httptest.Server) {
	ft := &fakeTables{bases: map[int64]string{}, tables: map[int64][]string{}, of: map[int64]int64{}, rows: map[int64]map[string]any{}, in: map[int64]int64{}, refs: map[string]int64{}}
	next := int64(100)
	reTable := regexp.MustCompile(`^/api/v1/tables/(\d+)(/records)?$`)
	reRow := regexp.MustCompile(`^/api/v1/records/(\d+)$`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ft.mu.Lock()
		defer ft.mu.Unlock()
		ft.calls++
		if r.Header.Get("Authorization") != "Bearer pcx_tables" {
			http.Error(w, `{"error":"unauthorized"}`, 401)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/v1/bases/build":
			spec := body["spec"].(map[string]any)
			bid := int64(0)
			if v, ok := body["base_id"].(float64); ok && v != 0 {
				bid = int64(v)
				if ft.bases[bid] == "" {
					http.Error(w, `{"error":"not found"}`, 404)
					return
				}
			} else {
				next++
				bid = next
				ft.bases[bid] = "app:insights"
			}
			var tl []any
			for _, x := range spec["tables"].([]any) {
				st := x.(map[string]any)
				next++
				var names []string
				for _, f := range st["fields"].([]any) {
					names = append(names, f.(map[string]any)["name"].(string))
				}
				ft.tables[next], ft.of[next] = names, bid
				tl = append(tl, map[string]any{"id": next, "name": st["name"]})
			}
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(map[string]any{"id": bid, "template": ft.bases[bid], "tables": tl})
		case reTable.MatchString(r.URL.Path):
			m := reTable.FindStringSubmatch(r.URL.Path)
			tid, _ := strconv.ParseInt(m[1], 10, 64)
			names, ok := ft.tables[tid]
			if !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			if r.Method == "GET" && m[2] == "" {
				var fs []any
				for _, n := range names {
					fs = append(fs, map[string]any{"name": n})
				}
				json.NewEncoder(w).Encode(map[string]any{"fields": fs})
				return
			}
			vals, _ := body["values"].(map[string]any)
			for k := range vals {
				known := false
				for _, n := range names {
					known = known || n == k
				}
				if !known {
					http.Error(w, fmt.Sprintf(`{"error":"there is no field %q"}`, k), 400)
					return
				}
			}
			if ref, _ := body["ref"].(string); ref != "" {
				if id, ok := ft.refs[ref]; ok {
					json.NewEncoder(w).Encode(map[string]any{"id": id})
					return
				}
			}
			next++
			ft.rows[next], ft.in[next] = vals, tid
			if ref, _ := body["ref"].(string); ref != "" {
				ft.refs[ref] = next
			}
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(map[string]any{"id": next})
		case reRow.MatchString(r.URL.Path):
			id, _ := strconv.ParseInt(reRow.FindStringSubmatch(r.URL.Path)[1], 10, 64)
			if _, ok := ft.rows[id]; !ok {
				http.Error(w, `{"error":"not found"}`, 404)
				return
			}
			if r.Method == "DELETE" {
				delete(ft.rows, id)
				w.WriteHeader(204)
				return
			}
			vals, _ := body["values"].(map[string]any)
			for k, v := range vals {
				ft.rows[id][k] = v
			}
			json.NewEncoder(w).Encode(map[string]any{"id": id})
		default:
			http.Error(w, `{"error":"this Pocket Core link does not cover `+r.Method+` `+r.URL.Path+`"}`, 403)
		}
	}))
	t.Cleanup(srv.Close)
	return ft, srv
}

func (ft *fakeTables) count(tid int64) int {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	n := 0
	for _, t := range ft.in {
		_ = t
	}
	for id := range ft.rows {
		if ft.in[id] == tid {
			n++
		}
	}
	return n
}

// Analyses kept in Pocket Tables: nothing before approval, Tier A only, a
// base of Insights' own, rows kept in step (added once, changed, removed),
// and a link switched off removes the rows that carried its data.
func TestTablesOutput(t *testing.T) {
	h := newHarness(t)
	ft, srv := newFakeTables(t)
	h.core.urls[destTables] = srv.URL
	u := h.person(ana)
	ctx := context.Background()
	if err := h.s.seedDemo(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	_, out := h.do(ana, "GET", "/api/v1/outputs/tables", nil)
	if out["output"] != nil || at(out, "destination", "on") != false {
		t.Fatalf("before approval: %v", out)
	}
	if code, _ := h.do(ana, "POST", "/api/v1/outputs/tables/send", nil); code != 409 {
		t.Fatalf("sent without approval: %d", code)
	}
	if code, out := h.do(ana, "PUT", "/api/v1/outputs/tables", map[string]any{"analyses": []string{"frequent-stops", "areas"}, "time": "6:30"}); code != 400 {
		t.Fatalf("a bad time: %d %v", code, out)
	}
	if code, out := h.do(ana, "PUT", "/api/v1/outputs/tables", map[string]any{"analyses": []string{"frequent-stops", "areas"}, "time": "06:30"}); code != 200 {
		t.Fatalf("approve: %d %v", code, out)
	}
	// the link to Tables is off: skipped, nothing sent
	_, rec := h.do(ana, "POST", "/api/v1/outputs/tables/send", nil)
	if rec["state"] != "skipped" || ft.calls != 0 {
		t.Fatalf("link off: %v (%d calls)", rec, ft.calls)
	}
	h.core.set(ana, destTables, true)
	_, rec = h.do(ana, "POST", "/api/v1/outputs/tables/send", nil)
	if rec["state"] != "sent" || !strings.Contains(fmt.Sprint(rec["detail"]), "2 analyses") || rec["tier"] != "A" {
		t.Fatalf("send: %v", rec)
	}
	_, out = h.do(ana, "GET", "/api/v1/outputs/tables", nil)
	cfg := out["config"].(map[string]any)
	tabs := cfg["tables"].(map[string]any)
	stops := int64(tabs["frequent-stops"].(float64))
	_, an := h.do(ana, "GET", "/api/v1/analyses/frequent-stops", nil)
	want := len(an["rows"].([]any))
	if want == 0 || ft.count(stops) != want || len(ft.bases) != 1 {
		t.Fatalf("frequent stops: %d rows in Tables, %d in Insights, %d bases", ft.count(stops), want, len(ft.bases))
	}
	// again: nothing changes
	_, rec = h.do(ana, "POST", "/api/v1/outputs/tables/send", nil)
	if !strings.Contains(fmt.Sprint(rec["detail"]), "0 rows added, 0 changed, 0 removed") {
		t.Fatalf("second send: %v", rec)
	}
	// Places at Tier B: frequent stops (reads Places) is no longer sent, and
	// its rows go
	h.do(ana, "PUT", "/api/v1/privacy", map[string]string{"app": "places", "tier": "B"})
	_, rec = h.do(ana, "POST", "/api/v1/outputs/tables/send", nil)
	if ft.count(stops) != 0 || !strings.Contains(fmt.Sprint(rec["detail"]), "Tier B") {
		t.Fatalf("tier B: %d rows left; %v", ft.count(stops), rec)
	}
	if code, _ := h.do(ana, "PUT", "/api/v1/outputs/tables", map[string]any{"analyses": []string{"frequent-stops"}, "time": "06:30"}); code != 400 {
		t.Fatalf("approved a Tier B analysis: %d", code)
	}
	h.do(ana, "PUT", "/api/v1/privacy", map[string]string{"app": "places", "tier": "A"})
	// approve again (Places is A again) and send: the rows are back
	h.do(ana, "PUT", "/api/v1/outputs/tables", map[string]any{"analyses": []string{"frequent-stops", "areas"}, "time": "06:30"})
	h.do(ana, "POST", "/api/v1/outputs/tables/send", nil)
	if ft.count(stops) != want {
		t.Fatalf("approved again: %d rows", ft.count(stops))
	}
	// Places switched off: the rows that carried its data are removed
	h.s.revoke(ctx, u.ID, "places", "switched off in Core")
	deadline := time.Now().Add(5 * time.Second)
	for ft.count(stops) != 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if ft.count(stops) != 0 {
		t.Fatalf("after Places went off: %d rows left", ft.count(stops))
	}
	// withdrawn with remove: every row Insights put there goes
	if code, out := h.do(ana, "DELETE", "/api/v1/outputs/tables?remove=1", nil); code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
	ft.mu.Lock()
	left := len(ft.rows)
	ft.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d rows left after withdrawing with remove", left)
	}
}
