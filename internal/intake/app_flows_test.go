package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureFlows reads testdata/records/flows.json (Pocket Flows' records
// route over its contract test's invented flows and runs) the way Insights pulls it:
// through the feed's mirror, the spec adapter and the inspector.
func readFixtureFlows(t *testing.T) (*Batch, *Inspector, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/flows.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["flows"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "flows"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["flows"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, raw
}

func TestFlowsSpec(t *testing.T) {
	b, insp, raw := readFixtureFlows(t)
	if b.Schema != "flows/1" || b.Records != 5 || b.DateMin != "2026-11-30" || b.DateMax != "2026-12-01" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	tables := map[string][]any{}
	for _, tab := range b.Extra {
		tables[tab.Schema.Name] = tab.Rows
	}
	if len(tables["flows"]) != 2 || len(tables["runs"]) != 3 {
		t.Fatalf("tables %v", tables)
	}
	f := tables["flows"][0].(map[string]any)
	if f["record_id"] != "flow:1" || f["path"] != "/flows/1" || f["date"] != "2026-12-01" || f["name"] != "Price drop to my phone" ||
		f["enabled"] != true || f["trigger_kind"] != "event" || f["trigger_app"] != "wishlist" || f["trigger_topic"] != "wishlist.price_dropped" ||
		f["steps"] != int64(2) || f["step_kinds"] != "notify, http" || f["runs"] != int64(2) || f["failures"] != int64(1) ||
		f["last_run"] != "2026-11-30" || f["last_status"] != "failed" || f["recipe"] != "price-drop" {
		t.Fatalf("flow %#v", f)
	}
	if f2 := tables["flows"][1].(map[string]any); f2["enabled"] != false || f2["trigger_kind"] != "schedule" || f2["schedule"] != "daily" || f2["trigger_app"] != "" {
		t.Fatalf("flow %#v", f2)
	}
	r := tables["runs"][0].(map[string]any)
	if r["record_id"] != "run:1" || r["path"] != "/runs/1" || r["date"] != "2026-11-30" || r["flow_id"] != int64(1) || r["flow"] != "Price drop to my phone" ||
		r["status"] != "ok" || r["ok"] != true || r["steps_done"] != int64(2) || r["duration_ms"] != int64(2500) || r["started_at"] != "2026-11-30T08:00:00.000Z" {
		t.Fatalf("run %#v", r)
	}
	if r2 := tables["runs"][1].(map[string]any); r2["status"] != "failed" || r2["ok"] != false || r2["duration_ms"] != int64(31000) {
		t.Fatalf("run %#v", r2)
	}
	if r3 := tables["runs"][2].(map[string]any); r3["date"] != "2026-12-01" || r3["status"] != "stopped" || r3["ok"] != true || r3["duration_ms"] != int64(250) {
		t.Fatalf("run %#v", r3)
	}
	// every field the spec reads is one the app lists
	var ans struct {
		Meta struct {
			Fields map[string][]string `json:"fields"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	for kind, fields := range Specs["flows"].Fields() {
		listed := map[string]bool{}
		for _, f := range ans.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("%s.%s is read but not listed by Pocket Flows", kind, f)
			}
		}
	}
}
