package intake

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"
)

// a spec registered only in this test: notes with a folder, tags and
// attachments (only their type and size are listed by the app)
var testSpec = &Spec{App: "zz_testnotes", Name: "Pocket Test Notes", AppID: "pocket-testnotes", Tier: "A",
	Tables: []TableSpec{{Kind: "note", Name: "notes", Path: "/notes/{id}", Date: "created_at", Skip: "trashed",
		Cols: []Field{{Col: "title", From: "title"}, {Col: "folder", From: "folder.name"}, {Col: "tags", From: "tags[]", Type: "LIST"},
			{Col: "words", From: "words", Type: "BIGINT"}, {Col: "attachments", From: "attachments[]", Type: "COUNT"},
			{Col: "attachment_types", From: "attachments[].mime", Type: "LIST"}, {Col: "price", From: "price", Type: "MINOR"}, {Col: "edited", From: "updated_at", Type: "DATE"}}}},
	View: ViewSpec{Table: "notes", Title: "title", Group: "folder"}}

func init() { Declare(testSpec) }

const recordsAnswer = `{"format":"pocket-records/1","full":true,"complete":true,"filtered":true,"cursor":"","reset":false,"more":false,
 "meta":{"app":"pocket-testnotes","version":"1.0","schema_version":"1","count":3,"cut":0,"fields":{"note":["id","title"]}},
 "changes":[
  {"kind":"note","id":"2","op":"upsert","record":{"id":2,"title":"Groceries","folder":{"name":"Home"},"tags":["a","b"],"words":12,"attachments":[{"mime":"image/png","size":10},{"mime":"application/pdf","size":3}],"price":12.5,"created_at":"2026-11-30T10:00:00Z","updated_at":"2026-12-01T08:00:00Z"}},
  {"kind":"note","id":"10","op":"upsert","record":{"id":10,"title":"Ideas","created_at":"2026-10-01","trashed":false}},
  {"kind":"note","id":"11","op":"upsert","record":{"id":11,"title":"Old","created_at":"2026-10-02","trashed":true}},
  {"kind":"other","id":"1","op":"upsert","record":{"id":1}}
 ]}`

func readRecords(t *testing.T, answer string) (*Batch, *Inspector, error) {
	t.Helper()
	spec := Feeds["zz_testnotes"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(strings.NewReader(answer), 1<<20, insp)
	if err != nil {
		return nil, insp, err
	}
	m := &Mirror{App: "zz_testnotes"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["zz_testnotes"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err == nil {
		if err := spec.Trim(m, b.Kept); err != nil {
			t.Fatal(err)
		}
	}
	return b, insp, err
}

func TestSpecAdapter(t *testing.T) {
	b, insp, err := readRecords(t, recordsAnswer)
	if err != nil {
		t.Fatal(err)
	}
	if b.Schema != "zz_testnotes/1" || b.Records != 2 || b.Dropped != 1 || b.DateMin != "2026-10-01" || b.DateMax != "2026-11-30" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	rows := b.Extra[0].Rows
	first := rows[0].(map[string]any)
	if first["record_id"] != "note:2" || first["path"] != "/notes/2" || first["date"] != "2026-11-30" || first["folder"] != "Home" ||
		first["tags"] != "a, b" || first["words"] != int64(12) || first["attachments"] != int64(2) || first["attachment_types"] != "image/png, application/pdf" ||
		first["price"] != int64(1250) || first["edited"] != "2026-12-01" {
		t.Fatalf("row %#v", first)
	}
	if second := rows[1].(map[string]any); second["record_id"] != "note:10" || second["tags"] != "" || second["attachments"] != int64(0) {
		t.Fatalf("row %#v", second)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	sc := Schemas["zz_testnotes_notes"]
	if !sc.Records || !sc.Dated || sc.Cols[2].Name != "date" || sc.Cols[3].Name != "path" {
		t.Fatalf("schema %+v", sc)
	}
	f := testSpec.Fields()["note"]
	if strings.Join(f, ",") != "id,created_at,trashed,title,folder.name,tags[],words,attachments[],attachments[].mime,price,updated_at" {
		t.Fatalf("fields %v", f)
	}
}

func TestSpecContract(t *testing.T) {
	for _, c := range []struct{ answer, want string }{
		{strings.Replace(recordsAnswer, `"schema_version":"1"`, `"schema_version":"2"`, 1), "contract 2 is one this Insights does not know"},
		{strings.Replace(recordsAnswer, `"schema_version":"1",`, ``, 1), "no contract version"},
		{strings.Replace(recordsAnswer, `"app":"pocket-testnotes"`, `"app":"pocket-other"`, 1), "not a Pocket Test Notes answer"},
	} {
		_, _, err := readRecords(t, c.answer)
		var se *SchemaError
		if !errors.As(err, &se) || !strings.Contains(se.Msg, c.want) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
	// a cut-off listing is refused
	if _, _, err := readRecords(t, strings.Replace(recordsAnswer, `"more":false`, `"more":true`, 1)); err == nil {
		t.Error("an incomplete listing was read")
	}
	// a body that slipped through is flagged
	_, insp, err := readRecords(t, strings.Replace(recordsAnswer, `"title":"Ideas"`, `"title":"Ideas","body":"`+strings.Repeat("x", 70<<10)+`"`, 1))
	if err != nil {
		t.Fatal(err)
	}
	if insp.Report(0, nil).Verdict != "forbidden" {
		t.Error("a body was not flagged")
	}
	// inexact money fails the checks
	b, _, err := readRecords(t, strings.Replace(recordsAnswer, `"price":12.5`, `"price":12.505`, 1))
	if err != nil {
		t.Fatal(err)
	}
	if b.Check() == nil {
		t.Error("inexact money passed")
	}
}
