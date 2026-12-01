package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureHome reads Pocket Home's pocket:records answer over
// its demo data the way a pull does: feed → mirror → document → adapter.
func readFixtureHome(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/home.json")
	if err != nil {
		t.Fatal(err)
	}
	var head struct {
		Meta struct {
			Fields map[string][]string `json:"fields"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		t.Fatal(err)
	}
	spec := Feeds["home"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 64<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "home"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["home"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, head.Meta.Fields
}

func TestHomeRecords(t *testing.T) {
	b, insp, listed := readFixtureHome(t)
	if b.Schema != "home/1" || b.Records != 474 || b.Dropped != 0 {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	tables := map[string]Table{}
	for _, tab := range b.Extra {
		tables[tab.Schema.Name] = tab
	}
	log := tables["log"].Rows
	if len(log) != 389 || len(tables["upkeep"].Rows) != 64 || len(tables["things"].Rows) != 14 || len(tables["homes"].Rows) != 2 || len(tables["pros"].Rows) != 5 {
		t.Fatalf("rows: %d log, %d upkeep, %d things, %d homes, %d pros", len(log), len(tables["upkeep"].Rows), len(tables["things"].Rows), len(tables["homes"].Rows), len(tables["pros"].Rows))
	}
	first := log[0].(map[string]any)
	if first["record_id"] != "record:1" || first["date"] != "2025-12-10" || first["path"] != "/log/1" || first["title"] != "Annual boiler service" ||
		first["kind"] != "maintenance" || first["thing"] != "Gas boiler" || first["room"] != "Utility room" || first["category"] != "heating" ||
		first["pro"] != "CoolAir Service" || first["job_id"] != int64(1) || first["cost"] != int64(11500) || first["currency"] != "EUR" {
		t.Fatalf("log %#v", first)
	}
	if third := log[2].(map[string]any); third["record_id"] != "record:3" || third["kind"] != "repair" || third["cost"] != int64(9800) || third["date"] != "2025-07-07" || third["job_id"] != nil {
		t.Fatalf("log %#v", third)
	}
	th := tables["things"].Rows[0].(map[string]any)
	if th["record_id"] != "thing:1" || th["path"] != "/things/1" || th["date"] != "2016-10-14" || th["brand"] != "Vaillant" || th["price"] != int64(215000) ||
		th["warranty_until"] != "2026-10-12" || th["vendor"] != "Thermo Centar" {
		t.Fatalf("thing %#v", th)
	}
	if h := tables["homes"].Rows[0].(map[string]any); h["record_id"] != "home:1" || h["name"] != "Linden Street house" || h["year_built"] != int64(1987) || h["address"] != nil {
		t.Fatalf("home %#v", h)
	}
	// every field the spec reads is one the app lists
	for kind, fields := range Specs["home"].Fields() {
		have := map[string]bool{}
		for _, f := range listed[kind] {
			have[f] = true
		}
		for _, f := range fields {
			if !have[f] {
				t.Errorf("%s.%s is read but not listed by the app", kind, f)
			}
		}
	}
}
