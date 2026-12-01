package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureTravel reads Pocket Travel's pocket:records answer over
// its demo data the way a pull does: feed → mirror → document → adapter.
func readFixtureTravel(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/travel.json")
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
	spec := Feeds["travel"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 64<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "travel"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["travel"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, head.Meta.Fields
}

func TestTravelRecords(t *testing.T) {
	b, insp, listed := readFixtureTravel(t)
	if b.Schema != "travel/1" || b.Records != 51 || b.Dropped != 0 {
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
	if len(tables["trips"].Rows) != 3 || len(tables["places"].Rows) != 22 || len(tables["stays"].Rows) != 2 || len(tables["legs"].Rows) != 4 || len(tables["expenses"].Rows) != 20 {
		t.Fatalf("rows: %d trips, %d places, %d stays, %d legs, %d expenses", len(tables["trips"].Rows), len(tables["places"].Rows), len(tables["stays"].Rows),
			len(tables["legs"].Rows), len(tables["expenses"].Rows))
	}
	trip := tables["trips"].Rows[0].(map[string]any)
	if trip["record_id"] != "trip:1" || trip["date"] != "2026-11-28" || trip["path"] != "/trips/1" || trip["name"] != "Barcelona 2026" || trip["city"] != "Barcelona" ||
		trip["country"] != "Spain" || trip["end_date"] != "2026-12-07" || trip["budget"] != int64(260000) || trip["spent"] != int64(192785) || trip["currency"] != "EUR" ||
		trip["lat"] != 41.3874 || trip["status"] != "active" {
		t.Fatalf("trip %#v", trip)
	}
	if v := tables["trips"].Rows[1].(map[string]any); v["name"] != "Vienna long weekend" || v["country"] != "" || v["destination"] != "Austria" || v["spent"] != int64(97700) {
		t.Fatalf("trip %#v", v)
	}
	pl := tables["places"].Rows[0].(map[string]any)
	if pl["record_id"] != "place:1" || pl["date"] != "2026-11-29" || pl["path"] != "/trips/1/places" || pl["name"] != "Sagrada Família" || pl["price"] != int64(2600) ||
		pl["lat"] != 41.4036 || pl["status"] != "visited" {
		t.Fatalf("place %#v", pl)
	}
	leg := tables["legs"].Rows[0].(map[string]any)
	if leg["record_id"] != "leg:1" || leg["date"] != "2026-11-28" || leg["path"] != "/trips/1/stay" || leg["carrier"] != "Vueling" || leg["to_name"] != "Barcelona (BCN)" || leg["price"] != int64(17800) {
		t.Fatalf("leg %#v", leg)
	}
	var taxi map[string]any
	for _, r := range tables["expenses"].Rows {
		if m := r.(map[string]any); m["record_id"] == "expense:9" {
			taxi = m
		}
	}
	if taxi == nil || taxi["date"] != "2026-11-28" || taxi["path"] != "/trips/1/budget" || taxi["amount"] != int64(3800) || taxi["source"] != "money" ||
		taxi["money_tx_id"] != "demo-1" || taxi["trip_currency"] != "EUR" || taxi["kind"] != "actual" {
		t.Fatalf("expense %#v", taxi)
	}
	// every field the spec reads is one the app lists
	for kind, fields := range Specs["travel"].Fields() {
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
