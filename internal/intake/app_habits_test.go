package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"slices"
	"testing"
)

// readFixtureHabits reads the records answer the way spec_test.go's
// readRecords does: through the feed, the mirror, the document and the
// adapter.
func readFixtureHabits(t *testing.T, answer []byte) (*Batch, *Inspector) {
	t.Helper()
	spec := Feeds["habits"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(answer), 1<<22, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "habits"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["habits"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp
}

func TestHabitsRecords(t *testing.T) {
	raw, err := os.ReadFile("testdata/records/habits.json")
	if err != nil {
		t.Fatal(err)
	}
	b, insp := readFixtureHabits(t, raw)
	if b.Schema != "habits/1" || b.Records != 12 || b.DateMin != "2026-11-02" || b.DateMax != "2026-11-06" {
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
	if len(tables["habits"]) != 6 || len(tables["checkins"]) != 6 {
		t.Fatalf("tables %d %d", len(tables["habits"]), len(tables["checkins"]))
	}
	byID := map[string]map[string]any{}
	for _, rows := range tables {
		for _, r := range rows {
			m := r.(map[string]any)
			byID[m["record_id"].(string)] = m
		}
	}
	h := byID["habit:h1"]
	if h == nil || h["name"] != "Morning walk" || h["type"] != "habit" || h["weekdays"] != "1, 3, 5" || h["target_per_week"] != int64(3) ||
		h["start_date"] != "2026-11-01" || h["end_date"] != nil || h["ended"] != false || h["path"] != "/manage" {
		t.Fatalf("habit %#v", h)
	}
	if r := byID["habit:h2"]; r["end_date"] != "2026-11-20" || r["ended"] != true {
		t.Fatalf("ended habit %#v", r)
	}
	if w := byID["habit:t7"]; w["type"] != "tracker" || w["kind"] != "number" || w["unit"] != "l" || w["max_value"] != 4.0 || w["higher_is_better"] != true {
		t.Fatalf("tracker %#v", w)
	}
	c := byID["checkin:h1:2026-11-04"]
	if c == nil || c["date"] != "2026-11-04" || c["path"] != "/today/2026-11-04" || c["habit_id"] != "h1" || c["habit"] != "Morning walk" ||
		c["status"] != "missed" || c["done"] != false {
		t.Fatalf("checkin %#v", c)
	}
	if d := byID["checkin:h1:2026-11-02"]; d["status"] != "done" || d["done"] != true {
		t.Fatalf("checkin %#v", d)
	}
	if v := byID["checkin:t7:2026-11-03"]; v["type"] != "tracker" || v["value"] != 2.5 || v["unit"] != "l" || v["path"] != "/today/2026-11-03" {
		t.Fatalf("tracker day %#v", v)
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
	for kind, fields := range Specs["habits"].Fields() {
		for _, f := range fields {
			if !slices.Contains(ans.Meta.Fields[kind], f) {
				t.Errorf("%s.%s is read but not listed by Pocket Habits", kind, f)
			}
		}
	}
	if Specs["habits"].Tier != "" {
		t.Error("habits keeps the default tier")
	}
}
