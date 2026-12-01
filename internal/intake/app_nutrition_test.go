package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureNutrition reads testdata/records/nutrition.json (the app's
// answer over its test data) the way Insights reads the live route.
func readFixtureNutrition(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/nutrition.json")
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
	spec := Feeds["nutrition"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "nutrition"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["nutrition"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, ans.Meta.Fields
}

func TestNutritionRecords(t *testing.T) {
	b, insp, listed := readFixtureNutrition(t)
	if b.Schema != "nutrition/1" || b.Records != 2 || b.Dropped != 0 || b.DateMin != "2026-11-20" || b.DateMax != "2026-11-21" {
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
	oats := rows[0].(map[string]any)
	if oats["record_id"] != "entry:2" || oats["path"] != "/?date=2026-11-20" || oats["date"] != "2026-11-20" || oats["food"] != "Rolled oats" ||
		oats["brand"] != "Mills" || oats["meal"] != "breakfast" || oats["kcal"] != 296.0 || oats["protein_g"] != 10.4 || oats["amount"] != 80.0 ||
		oats["food_id"] != int64(1) || oats["sat_fat_g"] != 0.96 {
		t.Fatalf("oats %#v", oats)
	}
	if burek := rows[1].(map[string]any); burek["record_id"] != "entry:3" || burek["kcal"] != 620.0 || burek["fiber_g"] != nil || burek["food_id"] != nil || burek["source"] != "quick" {
		t.Fatalf("burek %#v", burek)
	}
	for kind, fields := range Specs["nutrition"].Fields() {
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
