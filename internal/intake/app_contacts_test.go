package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"slices"
	"testing"
)

// readFixtureContacts reads the records answer the way spec_test.go's
// readRecords does: through the feed, the mirror, the document and the
// adapter.
func readFixtureContacts(t *testing.T, answer []byte) (*Batch, *Inspector) {
	t.Helper()
	spec := Feeds["contacts"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(answer), 1<<22, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "contacts"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["contacts"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp
}

func TestContactsRecords(t *testing.T) {
	raw, err := os.ReadFile("testdata/records/contacts.json")
	if err != nil {
		t.Fatal(err)
	}
	b, insp := readFixtureContacts(t, raw)
	if b.Schema != "contacts/1" || b.Records != 4 || b.DateMin != "2026-12-01" || b.DateMax != "2026-12-01" {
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
	if len(tables["contacts"]) != 3 || len(tables["groups"]) != 1 {
		t.Fatalf("tables %d %d", len(tables["contacts"]), len(tables["groups"]))
	}
	ana := tables["contacts"][0].(map[string]any)
	if ana["record_id"] != "contact:1" || ana["date"] != "2026-12-01" || ana["path"] != "/contacts/1" || ana["name"] != "Ana Example" ||
		ana["kind"] != "individual" || ana["emails"] != "ana@example.com, ana.home@example.org" || ana["email_count"] != int64(2) ||
		ana["org"] != "Example Studio" || ana["labels"] != "Friends, Work" || ana["groups"] != "Book club" || ana["birthday"] != "04-12" ||
		ana["address_book"] != "Contacts" || ana["updated"] != "2026-12-01" {
		t.Fatalf("contact %#v", ana)
	}
	bakery := tables["contacts"][1].(map[string]any)
	if bakery["record_id"] != "contact:2" || bakery["kind"] != "org" || bakery["birthday"] != "06-30" || bakery["labels"] != "" || bakery["groups"] != "" {
		t.Fatalf("contact %#v", bakery)
	}
	if marko := tables["contacts"][2].(map[string]any); marko["birthday"] != "" || marko["org"] != "" || marko["emails"] != "marko@example.com" {
		t.Fatalf("contact %#v", marko)
	}
	g := tables["groups"][0].(map[string]any)
	if g["record_id"] != "group:4" || g["path"] != "/contacts/4" || g["name"] != "Book club" || g["members"] != int64(1) || g["created"] != "2026-12-01" {
		t.Fatalf("group %#v", g)
	}
	if _, dated := g["date"]; dated {
		t.Fatalf("groups are not dated: %#v", g)
	}
	// the app lists every field the spec reads
	var ans struct {
		Meta struct {
			Fields map[string][]string `json:"fields"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	for kind, fields := range Specs["contacts"].Fields() {
		for _, f := range fields {
			if !slices.Contains(ans.Meta.Fields[kind], f) {
				t.Errorf("%s.%s is read but not listed by Pocket Contacts", kind, f)
			}
		}
	}
	if sp := Specs["contacts"]; sp.Tier != "B" || sp.AppID != "pocket-contacts" {
		t.Fatalf("spec %+v", sp)
	}
}
