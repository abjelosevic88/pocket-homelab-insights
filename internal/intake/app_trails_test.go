package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureTrails reads testdata/records/trails.json (Pocket Trails'
// pocket:records answer over its demo and test data) the way a pull does:
// feed → mirror → document → adapter.
func readFixtureTrails(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/trails.json")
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
	spec := Feeds["trails"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 16<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "trails"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["trails"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, head.Meta.Fields
}

func TestTrailsSpec(t *testing.T) {
	b, insp, listed := readFixtureTrails(t)
	if b.Schema != "trails/1" || b.Records != 96 || b.Dropped != 0 || b.DateMin != "2026-04-05" || b.DateMax != "2026-12-10" {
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
	if len(tables["outings"]) != 28 || len(tables["routes"]) != 10 || len(tables["spots"]) != 23 || len(tables["gear"]) != 35 {
		t.Fatalf("tables: %d outings, %d routes, %d spots, %d gear", len(tables["outings"]), len(tables["routes"]), len(tables["spots"]), len(tables["gear"]))
	}
	o := tables["outings"][27].(map[string]any)
	if o["record_id"] != "outing:28" || o["date"] != "2026-06-13" || o["path"] != "/outings/28" || o["title"] != "Treskavica weekend" ||
		o["status"] != "done" || o["route_id"] != int64(10) || o["route_name"] != "Old ridge path" || o["rating"] != int64(5) ||
		o["distance_m"] != 1523.0 || o["minutes"] != int64(450) || o["start_lat"] != 43.812 || o["start_lng"] != 18.457 ||
		o["people"] != "Test Friend" || o["people_emails"] != "friend@example.com" || o["trip_ref"] != "travel:3" ||
		o["calendar_ref"] != "calendar:44" || o["health_ref"] != "health:81" || o["note_ref"] != "notes:17" {
		t.Fatalf("outing %#v", o)
	}
	r := tables["routes"][9].(map[string]any)
	if r["record_id"] != "route:10" || r["path"] != "/routes/10" || r["name"] != "Old ridge path" || r["level"] != "hard" || r["archived"] != true ||
		r["start_name"] != "Trnovo" || r["end_lat"] != 43.823 || r["outings_done"] != int64(1) || r["last_done"] != "2026-06-13" || r["tags"] != "archived" {
		t.Fatalf("route %#v", r)
	}
	if _, dated := r["date"]; dated {
		t.Fatalf("routes are not dated: %#v", r)
	}
	sp := tables["spots"][22].(map[string]any)
	if sp["record_id"] != "spot:23" || sp["path"] != "/routes/10" || sp["name"] != "Platno lake" || sp["lat"] != 43.612 || sp["lng"] != 18.388 || sp["place_ref"] != "places:12" {
		t.Fatalf("spot %#v", sp)
	}
	g := tables["gear"][34].(map[string]any)
	if g["record_id"] != "gear:35" || g["path"] != "/gear" || g["name"] != "Tent" || g["weight_g"] != int64(1400) || g["inventory_ref"] != "inventory:9" {
		t.Fatalf("gear %#v", g)
	}
	// every field the spec reads is one Trails lists
	for kind, fields := range Specs["trails"].Fields() {
		have := map[string]bool{}
		for _, f := range listed[kind] {
			have[f] = true
		}
		for _, f := range fields {
			if !have[f] {
				t.Errorf("%s.%s is read but Trails does not list it", kind, f)
			}
		}
	}
}
