package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureRenewals reads Pocket Renewals' pocket:records answer over
// its demo data the way a pull does: feed → mirror → document → adapter.
func readFixtureRenewals(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/renewals.json")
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
	spec := Feeds["renewals"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 64<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "renewals"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["renewals"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, head.Meta.Fields
}

func TestRenewalsRecords(t *testing.T) {
	b, insp, listed := readFixtureRenewals(t)
	if b.Schema != "renewals/1" || b.Records != 67 || b.Dropped != 0 {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	tables := map[string]Table{}
	for _, tab := range b.Extra {
		tables[tab.Schema.Name] = tab
	}
	rs, hs := tables["renewals"].Rows, tables["history"].Rows
	if len(rs) != 30 || len(hs) != 37 {
		t.Fatalf("rows: %d renewals, %d history", len(rs), len(hs))
	}
	first := rs[0].(map[string]any)
	if first["record_id"] != "renewal:1" || first["date"] != "2027-04-20" || first["path"] != "/r/1" || first["title"] != "Passport" ||
		first["kind"] != "passport" || first["category"] != "identity" || first["holder"] != "Me" || first["started_on"] != "2017-04-20" ||
		first["renew_every"] != int64(10) || first["renew_unit"] != "year" || first["cost"] != int64(5500) || first["currency"] != "EUR" ||
		first["status"] != "soon" || first["times_renewed"] != int64(1) || first["archived"] != false {
		t.Fatalf("renewal %#v", first)
	}
	h := hs[0].(map[string]any)
	if h["record_id"] != "history:1" || h["date"] != "2017-04-15" || h["path"] != "/r/1" || h["renewal_id"] != int64(1) || h["title"] != "Passport" ||
		h["old_expires"] != "2017-04-20" || h["new_expires"] != "2027-04-20" || h["cost"] != int64(5390) || h["currency"] != "EUR" {
		t.Fatalf("history %#v", h)
	}
	// every field the spec reads is one the app lists
	for kind, fields := range Specs["renewals"].Fields() {
		have := map[string]bool{}
		for _, f := range listed[kind] {
			have[f] = true
		}
		for _, f := range fields {
			if !have[f] {
				t.Errorf("%s.%s is read but not listed by the app", kind, f)
			}
		}
	}
}
