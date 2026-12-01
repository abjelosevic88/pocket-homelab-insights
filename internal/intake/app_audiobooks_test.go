package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureAudiobooks reads the records route's answer over Pocket
// Audiobooks' test data the way Insights does: feed, mirror, document, adapter.
func readFixtureAudiobooks(t *testing.T) (*Batch, *Inspector, []byte) {
	t.Helper()
	answer, err := os.ReadFile("testdata/records/audiobooks.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["audiobooks"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(answer), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "audiobooks"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["audiobooks"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, answer
}

func TestAudiobooksRecords(t *testing.T) {
	b, insp, answer := readFixtureAudiobooks(t)
	if b.Schema != "audiobooks/1" || b.Records != 7 || b.DateMin != "2026-11-01" || b.DateMax != "2026-11-03" {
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
	if len(tables["listens"]) != 3 || len(tables["finishes"]) != 1 || len(tables["books"]) != 3 {
		t.Fatalf("tables %v", tables)
	}
	l := tables["listens"][1].(map[string]any)
	if l["record_id"] != "listen:2" || l["date"] != "2026-11-02" || l["path"] != "/book/li-Alice-1" || l["minutes"] != 30.5 ||
		l["title"] != "Alice The Hobbit" || l["author"] != "J. R. R. Tolkien" || l["source"] != "native" {
		t.Fatalf("listen %#v", l)
	}
	if l := tables["listens"][0].(map[string]any); l["genres"] != "Fantasy, Classic" || l["series"] != "Middle-earth" || l["minutes"] != 60.0 {
		t.Fatalf("listen %#v", l)
	}
	f := tables["finishes"][0].(map[string]any)
	if f["record_id"] != "finish:1" || f["date"] != "2026-11-02" || f["path"] != "/book/li-Alice-1" || f["duration_minutes"] != 600.0 {
		t.Fatalf("finish %#v", f)
	}
	bk := tables["books"][0].(map[string]any)
	if bk["record_id"] != "book:li-Alice-1" || bk["path"] != "/book/li-Alice-1" || bk["listened_minutes"] != 90.5 || bk["sessions"] != int64(2) ||
		bk["finished"] != true || bk["finished_on"] != "2026-11-02" || bk["first_listened"] != "2026-11-01" || bk["up_next"] != false {
		t.Fatalf("book %#v", bk)
	}
	if bk := tables["books"][2].(map[string]any); bk["record_id"] != "book:li-Alice-3" || bk["up_next"] != true || bk["finished_on"] != nil {
		t.Fatalf("book %#v", bk)
	}

	// every field the spec reads is one the app lists
	var doc struct {
		Meta struct {
			Fields map[string][]string `json:"fields"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(answer, &doc); err != nil {
		t.Fatal(err)
	}
	for kind, fields := range Specs["audiobooks"].Fields() {
		listed := map[string]bool{}
		for _, f := range doc.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("%s.%s is read but not listed by the app", kind, f)
			}
		}
	}
}
