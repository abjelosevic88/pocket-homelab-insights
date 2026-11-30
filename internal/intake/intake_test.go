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
