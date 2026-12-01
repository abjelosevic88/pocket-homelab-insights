package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureLibrary reads a records answer the way the pull does: the
// feed's mirror, its document, the adapter.
func readFixtureLibrary(t *testing.T, answer []byte) (*Batch, *Inspector) {
	t.Helper()
	spec := Feeds["library"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(answer), 1<<24, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "library"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["library"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp
}

func TestLibrarySpec(t *testing.T) {
	answer, err := os.ReadFile("testdata/records/library.json")
	if err != nil {
		t.Fatal(err)
	}
	b, insp := readFixtureLibrary(t, answer)
	if b.Schema != "library/1" || b.Records != 5 || b.DateMin != "2026-11-20" || b.DateMax != "2026-11-25" {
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
	books, reads, sessions := tables["books"], tables["reads"], tables["sessions"]
	if len(books) != 2 || len(reads) != 1 || len(sessions) != 2 {
		t.Fatalf("rows: %d books, %d reads, %d sessions", len(books), len(reads), len(sessions))
	}
	bk := books[1].(map[string]any)
	if bk["record_id"] != "book:2" || bk["path"] != "/book/2" || bk["title"] != "Derviš i smrt" || bk["authors"] != "Meša Selimović" ||
		bk["status"] != "reading" || bk["pages"] != int64(412) || bk["progress"] != 0.4 || bk["tags"] != "classics, novel" ||
		bk["started"] != "2026-11-21" || bk["minutes"] != int64(30) {
		t.Fatalf("book %#v", bk)
	}
	if first := books[0].(map[string]any); first["rating"] != int64(9) || first["finished"] != "2026-11-25" || first["highlights"] != int64(1) || first["favorite"] != true {
		t.Fatalf("book %#v", first)
	}
	rd := reads[0].(map[string]any)
	if rd["record_id"] != "read:1" || rd["date"] != "2026-11-25" || rd["path"] != "/book/1" || rd["status"] != "read" || rd["book_id"] != int64(1) {
		t.Fatalf("read %#v", rd)
	}
	ss := sessions[0].(map[string]any)
	if ss["record_id"] != "session:1" || ss["date"] != "2026-11-20" || ss["path"] != "/book/1" || ss["minutes"] != int64(30) ||
		ss["pages"] != int64(25) || ss["author"] != "Ivo Andrić" || ss["source"] != "koreader" {
		t.Fatalf("session %#v", ss)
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
	for kind, fields := range Specs["library"].Fields() {
		listed := map[string]bool{}
		for _, f := range doc.Meta.Fields[kind] {
			listed[f] = true
		}
		for _, f := range fields {
			if !listed[f] {
				t.Errorf("%s: the spec reads %s, which the app does not list", kind, f)
			}
		}
	}
}
