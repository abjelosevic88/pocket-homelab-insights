package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureDay reads testdata/records/day.json (Pocket Day's records
// route over its contract test's invented journal) the way Insights pulls it:
// through the feed's mirror, the spec adapter and the inspector.
func readFixtureDay(t *testing.T) (*Batch, *Inspector, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/day.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["day"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "day"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["day"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, raw
}

func TestDaySpec(t *testing.T) {
	b, insp, raw := readFixtureDay(t)
	if b.Schema != "day/1" || b.Records != 5 || b.DateMin != "2026-11-29" || b.DateMax != "2026-11-30" {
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
	if len(tables["days"]) != 2 || len(tables["moments"]) != 2 || len(tables["pins"]) != 1 {
		t.Fatalf("tables %v", tables)
	}
	d := tables["days"][0].(map[string]any)
	if d["record_id"] != "day:1" || d["path"] != "/day/2026-11-29" || d["date"] != "2026-11-29" || d["mood"] != int64(5) ||
		d["tags"] != "family, outdoors" || d["pinned"] != true || d["origin"] != "user" || d["words"] != int64(9) || d["moments"] != int64(2) {
		t.Fatalf("day %#v", d)
	}
	if d2 := tables["days"][1].(map[string]any); d2["date"] != "2026-11-30" || d2["mood"] != int64(2) || d2["tags"] != "" || d2["moments"] != int64(0) {
		t.Fatalf("day %#v", d2)
	}
	m := tables["moments"][1].(map[string]any)
	if m["record_id"] != "moment:2" || m["path"] != "/day/2026-11-29" || m["time"] != "17:40" || m["kind"] != "win" {
		t.Fatalf("moment %#v", m)
	}
	p := tables["pins"][0].(map[string]any)
	if p["record_id"] != "pin:1" || p["date"] != "2026-11-29" || p["source"] != "photos" || p["ref"] != "asset-81" {
		t.Fatalf("pin %#v", p)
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
	for kind, fields := range Specs["day"].Fields() {
		listed := map[string]bool{}
		for _, f := range ans.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("%s.%s is read but not listed by Pocket Day", kind, f)
			}
		}
	}
}
