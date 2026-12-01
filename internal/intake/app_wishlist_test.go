package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureWishlist reads testdata/records/wishlist.json (the app's
// answer over its test data) the way Insights reads the live route.
func readFixtureWishlist(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/wishlist.json")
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
	spec := Feeds["wishlist"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "wishlist"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["wishlist"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, ans.Meta.Fields
}

func TestWishlistRecords(t *testing.T) {
	b, insp, listed := readFixtureWishlist(t)
	if b.Schema != "wishlist/1" || b.Records != 2 || b.Dropped != 0 || b.DateMin != "2026-12-01" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	rows := b.Extra[0].Rows
	if len(rows) != 2 {
		t.Fatalf("rows %v", rows)
	}
	printer := rows[0].(map[string]any)
	if printer["record_id"] != "wish:2" || printer["path"] != "/wishes/2" || printer["date"] != "2026-12-01" || printer["title"] != "3D printer" ||
		printer["price_minor"] != int64(79900) || printer["currency"] != "EUR" || printer["target_price_minor"] != int64(69900) || printer["status"] != "wanted" ||
		printer["store"] != "Prusa" || printer["tags"] != "making, tools" || printer["list_name"] != "Workshop" || printer["money_tx_id"] != nil || printer["bought_date"] != nil {
		t.Fatalf("printer %#v", printer)
	}
	scarf := rows[1].(map[string]any)
	if scarf["record_id"] != "wish:3" || scarf["status"] != "bought" || scarf["bought_date"] != "2026-11-28" || scarf["bought_price_minor"] != int64(4200) ||
		scarf["bought_currency"] != "BAM" || scarf["money_tx_id"] != int64(9001) || scarf["inventory_item_id"] != int64(41) || scarf["list_kind"] != "gifts" {
		t.Fatalf("scarf %#v", scarf)
	}
	for kind, fields := range Specs["wishlist"].Fields() {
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
