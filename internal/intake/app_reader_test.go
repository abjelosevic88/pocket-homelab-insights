package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureReader reads testdata/records/reader.json (Pocket Reader's
// pocket:records answer over its demo data) the way a pull does.
func readFixtureReader(t *testing.T) (*Batch, *Inspector, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/reader.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["reader"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<24, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "reader"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["reader"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, raw
}

func TestReaderRecords(t *testing.T) {
	b, insp, raw := readFixtureReader(t)
	if b.Schema != "reader/1" || b.Records != 82 || b.Dropped != 0 {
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
	if len(tables["articles"]) != 59 || len(tables["highlights"]) != 16 || len(tables["feeds"]) != 7 {
		t.Fatalf("rows: %d articles, %d highlights, %d feeds", len(tables["articles"]), len(tables["highlights"]), len(tables["feeds"]))
	}
	byID := func(name, id string) map[string]any {
		for _, r := range tables[name] {
			if m := r.(map[string]any); m["record_id"] == id {
				return m
			}
		}
		t.Fatalf("%s %s missing", name, id)
		return nil
	}
	// a post read from a feed
	if r := byID("articles", "article:2"); r["date"] != "2026-11-30" || r["path"] != "/a/2" || r["title"] != "Why your bread needs a longer rest" ||
		r["site"] != "The Slow Kitchen" || r["domain"] != "slowkitchen.example" || r["feed_id"] != int64(1) || r["kind"] != "post" ||
		r["status"] != "read" || r["is_read"] != true || r["read_on"] != "2026-11-30" || r["words"] != int64(277) || r["minutes"] != int64(2) {
		t.Fatalf("article 2: %#v", r)
	}
	// a page saved to read later, part read, with tags
	if r := byID("articles", "article:67"); r["date"] != "2026-12-01" || r["path"] != "/a/67" || r["kind"] != "page" || r["status"] != "reading" ||
		r["tags"] != "web, reading" || r["progress"] != 0.62 || r["saved"] != true || r["is_read"] != false || r["words"] != int64(364) || r["highlights"] != int64(3) {
		t.Fatalf("article 67: %#v", r)
	}
	// an archived page
	if r := byID("articles", "article:73"); r["date"] != "2026-11-28" || r["status"] != "archived" || r["archived"] != true || r["archived_on"] != "2026-11-28" {
		t.Fatalf("article 73: %#v", r)
	}
	if r := byID("highlights", "highlight:1"); r["date"] != "2026-12-01" || r["path"] != "/a/67" || r["article_id"] != int64(67) || r["color"] != "yellow" {
		t.Fatalf("highlight 1: %#v", r)
	}
	if r := byID("feeds", "feed:1"); r["path"] != "/feed/1" || r["title"] != "The Slow Kitchen" || r["folder"] != "Cooking" || r["posts"] != int64(13) || r["subscribed_on"] != "2026-12-01" {
		t.Fatalf("feed 1: %#v", r)
	}
	if _, dated := byID("feeds", "feed:1")["date"]; dated {
		t.Fatal("feeds are not dated")
	}
	// every field the spec reads is one Reader lists
	var ans struct {
		Meta struct {
			Fields map[string][]string `json:"fields"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	for kind, fields := range Specs["reader"].Fields() {
		listed := map[string]bool{}
		for _, f := range ans.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("the spec reads %s.%s, which Reader does not list", kind, f)
			}
		}
	}
}
