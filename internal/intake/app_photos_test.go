package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

// readFixturePhotos reads testdata/records/photos.json (the answer of Pocket
// Photos' records route over its test library) the way a pull does: the
// feed, the mirror, the document and the adapter.
func readFixturePhotos(t *testing.T) (*Batch, *Inspector, map[string]any) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/photos.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["photos"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "photos"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["photos"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	var ans map[string]any
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	return b, insp, ans
}

func TestPhotosSpec(t *testing.T) {
	b, insp, ans := readFixturePhotos(t)
	if b.Schema != "photos/1" || b.Records != 3 || b.Dropped != 0 || b.DateMin != "2026-11-21" || b.DateMax != "2026-11-28" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	rows := map[string]map[string]any{}
	for _, r := range b.Extra[0].Rows {
		m := r.(map[string]any)
		rows[m["record_id"].(string)] = m
	}
	one := rows["photo:aaaaaaaa-0000-4000-8000-000000000001"]
	if one == nil || one["date"] != "2026-11-21" || one["path"] != "/?photo=aaaaaaaa-0000-4000-8000-000000000001" || one["media_type"] != "photo" ||
		one["mime"] != "image/jpeg" || one["size_bytes"] != int64(3145728) || one["width"] != int64(4032) || one["camera_make"] != "Apple" ||
		one["camera_model"] != "iPhone 17 Pro" || one["albums"] != "Herzegovina trip" || one["album_count"] != int64(1) || one["favorite"] != false ||
		one["lat"] != 43.337 || one["lng"] != 17.815 || one["taken_at"] != "2026-11-21T22:56:15" {
		t.Fatalf("photo 1 %#v", one)
	}
	two := rows["photo:aaaaaaaa-0000-4000-8000-000000000002"]
	if two == nil || two["date"] != "2026-11-26" || two["media_type"] != "video" || two["favorite"] != true || two["albums"] != "Herzegovina trip, Favourites 2026" ||
		two["album_count"] != int64(2) || two["lat"] != nil || two["camera_make"] != "" {
		t.Fatalf("video %#v", two)
	}
	three := rows["photo:aaaaaaaa-0000-4000-8000-000000000003"]
	if three == nil || three["albums"] != "" || three["album_count"] != int64(0) || three["mime"] != "image/heic" {
		t.Fatalf("photo 3 %#v", three)
	}
	// every field the spec reads is one the app lists
	listed := map[string]bool{}
	fields := ans["meta"].(map[string]any)["fields"].(map[string]any)["photo"].([]any)
	for _, f := range fields {
		listed[f.(string)] = true
	}
	for _, f := range Specs["photos"].Fields()["photo"] {
		if !listed[f] {
			t.Errorf("the spec reads %q, which Pocket Photos does not list", f)
		}
	}
	// metadata only crossed the link
	for _, f := range fields {
		if s := f.(string); strings.Contains(s, "description") || strings.Contains(s, "people") || strings.Contains(s, "file") || strings.Contains(s, "thumb") {
			t.Errorf("listed field %q", s)
		}
	}
	if Specs["photos"].Tier != "" || Specs["photos"].AppID != "pocket-photos" {
		t.Fatalf("spec %+v", Specs["photos"])
	}
}
