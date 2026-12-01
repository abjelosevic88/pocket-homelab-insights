package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureMovement reads testdata/records/movement.json (Pocket
// Movement's answer over its contract test's data) the way a pull does.
func readFixtureMovement(t *testing.T) (*Batch, *Inspector, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/movement.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["movement"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "movement"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["movement"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, raw
}

func TestMovementSpec(t *testing.T) {
	b, insp, raw := readFixtureMovement(t)
	if b.Schema != "movement/1" || b.Records != 9 || b.DateMin != "2026-11-19" || b.DateMax != "2026-11-20" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	tables := map[string][]map[string]any{}
	for _, tab := range b.Extra {
		for _, r := range tab.Rows {
			tables[tab.Schema.Name] = append(tables[tab.Schema.Name], r.(map[string]any))
		}
	}
	if len(tables["places"]) != 3 || len(tables["visits"]) != 3 || len(tables["journeys"]) != 2 || len(tables["days"]) != 1 {
		t.Fatalf("tables %v", tables)
	}
	home, cafe := tables["places"][0], tables["places"][1]
	if home["record_id"] != "place:1" || home["name"] != "Home" || home["lat"] != nil || home["path"] != "/places/1" || home["last_visit"] != "2026-11-20" {
		t.Errorf("home %#v", home)
	}
	if cafe["lat"] != 43.856 || cafe["lng"] != 18.401 || cafe["city"] != "Sarajevo" || cafe["country"] != "BA" || cafe["visits"] != int64(1) || cafe["total_minutes"] != int64(73) {
		t.Errorf("cafe %#v", cafe)
	}
	if v := tables["visits"][1]; v["record_id"] != "visit:2" || v["date"] != "2026-11-20" || v["path"] != "/timeline/2026-11-20" ||
		v["place"] != "Cafe Tito" || v["place_id"] != int64(2) || v["minutes"] != int64(73) || v["status"] != "suggested" {
		t.Errorf("visit %#v", v)
	}
	if j := tables["journeys"][0]; j["record_id"] != "journey:1" || j["date"] != "2026-11-20" || j["distance_km"] != 5.43 || j["minutes"] != int64(20) ||
		j["mode"] != "driving" || j["countries"] != "BA" || j["from_place"] != "Home" || j["to_place"] != "Cafe Tito" || j["to_place_id"] != int64(2) {
		t.Errorf("journey %#v", j)
	}
	if d := tables["days"][0]; d["record_id"] != "day:2026-11-20" || d["path"] != "/timeline/2026-11-20" || d["distance_km"] != 6.63 || d["moving_minutes"] != int64(35) {
		t.Errorf("day %#v", d)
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
	for kind, fields := range Specs["movement"].Fields() {
		listed := map[string]bool{}
		for _, f := range ans.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("the spec reads %s.%s, which Movement does not list", kind, f)
			}
		}
	}
}
