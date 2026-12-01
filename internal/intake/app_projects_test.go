package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureProjects reads testdata/records/projects.json (Pocket Projects' records
// route over its contract test's invented projects) the way Insights pulls it:
// through the feed's mirror, the spec adapter and the inspector.
func readFixtureProjects(t *testing.T) (*Batch, *Inspector, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/projects.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["projects"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "projects"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["projects"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, raw
}

func TestProjectsSpec(t *testing.T) {
	b, insp, raw := readFixtureProjects(t)
	if b.Schema != "projects/1" || b.Records != 6 || b.DateMin != "2026-11-24" || b.DateMax != "2026-12-01" {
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
	if len(tables["projects"]) != 1 || len(tables["issues"]) != 3 || len(tables["time_entries"]) != 2 {
		t.Fatalf("tables %v", tables)
	}
	p := tables["projects"][0].(map[string]any)
	if p["record_id"] != "project:1" || p["path"] != "/project/1" || p["date"] != "2026-12-01" || p["name"] != "Shop relaunch" ||
		p["status"] != "started" || p["health"] != "at_risk" || p["teams"] != "WEB" || p["lead_is_me"] != true ||
		p["start_date"] != "2026-11-02" || p["target_date"] != "2026-12-20" || p["completed"] != nil || p["issues"] != int64(3) ||
		p["issues_completed"] != int64(1) || p["issues_blocked"] != int64(1) || p["minutes"] != int64(165) || p["contact_ids"] != "c-42" || p["points"] != 3.0 {
		t.Fatalf("project %#v", p)
	}
	is := tables["issues"][0].(map[string]any)
	if is["record_id"] != "issue:1" || is["path"] != "/issue/WEB-1" || is["identifier"] != "WEB-1" || is["title"] != "Checkout page" ||
		is["team"] != "WEB" || is["project_id"] != int64(1) || is["parent_id"] != nil || is["status"] != "Todo" || is["state_type"] != "unstarted" ||
		is["priority"] != int64(1) || is["estimate"] != 3.0 || is["labels"] != "frontend" || is["due"] != "2026-12-10" ||
		is["blocked_by"] != int64(1) || is["sub_issues"] != int64(1) || is["comments"] != int64(1) || is["minutes"] != int64(120) {
		t.Fatalf("issue %#v", is)
	}
	if done := tables["issues"][1].(map[string]any); done["state_type"] != "completed" || done["completed"] != "2026-12-01" || done["due"] != nil {
		t.Fatalf("issue %#v", done)
	}
	te := tables["time_entries"][0].(map[string]any)
	if te["record_id"] != "time:1" || te["path"] != "/issue/WEB-1" || te["date"] != "2026-11-24" || te["minutes"] != int64(90) ||
		te["issue_id"] != int64(1) || te["project_id"] != int64(1) || te["source"] != "time" || te["external_id"] != "731" {
		t.Fatalf("time %#v", te)
	}
	if te2 := tables["time_entries"][1].(map[string]any); te2["date"] != "2026-11-25" || te2["minutes"] != int64(45) || te2["source"] != "" {
		t.Fatalf("time %#v", te2)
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
	for kind, fields := range Specs["projects"].Fields() {
		listed := map[string]bool{}
		for _, f := range ans.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("%s.%s is read but not listed by Pocket Projects", kind, f)
			}
		}
	}
}
