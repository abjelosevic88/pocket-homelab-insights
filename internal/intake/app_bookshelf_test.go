package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

// readFixtureBookshelf reads testdata/records/bookshelf.json (the app's
// pocket:records answer over its test data) the way Insights reads the route.
func readFixtureBookshelf(t *testing.T) (*Batch, *Inspector, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/bookshelf.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["bookshelf"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "bookshelf"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["bookshelf"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, raw
}

func TestBookshelfSpec(t *testing.T) {
	b, insp, raw := readFixtureBookshelf(t)
	if b.Schema != "bookshelf/1" || b.Records != 6 || len(b.Extra) != 2 {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	books, reads := b.Extra[0].Rows, b.Extra[1].Rows
	if len(books) != 3 || len(reads) != 3 {
		t.Fatalf("%d books, %d reads", len(books), len(reads))
	}
	dune := books[0].(map[string]any)
	if dune["record_id"] != "book:1" || dune["date"] != "2026-11-20" || dune["path"] != "/books/1" || dune["title"] != "Dune" ||
		dune["authors"] != "Frank Herbert" || dune["pages"] != int64(612) || dune["rating"] != 4.5 || dune["status"] != "read" ||
		dune["tags"] != "sci-fi, classics" || dune["started_on"] != "2026-10-02" || dune["library_book_id"] != int64(42) ||
		dune["isbn13"] != "9780441172719" || dune["favorite"] != true {
		t.Fatalf("dune %#v", dune)
	}
	if hobbit := books[1].(map[string]any); hobbit["record_id"] != "book:2" || hobbit["date"] != "" || hobbit["status"] != "reading" || hobbit["current_page"] != int64(120) {
		t.Fatalf("hobbit %#v", hobbit)
	}
	if r := reads[2].(map[string]any); r["record_id"] != "read:3" || r["date"] != "2026-09-01" || r["path"] != "/books/3" ||
		r["finished_on"] != "2026-09-15" || r["abandoned"] != true || r["book_id"] != int64(3) {
		t.Fatalf("read %#v", r)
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
	for kind, fields := range Specs["bookshelf"].Fields() {
		listed := map[string]bool{}
		for _, f := range ans.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("the spec reads %s.%s, which Bookshelf does not list", kind, f)
			}
		}
	}
	if strings.Contains(string(raw), "review") {
		t.Error("the fixture carries a review")
	}
}
