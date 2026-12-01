package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureParcels reads Pocket Parcels' pocket:records answer over
// its demo data the way a pull does: feed → mirror → document → adapter.
func readFixtureParcels(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/parcels.json")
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
	spec := Feeds["parcels"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 64<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "parcels"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["parcels"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, head.Meta.Fields
}

func TestParcelsRecords(t *testing.T) {
	b, insp, listed := readFixtureParcels(t)
	if b.Schema != "parcels/1" || b.Records != 47 || b.Dropped != 0 || b.DateMin != "2026-06-06" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	if len(b.Extra) != 1 || len(b.Extra[0].Rows) != 47 {
		t.Fatalf("tables %+v", b.Extra)
	}
	rows := b.Extra[0].Rows
	first := rows[0].(map[string]any)
	if first["record_id"] != "parcel:1" || first["date"] != "2026-06-06" || first["path"] != "/parcels/1" || first["title"] != "Wireless earbuds" ||
		first["shop"] != "AliExpress" || first["carrier"] != "cainiao" || first["status"] != "delivered" || first["price"] != int64(2399) ||
		first["extra_cost"] != int64(600) || first["currency"] != "EUR" || first["shipped_on"] != "2026-06-08" || first["delivered_on"] != "2026-06-21" ||
		first["steps"] != int64(10) || first["archived"] != true {
		t.Fatalf("parcel %#v", first)
	}
	if second := rows[1].(map[string]any); second["shop"] != "Amazon.de" || second["price"] != int64(1899) || second["extra_cost"] != nil {
		t.Fatalf("parcel %#v", second)
	}
	sent := rows[44].(map[string]any)
	if sent["record_id"] != "parcel:45" || sent["direction"] != "out" || sent["price"] != nil || sent["extra_cost"] != int64(650) || sent["delivered_on"] != nil {
		t.Fatalf("sent parcel %#v", sent)
	}
	// every field the spec reads is one the app lists
	for kind, fields := range Specs["parcels"].Fields() {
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
