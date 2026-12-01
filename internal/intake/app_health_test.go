package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"slices"
	"testing"
)

// readFixtureHealth reads the records answer the way spec_test.go's
// readRecords does: through the feed, the mirror, the document and the
// adapter.
func readFixtureHealth(t *testing.T, answer []byte) (*Batch, *Inspector) {
	t.Helper()
	spec := Feeds["health"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(answer), 1<<22, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "health"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["health"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp
}

func TestHealthRecords(t *testing.T) {
	raw, err := os.ReadFile("testdata/records/health.json")
	if err != nil {
		t.Fatal(err)
	}
	b, insp := readFixtureHealth(t, raw)
	if b.Schema != "health/1" || b.Records != 16 || b.DateMin != "2026-11-20" || b.DateMax != "2026-11-20" {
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
	if len(tables["measurements"]) != 9 || len(tables["workouts"]) != 1 || len(tables["nights"]) != 1 || len(tables["goals"]) != 5 {
		t.Fatalf("tables %d %d %d %d", len(tables["measurements"]), len(tables["workouts"]), len(tables["nights"]), len(tables["goals"]))
	}
	bp := tables["measurements"][0].(map[string]any)
	if bp["record_id"] != "measurement:blood_pressure:2026-11-20" || bp["date"] != "2026-11-20" || bp["path"] != "/metrics/blood_pressure" ||
		bp["value"] != 121.0 || bp["value2"] != 79.0 || bp["unit"] != "mmHg" || bp["readings"] != int64(1) {
		t.Fatalf("measurement %#v", bp)
	}
	w := tables["workouts"][0].(map[string]any)
	if w["record_id"] != "workout:1" || w["date"] != "2026-11-20" || w["path"] != "/workouts/1" || w["kind"] != "running" || w["name"] != "Easy 5k" ||
		w["duration_s"] != int64(2100) || w["distance_m"] != 5200.0 || w["energy_kcal"] != 310.0 || w["place"] != "Sarajevo" || w["habit_id"] != int64(3) {
		t.Fatalf("workout %#v", w)
	}
	n := tables["nights"][0].(map[string]any)
	if n["record_id"] != "sleep:1" || n["date"] != "2026-11-20" || n["path"] != "/sleep" || n["asleep_s"] != int64(24480) || n["deep_s"] != int64(3960) {
		t.Fatalf("night %#v", n)
	}
	g := tables["goals"][0].(map[string]any)
	if g["record_id"] != "goal:1" || g["metric"] != "steps" || g["target"] != 8000.0 || g["active"] != true || g["path"] != "/goals" {
		t.Fatalf("goal %#v", g)
	}
	// the app lists every field the spec reads
	var ans struct {
		Meta struct {
			Fields map[string][]string `json:"fields"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	for kind, fields := range Specs["health"].Fields() {
		for _, f := range fields {
			if !slices.Contains(ans.Meta.Fields[kind], f) {
				t.Errorf("%s.%s is read but not listed by Pocket Health", kind, f)
			}
		}
	}
	if Specs["health"].Tier != "C" {
		t.Error("health must default to Tier C")
	}
}
