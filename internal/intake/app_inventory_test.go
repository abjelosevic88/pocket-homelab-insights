package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureInventory reads testdata/records/inventory.json (the app's
// answer over its test data) the way Insights reads the live route.
func readFixtureInventory(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/inventory.json")
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		Meta struct {
			Fields map[string][]string `json:"fields"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	spec := Feeds["inventory"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "inventory"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["inventory"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, ans.Meta.Fields
}

func TestInventoryRecords(t *testing.T) {
	b, insp, listed := readFixtureInventory(t)
	if b.Schema != "inventory/1" || b.Records != 5 || b.Dropped != 0 {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	tabs := map[string][]any{}
	for _, tab := range b.Extra {
		tabs[tab.Schema.Table()] = tab.Rows
	}
	items, moves := tabs["inventory_items"], tabs["inventory_movements"]
	if len(items) != 2 || len(moves) != 3 {
		t.Fatalf("tables %v", tabs)
	}
	drill := items[0].(map[string]any)
	if drill["record_id"] != "item:2" || drill["path"] != "/items/2" || drill["date"] != "2026-12-01" || drill["name"] != "Cordless drill" ||
		drill["price_minor"] != int64(12990) || drill["currency"] != "BAM" || drill["purchase_date"] != "2026-03-14" || drill["brand"] != "Bosch" ||
		drill["model"] != "GSR 12V-15" || drill["category"] != "Tools" || drill["location"] != "Garage" || drill["tags"] != "power tools, diy" || drill["archived"] != true {
		t.Fatalf("drill %#v", drill)
	}
	if coffee := items[1].(map[string]any); coffee["price_minor"] != int64(1250) || coffee["expiry_date"] != "2027-05-01" || coffee["quantity"] != 2.0 || coffee["tags"] != "" {
		t.Fatalf("coffee %#v", coffee)
	}
	if used := moves[2].(map[string]any); used["record_id"] != "movement:4" || used["date"] != "2026-11-25" || used["path"] != "/items/3" ||
		used["item_id"] != int64(3) || used["delta"] != -1.0 || used["quantity_after"] != 2.0 {
		t.Fatalf("movement %#v", used)
	}
	for kind, fields := range Specs["inventory"].Fields() {
		have := map[string]bool{}
		for _, f := range listed[kind] {
			have[f] = true
		}
		for _, f := range fields {
			if !have[f] {
				t.Errorf("Insights reads %s.%s, which the app does not list", kind, f)
			}
		}
	}
}
