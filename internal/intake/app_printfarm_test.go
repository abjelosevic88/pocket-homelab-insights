package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixturePrintfarm reads Pocket Print Farm's pocket:records answer over
// its demo data the way a pull does: feed → mirror → document → adapter.
func readFixturePrintfarm(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/printfarm.json")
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
	spec := Feeds["printfarm"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 64<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "printfarm"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["printfarm"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, head.Meta.Fields
}

func TestPrintfarmRecords(t *testing.T) {
	b, insp, listed := readFixturePrintfarm(t)
	if b.Schema != "printfarm/1" || b.Records != 547 || b.Dropped != 0 {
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
	prints := tables["prints"].Rows
	if len(prints) != 520 || len(tables["jobs"].Rows) != 9 || len(tables["spools"].Rows) != 14 || len(tables["printers"].Rows) != 4 {
		t.Fatalf("rows: %d prints, %d jobs, %d spools, %d printers", len(prints), len(tables["jobs"].Rows), len(tables["spools"].Rows), len(tables["printers"].Rows))
	}
	first := prints[0].(map[string]any)
	if first["record_id"] != "print:1" || first["date"] != "2026-03-01" || first["path"] != "/prints/1" || first["title"] != "Spool holder axle" ||
		first["printer"] != "Mk4" || first["material"] != "PETG" || first["status"] != "done" || first["cost"] != int64(58) ||
		first["filament_cost"] != int64(40) || first["seconds"] != int64(4242) || first["grams"] != 16.1 || first["currency"] != "EUR" {
		t.Fatalf("print %#v", first)
	}
	if second := prints[1].(map[string]any); second["status"] != "failed" || second["fail_reason"] != "spaghetti" || second["printer"] != "Ender" {
		t.Fatalf("print %#v", second)
	}
	pr := tables["printers"].Rows[0].(map[string]any)
	if pr["record_id"] != "printer:1" || pr["path"] != "/printers/1" || pr["date"] != "2025-10-27" || pr["model"] != "Prusa MK4" || pr["price"] != int64(109900) {
		t.Fatalf("printer %#v", pr)
	}
	sp := tables["spools"].Rows[0].(map[string]any)
	if sp["record_id"] != "spool:1" || sp["date"] != "2026-08-03" || sp["brand"] != "Prusament" || sp["price"] != int64(2499) || sp["left_g"] != 388.0 {
		t.Fatalf("spool %#v", sp)
	}
	// every field the spec reads is one the app lists
	for kind, fields := range Specs["printfarm"].Fields() {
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
