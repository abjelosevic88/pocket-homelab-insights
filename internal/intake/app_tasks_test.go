package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureTasks reads testdata/records/tasks.json (Pocket Tasks' records
// route over its contract test's invented tasks) the way Insights pulls it:
// through the feed's mirror, the spec adapter and the inspector.
func readFixtureTasks(t *testing.T) (*Batch, *Inspector, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/tasks.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["tasks"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "tasks"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["tasks"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, raw
}

func TestTasksSpec(t *testing.T) {
	b, insp, raw := readFixtureTasks(t)
	if b.Schema != "tasks/1" || b.Records != 3 || b.DateMin != "2026-12-01" || b.DateMax != "2026-12-01" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	rows := b.Extra[0].Rows
	if len(rows) != 3 {
		t.Fatalf("rows %d", len(rows))
	}
	first := rows[0].(map[string]any)
	if first["record_id"] != "task:1" || first["path"] != "/list/3?task=1" || first["date"] != "2026-12-01" ||
		first["title"] != "Plant the hedge" || first["list"] != "Garden" || first["area"] != "Home" || first["list_id"] != int64(3) ||
		first["status"] != "open" || first["priority"] != int64(1) || first["start"] != "2026-11-20" || first["due"] != "2026-11-28" ||
		first["done"] != nil || first["estimate_minutes"] != int64(90) || first["repeating"] != true || first["tags"] != "garden, weekend" ||
		first["subtasks"] != int64(1) || first["subtasks_done"] != int64(1) || first["attachments"] != int64(1) || first["attachment_types"] != "application/pdf" {
		t.Fatalf("row %#v", first)
	}
	second := rows[1].(map[string]any)
	if second["record_id"] != "task:2" || second["parent_id"] != int64(1) || second["status"] != "done" || second["done"] != "2026-11-21" ||
		second["due"] != nil || second["estimate_minutes"] != nil || second["attachments"] != int64(0) {
		t.Fatalf("row %#v", second)
	}
	third := rows[2].(map[string]any)
	if third["path"] != "/list/1?task=3" || third["list"] != "Inbox" || third["area"] != "" || third["someday"] != true || third["priority"] != int64(5) {
		t.Fatalf("row %#v", third)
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
	for kind, fields := range Specs["tasks"].Fields() {
		listed := map[string]bool{}
		for _, f := range ans.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("%s.%s is read but not listed by Pocket Tasks", kind, f)
			}
		}
	}
}
