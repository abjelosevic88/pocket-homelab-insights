package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureNotes reads testdata/records/notes.json (Pocket Notes' records
// route over its contract test's invented notes) the way Insights pulls it:
// through the feed's mirror, the spec adapter and the inspector.
func readFixtureNotes(t *testing.T) (*Batch, *Inspector, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/notes.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["notes"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "notes"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["notes"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, raw
}

func TestNotesSpec(t *testing.T) {
	b, insp, raw := readFixtureNotes(t)
	if b.Schema != "notes/1" || b.Records != 3 || b.DateMin != "2026-12-01" || b.DateMax != "2026-12-01" {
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
	if first["record_id"] != "note:1000000000" || first["path"] != "/note/1000000000" || first["date"] != "2026-12-01" ||
		first["title"] != "Pick a database for the shop" || first["folder"] != "Work/Decisions" || first["tags"] != "decision, shop" ||
		first["words"] != int64(41) || first["tasks_open"] != int64(1) || first["tasks_done"] != int64(1) ||
		first["attachments"] != int64(2) || first["attachment_types"] != "image/png, application/pdf" || first["updated"] != "2026-12-01" || first["pinned"] != false {
		t.Fatalf("row %#v", first)
	}
	second := rows[1].(map[string]any)
	if second["record_id"] != "note:1000000001" || second["folder"] != "Ideas" || second["pinned"] != true || second["favorite"] != true || second["attachments"] != int64(0) {
		t.Fatalf("row %#v", second)
	}
	third := rows[2].(map[string]any)
	if third["title"] != "Shopping" || third["folder"] != "" || third["tags"] != "" || third["tasks_open"] != int64(2) {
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
	for kind, fields := range Specs["notes"].Fields() {
		listed := map[string]bool{}
		for _, f := range ans.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("%s.%s is read but not listed by Pocket Notes", kind, f)
			}
		}
	}
}
