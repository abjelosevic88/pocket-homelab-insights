package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
)

// readFixtureFiles reads testdata/records/files.json (the answer of Pocket
// Files' records route over its test data) the way a pull does: the feed,
// the mirror, the document and the adapter.
func readFixtureFiles(t *testing.T) (*Batch, *Inspector, map[string]any) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/files.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["files"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "files"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["files"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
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

func TestFilesSpec(t *testing.T) {
	b, insp, ans := readFixtureFiles(t)
	if b.Schema != "files/1" || b.Records != 6 || b.Dropped != 0 || b.DateMin != "2024-05-05" || b.DateMax != "2026-11-28" || b.AppVersion != "0.18.0" {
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
	tax := rows["file:4"]
	if tax == nil || tax["date"] != "2026-03-14" || tax["path"] != "/file/4" || tax["name"] != "Tax return 2025.pdf" || tax["mime"] != "application/pdf" ||
		tax["size_bytes"] != int64(14) || tax["folder"] != "/Documents/Taxes" || tax["shared"] != false || tax["modified_at"] != "2026-03-14T09:30:00Z" ||
		tax["created"] == nil {
		t.Fatalf("tax return %#v", tax)
	}
	if sun := rows["file:2"]; sun["folder"] != "/Photos/Holiday 2026" || sun["mime"] != "video/mp4" || sun["shared"] != true || sun["date"] != "2026-07-21" {
		t.Fatalf("sunset %#v", sun)
	}
	if top := rows["file:1"]; top["folder"] != "/" || top["date"] != "2026-11-28" || top["size_bytes"] != int64(4) {
		t.Fatalf("shopping list %#v", top)
	}
	// every field the spec reads is one the app lists
	listed := map[string]bool{}
	for _, f := range ans["meta"].(map[string]any)["fields"].(map[string]any)["file"].([]any) {
		listed[f.(string)] = true
	}
	var missing []string
	for _, f := range Specs["files"].Fields()["file"] {
		if !listed[f] {
			missing = append(missing, f)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("the spec reads fields Pocket Files does not list: %s", strings.Join(missing, ", "))
	}
	if Specs["files"].Tier != "" {
		t.Fatal("files keeps the default tier")
	}
}
