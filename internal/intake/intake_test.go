package intake

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The real exports (from the apps' own demo data) go through the adapters:
// every cost / transaction is read, nothing forbidden crossed the link.
func TestContractGarage(t *testing.T) {
	raw := fixture(t, "garage-export.json.gz")
	insp := NewInspector()
	b, n, err := Garage{}.Read(strings.NewReader(string(raw)), 1<<30, insp)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(raw)) {
		t.Fatalf("read %d of %d bytes", n, len(raw))
	}
	var doc struct {
		Vehicles []struct {
			Records []struct {
				Cost int64 `json:"cost"`
			} `json:"records"`
			Fuel []struct {
				Cost int64 `json:"cost"`
			} `json:"fuel"`
		} `json:"vehicles"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, v := range doc.Vehicles {
		for _, r := range v.Records {
			if r.Cost != 0 {
				want++
			}
		}
		for _, r := range v.Fuel {
			if r.Cost != 0 {
				want++
			}
		}
	}
	if want == 0 || b.Records != want {
		t.Fatalf("kept %d costs, the export has %d", b.Records, want)
	}
	for _, c := range b.Costs {
		if c.Date == "" || c.Currency == "" || c.Vehicle == "" || !strings.HasPrefix(c.Path, "/vehicles/") {
			t.Fatalf("incomplete row %+v", c)
		}
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(n, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("Garage's export carries forbidden content: %v", rep.Flags)
	}
}

func TestContractMoney(t *testing.T) {
	raw := fixture(t, "money-export.json.gz")
	insp := NewInspector()
	b, n, err := Money{}.Read(strings.NewReader(string(raw)), 1<<30, insp)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Home string            `json:"home_currency"`
		Txs  []json.RawMessage `json:"transactions"`
		Cats []json.RawMessage `json:"categories"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Txs) == 0 || b.Records != len(doc.Txs) || len(b.Categories) != len(doc.Cats) || b.HomeCurrency != strings.ToUpper(doc.Home) {
		t.Fatalf("kept %d tx / %d categories / %q, the export has %d / %d / %q", b.Records, len(b.Categories), b.HomeCurrency, len(doc.Txs), len(doc.Cats), doc.Home)
	}
	if rep := insp.Report(n, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("Money's export carries forbidden content: %v", rep.Flags)
	}
}

func TestSizeCap(t *testing.T) {
	raw := fixture(t, "money-export.json.gz")
	_, _, err := Money{}.Read(strings.NewReader(string(raw)), int64(len(raw)/3), NewInspector())
	if !errors.Is(err, ErrTooBig) {
		t.Fatalf("err %v, want ErrTooBig", err)
	}
}

func TestIncompleteAndTrailing(t *testing.T) {
	raw := string(fixture(t, "garage-export.json.gz"))
	if _, _, err := (Garage{}).Read(strings.NewReader(raw[:len(raw)-40]), 1<<30, nil); err == nil || !strings.Contains(err.Error(), "ended early") {
		t.Fatalf("cut export: %v", err)
	}
	if _, _, err := (Garage{}).Read(strings.NewReader(raw+`{"more":1}`), 1<<30, nil); err == nil {
		t.Fatal("data after the end was accepted")
	}
	if _, _, err := (Garage{}).Read(strings.NewReader(`{"format":"pocket-garage/vehicles","schema_version":7,"vehicles":[]}`), 1<<30, nil); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("unknown contract: %v", err)
	}
	if _, _, err := (Money{}).Read(strings.NewReader(`{"format":"pocket-garage/vehicles"}`), 1<<30, nil); err == nil {
		t.Fatal("a Garage export was read as Money")
	}
}

func TestInspectorFlags(t *testing.T) {
	cases := map[string]string{
		"data URI":   `{"x":{"photo":"data:image/png;base64,iVBORw0KGgo="}}`,
		"base64":     `{"x":{"thing":"` + strings.Repeat("QUJDRA", 500) + `"}}`,
		"huge":       `{"x":{"text":"` + strings.Repeat("a ", 40000) + `"}}`,
		"mail body":  `{"messages":[{"subject":"hi","body_html":"` + strings.Repeat("<p>hello</p>", 60) + `"}]}`,
		"blob field": `{"files":[{"name":"a.pdf","blob":"` + strings.Repeat("x", 600) + `"}]}`,
	}
	for name, doc := range cases {
		in := NewInspector()
		w := &Walker{Inspect: in}
		if err := w.Walk(strings.NewReader(doc), 1<<20); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if rep := in.Report(int64(len(doc)), nil); rep.Verdict != "forbidden" {
			t.Fatalf("%s: verdict %s", name, rep.Verdict)
		}
	}
	// ordinary text is fine
	in := NewInspector()
	doc := `{"notes":[{"body":"Changed the oil, all good."}],"description":"` + strings.Repeat("word ", 50) + `"}`
	if err := (&Walker{Inspect: in}).Walk(strings.NewReader(doc), 1<<20); err != nil {
		t.Fatal(err)
	}
	if rep := in.Report(0, nil); rep.Verdict != "clean" {
		t.Fatalf("ordinary text flagged: %v", rep.Flags)
	}
}

func TestDuplicateIDsFailCheck(t *testing.T) {
	b := &Batch{Txs: []Tx{{RecordID: "tx:1"}, {RecordID: "tx:1"}}}
	if err := b.Check(); err == nil {
		t.Fatal("duplicate ids passed the check")
	}
}

// Pocket Time's real export (its own demo data): every entry it keeps is
// read (collected mirrors are not in the export), nothing forbidden crossed.
func TestContractTime(t *testing.T) {
	raw := fixture(t, "time-export.json.gz")
	insp := NewInspector()
	b, n, err := Time{}.Read(strings.NewReader(string(raw)), 1<<30, insp)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		App      string `json:"app"`
		Projects []json.RawMessage
		Entries  []struct {
			Collected bool `json:"collected"`
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, e := range doc.Entries {
		if !e.Collected {
			want++
		}
	}
	if want == 0 || b.Records != want || len(b.Extra) != 2 || len(b.Extra[1].Rows) != len(doc.Projects) {
		t.Fatalf("kept %d entries / %d tables, the export has %d", b.Records, len(b.Extra), want)
	}
	for _, r := range b.Extra[0].Rows {
		e := r.(TimeEntry)
		if e.Date == "" || !strings.HasPrefix(e.RecordID, "entry:") || !strings.HasPrefix(e.Path, "/entries") {
			t.Fatalf("incomplete row %+v", e)
		}
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(n, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("Time's export carries forbidden content: %v", rep.Flags)
	}
}

// Pocket Invoicing's real export (its own demo data): invoices, lines,
// payments and time entries read in minor units; addresses, e-mails,
// templates and attachments walked past; nothing forbidden crossed.
func TestContractInvoicing(t *testing.T) {
	raw := fixture(t, "invoicing-export.json.gz")
	insp := NewInspector()
	b, n, err := Invoicing{}.Read(strings.NewReader(string(raw)), 1<<30, insp)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Settings struct {
			Base string `json:"base_currency"`
		} `json:"settings"`
		Clients  []json.RawMessage `json:"clients"`
		Invoices []struct {
			Items []json.RawMessage `json:"items"`
			Total float64           `json:"total"`
		} `json:"invoices"`
		Payments []json.RawMessage `json:"payments"`
		Time     []json.RawMessage `json:"time_entries"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	lines := 0
	var total int64
	for _, v := range doc.Invoices {
		lines += len(v.Items)
		m, _ := Minor(v.Total)
		total += m
	}
	got := map[string]int{}
	var gotTotal int64
	for _, tb := range b.Extra {
		got[tb.Schema.Name] = len(tb.Rows)
		if tb.Schema.Name == "invoices" {
			for _, r := range tb.Rows {
				gotTotal += r.(Invoice).Total
			}
		}
	}
	if got["clients"] != len(doc.Clients) || got["invoices"] != len(doc.Invoices) || got["lines"] != lines || got["payments"] != len(doc.Payments) || got["time"] != len(doc.Time) {
		t.Fatalf("kept %v, the export has %d clients, %d invoices, %d lines, %d payments, %d time entries", got, len(doc.Clients), len(doc.Invoices), lines, len(doc.Payments), len(doc.Time))
	}
	if gotTotal != total || b.HomeCurrency != strings.ToUpper(doc.Settings.Base) {
		t.Fatalf("totals %d vs %d, base %q", gotTotal, total, b.HomeCurrency)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	rep := insp.Report(n, b.Kept)
	if rep.Verdict != "clean" {
		t.Fatalf("Invoicing's export carries forbidden content: %v", rep.Flags)
	}
	for _, p := range rep.Paths {
		if p.Kept && (strings.Contains(p.Path, "email") || strings.Contains(p.Path, "address") || strings.Contains(p.Path, "notes") || strings.Contains(p.Path, "attachments")) {
			t.Fatalf("%s is kept", p.Path)
		}
	}
}

// Invoicing money with more than two decimals is refused, not rounded away.
func TestInvoicingInexactMoney(t *testing.T) {
	doc := `{"exported_at":"x","settings":{"base_currency":"EUR"},"clients":[],"invoices":[{"id":1,"issue_date":"2026-11-01","currency":"EUR","subtotal":10.005,"total":10.005,"items":[]}],"payments":[],"time_entries":[]}`
	b, _, err := Invoicing{}.Read(strings.NewReader(doc), 1<<20, NewInspector())
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Check(); err == nil || !strings.Contains(err.Error(), "minor units") {
		t.Fatalf("check: %v", err)
	}
}
