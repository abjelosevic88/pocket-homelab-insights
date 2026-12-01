package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureDocuments reads testdata/records/documents.json (Pocket
// Documents' route over its demo data) the way Insights reads the route.
func readFixtureDocuments(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/documents.json")
	if err != nil {
		t.Fatal(err)
	}
	var head struct {
		Meta struct {
			Fields map[string][]string `json:"fields"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		t.Fatal(err)
	}
	spec := Feeds["documents"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "documents"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["documents"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, head.Meta.Fields
}

func TestDocumentsSpec(t *testing.T) {
	b, insp, listed := readFixtureDocuments(t)
	if b.Schema != "documents/1" || b.Records != 6 || b.DateMin != "2025-09-01" || b.DateMax != "2026-04-15" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	rows := b.Extra[0].Rows
	first := rows[0].(map[string]any)
	if first["record_id"] != "document:1" || first["date"] != "2026-03-14" || first["path"] != "/documents/1" || first["title"] != "Electricity invoice March 2026" ||
		first["document_type"] != "Invoice" || first["correspondent"] != "Elektroprivreda" || first["tags"] != "Home" || first["amount"] != int64(5840) ||
		first["currency"] != "EUR" || first["page_count"] != int64(1) || first["mime"] != "text/plain" || first["size_bytes"] != int64(190) {
		t.Fatalf("row %#v", first)
	}
	if r := rows[3].(map[string]any); r["record_id"] != "document:4" || r["amount"] != int64(31200) || r["tags"] != "Car" {
		t.Fatalf("row %#v", r)
	}
	// the tax statement has no type, correspondent or amount
	if r := rows[4].(map[string]any); r["record_id"] != "document:5" || r["amount"] != nil || r["correspondent"] != "" {
		t.Fatalf("row %#v", r)
	}
	// every field the spec reads is one the app lists
	for kind, fields := range Specs["documents"].Fields() {
		have := map[string]bool{}
		for _, f := range listed[kind] {
			have[f] = true
		}
		for _, f := range fields {
			if !have[f] {
				t.Errorf("the spec reads %s.%s, which Pocket Documents does not list", kind, f)
			}
		}
	}
}
