package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureWardrobe reads testdata/records/wardrobe.json (the app's
// answer over its test data) the way Insights reads the live route.
func readFixtureWardrobe(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/wardrobe.json")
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
	spec := Feeds["wardrobe"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "wardrobe"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["wardrobe"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, ans.Meta.Fields
}

func TestWardrobeRecords(t *testing.T) {
	b, insp, listed := readFixtureWardrobe(t)
	if b.Schema != "wardrobe/1" || b.Records != 5 || b.Dropped != 0 || b.DateMin != "2026-11-10" || b.DateMax != "2026-12-01" {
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
	items, wears, outfits := tabs["wardrobe_items"], tabs["wardrobe_wears"], tabs["wardrobe_outfits"]
	if len(items) != 2 || len(wears) != 2 || len(outfits) != 1 {
		t.Fatalf("tables %v", tabs)
	}
	shirt := items[0].(map[string]any)
	if shirt["record_id"] != "item:2" || shirt["path"] != "/closet/2" || shirt["date"] != "2026-12-01" || shirt["name"] != "Oxford shirt" ||
		shirt["price_minor"] != int64(3990) || shirt["currency"] != "EUR" || shirt["bought_on"] != "2026-02-10" || shirt["colors"] != "light blue" ||
		shirt["color_hexes"] != "#dfe8f5" || shirt["wears"] != int64(2) || shirt["per_wear_minor"] != int64(1995) || shirt["source_ref"] != "tx:9001" ||
		shirt["seasons"] != "spring, autumn" || shirt["favourite"] != true || shirt["sold_for_minor"] != nil {
		t.Fatalf("shirt %#v", shirt)
	}
	if jeans := items[1].(map[string]any); jeans["gone"] != "sold" || jeans["gone_on"] != "2026-11-20" || jeans["sold_for_minor"] != int64(1500) {
		t.Fatalf("jeans %#v", jeans)
	}
	if w := wears[0].(map[string]any); w["record_id"] != "wear:1" || w["date"] != "2026-11-10" || w["path"] != "/plan" || w["item_ids"] != "2, 3" ||
		w["pieces"] != int64(2) || w["outfit_id"] != int64(1) || w["event_ref"] != "calendar:77" || w["planned"] != false {
		t.Fatalf("wear %#v", w)
	}
	if o := outfits[0].(map[string]any); o["record_id"] != "outfit:1" || o["path"] != "/outfits/1" || o["rating"] != int64(4) || o["style"] != "smart_casual" {
		t.Fatalf("outfit %#v", o)
	}
	for kind, fields := range Specs["wardrobe"].Fields() {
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
