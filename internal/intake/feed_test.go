package intake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// feedFromExport plays the app's side of the feed: every record of the
// export as one full listing, shaped as the SDK sends it (the app's Load
// returns the export's own elements, so this is the same data).
func feedFromExport(t *testing.T, app string, raw []byte) *FeedPage {
	t.Helper()
	spec := Feeds[app]
	pg := &FeedPage{Format: FeedFormat, Full: true, Cursor: "v1.test.1.1"}
	if app == "calendar" {
		pg.Meta = json.RawMessage(`{"prodid":"-//Pocket Homelab//Pocket Calendar//EN"}`)
		// one record per event row: its VEVENTs (master and overrides share the UID)
		byUID := map[string]string{}
		var order []string
		s := string(raw)
		for {
			i := strings.Index(s, "BEGIN:VEVENT")
			if i < 0 {
				break
			}
			j := strings.Index(s[i:], "END:VEVENT")
			ev := s[i : i+j+len("END:VEVENT")+2]
			s = s[i+j+len("END:VEVENT"):]
			uid := ""
			for _, l := range strings.Split(ev, "\n") {
				if strings.HasPrefix(l, "UID:") {
					uid = strings.TrimSpace(l[4:])
				}
			}
			if _, ok := byUID[uid]; !ok {
				order = append(order, uid)
			}
			byUID[uid] += ev
		}
		for i, uid := range order {
			rec, _ := json.Marshal(calRecord{ICS: byUID[uid]})
			pg.Changes = append(pg.Changes, FeedChange{Kind: "event", ID: fmt.Sprint(i + 1), Op: "upsert", Record: rec})
		}
		return pg
	}
	meta := map[string]json.RawMessage{}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	for k, v := range top {
		if len(v) > 0 && v[0] != '[' {
			meta[k] = v
		}
	}
	pg.Meta, _ = json.Marshal(meta)
	handlers := map[string]Handler{}
	for kind, path := range spec.Paths {
		handlers[path] = func(rec json.RawMessage) error {
			var ids struct {
				ID         json.Number `json:"id"`
				LocationID json.Number `json:"location_id"`
				Date       string      `json:"date"`
			}
			_ = json.Unmarshal(rec, &ids)
			id := ids.ID.String()
			if kind == "day" {
				id = ids.LocationID.String() + ":" + ids.Date
			}
			pg.Changes = append(pg.Changes, FeedChange{Kind: kind, ID: id, Op: "upsert", Record: append(json.RawMessage(nil), rec...)})
			return nil
		}
	}
	if err := (&Walker{Handlers: handlers}).Walk(bytes.NewReader(raw), 1<<30); err != nil {
		t.Fatal(err)
	}
	return pg
}

var fixtureOf = map[string]string{"garage": "garage-export.json.gz", "money": "money-export.json.gz", "time": "time-export.json.gz",
	"invoicing": "invoicing-export.json.gz", "places": "places-export.json.gz", "weather": "weather-export.json.gz", "calendar": "calendar-export.ics.gz"}

func sameBatch(t *testing.T, what string, a, b *Batch) {
	t.Helper()
	if a.Records == 0 {
		t.Fatalf("%s: the export has no records", what)
	}
	type view struct {
		Schema, AppVersion, ExportedAt, HomeCurrency, DateMin, DateMax string
		Records, Dropped                                               int
		Costs                                                          []Cost
		Txs                                                            []Tx
		Categories                                                     []Category
		Extra                                                          []Table
		Kept                                                           []string
	}
	va := view{a.Schema, a.AppVersion, a.ExportedAt, a.HomeCurrency, a.DateMin, a.DateMax, a.Records, a.Dropped, a.Costs, a.Txs, a.Categories, a.Extra, a.Kept}
	vb := view{b.Schema, b.AppVersion, b.ExportedAt, b.HomeCurrency, b.DateMin, b.DateMax, b.Records, b.Dropped, b.Costs, b.Txs, b.Categories, b.Extra, b.Kept}
	if !reflect.DeepEqual(va, vb) {
		ja, _ := json.Marshal(va)
		jb, _ := json.Marshal(vb)
		n := 0
		for n < len(ja) && n < len(jb) && ja[n] == jb[n] {
			n++
		}
		lo := max(0, n-200)
		t.Fatalf("%s: batches differ at byte %d:\nexport: …%s\nfeed:   …%s", what, n, ja[lo:min(len(ja), n+200)], jb[lo:min(len(jb), n+200)])
	}
}

// For every app: the export, and the same records through the feed (full
// listing → mirror → document → the same adapter), give the same batch;
// cut down to the kept fields, saved and loaded again, still the same; and
// the mirror on disk holds nothing the adapter does not keep.
func TestFeedMatchesExport(t *testing.T) {
	notKept := map[string][]string{
		"money":     {`"notes"`, `"lat"`, `"receipt_id"`, `"rules"`, `"budgets"`},
		"places":    {`"with_whom"`, `"phone"`, `"address"`, `"notes"`},
		"garage":    {`"notes"`, `"reminders"`, `"odometer"`},
		"invoicing": {`"email_body"`, `"templates"`, `"public_token"`, `"address1"`, `"company_name"`},
		"time":      {`"note"`, `"tags"`},
		"weather":   {`"pollen"`, `"note"`, `"warnings"`},
		"calendar":  {"VALARM", "DESCRIPTION", "X-WR-CALNAME:Alex"},
	}
	for app, file := range fixtureOf {
		t.Run(app, func(t *testing.T) {
			raw := fixture(t, file)
			ad := Adapters[app]
			want, _, err := ad.Read(bytes.NewReader(raw), 1<<30, NewInspector())
			if err != nil {
				t.Fatal(err)
			}
			spec := Feeds[app]
			pg := feedFromExport(t, app, raw)
			m := &Mirror{App: app}
			m.Apply(pg)
			doc, err := spec.Document(m)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := ad.Read(bytes.NewReader(doc), 1<<30, NewInspector())
			if err != nil {
				t.Fatalf("reading the built document: %v", err)
			}
			sameBatch(t, "full listing", want, got)

			if err := spec.Trim(m, got.Kept); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "mirror.json.gz")
			if err := SaveMirror(path, m); err != nil {
				t.Fatal(err)
			}
			m2 := LoadMirror(path)
			if m2 == nil || m2.Records() != m.Records() || m2.Cursor != "v1.test.1.1" {
				t.Fatal("the mirror did not load back")
			}
			doc2, err := spec.Document(m2)
			if err != nil {
				t.Fatal(err)
			}
			got2, _, err := ad.Read(bytes.NewReader(doc2), 1<<30, NewInspector())
			if err != nil {
				t.Fatalf("reading the trimmed document: %v", err)
			}
			sameBatch(t, "trimmed", want, got2)
			held, _ := json.Marshal(m2)
			for _, s := range notKept[app] {
				if bytes.Contains(held, []byte(s)) {
					t.Errorf("the mirror keeps %s, which the adapter does not read", s)
				}
			}
			if len(held) >= len(raw) {
				t.Errorf("the trimmed mirror (%d bytes) is not smaller than the export (%d)", len(held), len(raw))
			}
		})
	}
}

// Changes merge: an upsert replaces, a deletion removes, a full listing
// replaces everything; a failed pull's clone leaves the mirror alone.
func TestFeedChangesMerge(t *testing.T) {
	raw := fixture(t, "money-export.json.gz")
	spec := Feeds["money"]
	m := &Mirror{App: "money"}
	m.Apply(feedFromExport(t, "money", raw))
	before, _, _ := Money{}.Read(mustDoc(t, spec, m), 1<<30, nil)
	first, second := before.Txs[0], before.Txs[1]
	id1, id2 := strings.TrimPrefix(first.RecordID, "tx:"), strings.TrimPrefix(second.RecordID, "tx:")

	var rec map[string]any
	_ = json.Unmarshal(m.Units["transaction"][id2], &rec)
	rec["amount"] = 4242
	rec["payee"] = "Changed"
	changed, _ := json.Marshal(rec)
	c := m.Clone()
	c.Apply(&FeedPage{Cursor: "v1.test.2.2", Changes: []FeedChange{
		{Kind: "transaction", ID: id1, Op: "delete"},
		{Kind: "transaction", ID: id2, Op: "upsert", Record: changed},
		{Kind: "transaction", ID: "999999", Op: "delete"}, // never held: nothing happens
	}})
	after, _, err := Money{}.Read(mustDoc(t, spec, c), 1<<30, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after.Records != before.Records-1 || c.Cursor != "v1.test.2.2" {
		t.Fatalf("records %d → %d", before.Records, after.Records)
	}
	for _, x := range after.Txs {
		if x.RecordID == first.RecordID {
			t.Fatal("the deleted transaction is still there")
		}
		if x.RecordID == second.RecordID && (x.Amount != 4242 || x.Payee != "Changed") {
			t.Fatalf("the update did not land: %+v", x)
		}
	}
	if len(m.Units["transaction"]) != before.Records || m.Cursor != "v1.test.1.1" {
		t.Fatal("changing the clone changed the mirror")
	}
	// a full listing with one transaction: everything else is gone
	c.Apply(&FeedPage{Full: true, Cursor: "v1.test.3.3", Changes: []FeedChange{{Kind: "transaction", ID: id2, Op: "upsert", Record: changed}}})
	if c.Records() != 1 {
		t.Fatalf("full listing kept %d records", c.Records())
	}
}

// Garage: a vehicle that is gone takes its records with it, as in the export.
func TestFeedGarageVehicleGone(t *testing.T) {
	raw := fixture(t, "garage-export.json.gz")
	m := &Mirror{App: "garage"}
	m.Apply(feedFromExport(t, "garage", raw))
	all, _, _ := Garage{}.Read(mustDoc(t, Feeds["garage"], m), 1<<30, nil)
	var gone string
	for id := range m.Units["vehicle"] {
		gone = id
	}
	m.Apply(&FeedPage{Cursor: "x", Changes: []FeedChange{{Kind: "vehicle", ID: gone, Op: "delete"}}})
	left, _, err := Garage{}.Read(mustDoc(t, Feeds["garage"], m), 1<<30, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range left.Costs {
		if fmt.Sprint(c.VehicleID) == gone {
			t.Fatalf("a cost of the deleted vehicle is still there: %+v", c)
		}
	}
	if left.Records >= all.Records {
		t.Fatalf("records %d → %d", all.Records, left.Records)
	}
}

// The feed document as the SDK writes it is read as a stream, each record
// inspected under its export path; a body crossing the link is flagged.
func TestReadFeedInspects(t *testing.T) {
	doc := `{"format":"pocket-changes/1","since":"a","cursor":"b","reset":false,"full":false,"more":true,
	  "meta":{"app":"pocket-money","home_currency":"EUR"},
	  "changes":[{"kind":"transaction","id":"1","op":"upsert","record":{"id":1,"amount":100,"notes":"` + strings.Repeat("QUJD", 20000) + `"}},
	             {"kind":"transaction","id":"2","op":"delete"},
	             {"kind":"budget","id":"3","op":"upsert","record":{"id":3}}]}`
	insp := NewInspector()
	pg, n, err := Feeds["money"].ReadFeed(strings.NewReader(doc), 1<<30, insp)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(doc)) || !pg.More || pg.Cursor != "b" || len(pg.Changes) != 2 {
		t.Fatalf("page = %+v", pg)
	}
	rep := insp.Report(n, nil)
	if rep.Verdict == "clean" {
		t.Fatal("a huge base64 value crossed the link and the report is clean")
	}
	seen := map[string]bool{}
	for _, p := range rep.Paths {
		seen[p.Path] = true
	}
	if !seen["transactions[].notes"] || !seen["home_currency"] {
		t.Fatalf("paths = %v", rep.Paths)
	}
	// cut short
	if _, _, err := Feeds["money"].ReadFeed(strings.NewReader(doc[:len(doc)/2]), 1<<30, NewInspector()); err == nil {
		t.Fatal("a cut-off answer was read")
	}
	if _, _, err := Feeds["money"].ReadFeed(strings.NewReader(doc), 100, NewInspector()); err != ErrTooBig {
		t.Fatalf("the size cap: %v", err)
	}
	if _, _, err := Feeds["money"].ReadFeed(strings.NewReader(`{"format":"other","cursor":"x"}`), 1<<30, NewInspector()); err == nil {
		t.Fatal("another format was read")
	}
}

func mustDoc(t *testing.T, spec FeedSpec, m *Mirror) *bytes.Reader {
	t.Helper()
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(doc)
}
