package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureClips reads testdata/records/clips.json (Pocket Clips' records
// route over its test data) the way Insights reads the live route.
func readFixtureClips(t *testing.T) (*Batch, *Inspector) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/clips.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["clips"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "clips"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["clips"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp
}

func TestClipsSpec(t *testing.T) {
	b, insp := readFixtureClips(t)
	if b.Schema != "clips/1" || b.Records != 6 || b.Dropped != 0 || b.DateMin != "2026-09-01" || b.DateMax != "2026-12-01" {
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
	clips, snippets, quicklinks := tables["clips"], tables["snippets"], tables["quicklinks"]
	if len(clips) != 3 || len(snippets) != 2 || len(quicklinks) != 1 {
		t.Fatalf("tables %d %d %d", len(clips), len(snippets), len(quicklinks))
	}
	c1 := clips[0].(map[string]any)
	if c1["record_id"] != "clip:1" || c1["date"] != "2026-11-28" || c1["path"] != "/clipboard" || c1["kind"] != "text" || c1["domain"] != "" ||
		c1["source_app"] != "Firefox" || c1["copy_count"] != int64(3) || c1["pinned"] != true || c1["last_copied_on"] != "2026-11-30" || c1["chars"] != int64(22) {
		t.Fatalf("clip %#v", c1)
	}
	if c2 := clips[1].(map[string]any); c2["record_id"] != "clip:2" || c2["kind"] != "link" || c2["domain"] != "example.org" || c2["source_app"] != "Safari" {
		t.Fatalf("clip %#v", c2)
	}
	s1 := snippets[0].(map[string]any)
	if s1["record_id"] != "snippet:1" || s1["date"] != "2026-10-02" || s1["path"] != "/snippets?edit=1" || s1["name"] != "Email signature" ||
		s1["folder"] != "Work" || s1["keyword"] != "sig" || s1["use_count"] != int64(12) || s1["last_used_on"] != "2026-11-30" || s1["chars"] != int64(29) {
		t.Fatalf("snippet %#v", s1)
	}
	if s2 := snippets[1].(map[string]any); s2["last_used_on"] != nil || s2["use_count"] != int64(0) {
		t.Fatalf("snippet %#v", s2)
	}
	q1 := quicklinks[0].(map[string]any)
	if q1["record_id"] != "quicklink:1" || q1["date"] != "2026-09-01" || q1["path"] != "/quicklinks?edit=1" || q1["domain"] != "docs.example.com" || q1["use_count"] != int64(4) {
		t.Fatalf("quicklink %#v", q1)
	}

	// every field the spec reads is one the app lists
	raw, err := os.ReadFile("testdata/records/clips.json")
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
	for kind, fields := range Specs["clips"].Fields() {
		listed := map[string]bool{}
		for _, f := range ans.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("the spec reads %s.%s, which Pocket Clips does not list", kind, f)
			}
		}
	}
}
