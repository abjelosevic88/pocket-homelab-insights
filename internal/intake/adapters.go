package intake

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Every clean row keeps the four fields that make a number traceable:
// App (which app), RecordID (its id there), Date (when it happened) and
// Path (the page in that app that opens it; made absolute when shown).

// Cost is one Garage service record, repair, upgrade, expense or fill-up.
type Cost struct {
	App       string `json:"app"`
	RecordID  string `json:"record_id"` // "record:12" | "fuel:7"
	Date      string `json:"date"`
	Path      string `json:"path"`
	Kind      string `json:"kind"` // service | repair | upgrade | expense | fuel
	VehicleID int64  `json:"vehicle_id"`
	Vehicle   string `json:"vehicle"`
	Title     string `json:"title"`
	Amount    int64  `json:"amount"` // minor units
	Currency  string `json:"currency"`
	MoneyTxID int64  `json:"money_tx_id"` // the Money transaction it was booked as (0 = none)
	UpdatedAt string `json:"updated_at"`
}

// Tx is one Money transaction.
type Tx struct {
	App          string `json:"app"`
	RecordID     string `json:"record_id"` // "tx:345"
	Date         string `json:"date"`
	Path         string `json:"path"`
	Kind         string `json:"kind"` // expense | income | transfer
	Amount       int64  `json:"amount"`
	Currency     string `json:"currency"`
	AmountHome   int64  `json:"amount_home"`
	CategoryID   int64  `json:"category_id"`
	Category     string `json:"category"`
	Payee        string `json:"payee"`
	Description  string `json:"description"`
	Source       string `json:"source"`      // "garage" when Garage booked it
	ExternalID   string `json:"external_id"` // "record:12" | "fuel:7" when Garage booked it
	UpdatedAt    string `json:"updated_at"`
	HomeCurrency string `json:"-"`
}

// Category is one Money category (for picking car categories).
type Category struct {
	ID       int64  `json:"id"`
	ParentID int64  `json:"parent_id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

// Batch is what one pull of one app yields after intake.
type Batch struct {
	App          string
	Schema       string // "garage/1", "money/1"
	AppVersion   string
	ExportedAt   string
	HomeCurrency string
	Costs        []Cost
	Txs          []Tx
	Categories   []Category
	// Extra are the clean tables of the apps added after the first proof
	// (Time, Invoicing): one generic shape, declared in Schemas.
	Extra []Table
	// Inexact lists amounts that had more than two decimals (they cannot be
	// kept in minor units); a check refuses the batch.
	Inexact []string
	Records int // rows kept
	Dropped int // elements read and skipped (not a cost / not a transaction)
	DateMin string
	DateMax string
	Kept    []string // field paths the adapter keeps (for the report)
}

// IDs are the record ids of the batch.
func (b *Batch) IDs() []string {
	out := make([]string, 0, len(b.Costs)+len(b.Txs))
	for _, c := range b.Costs {
		out = append(out, c.RecordID)
	}
	for _, t := range b.Txs {
		out = append(out, t.RecordID)
	}
	for _, t := range b.Extra {
		if t.Schema.Records {
			out = append(out, t.IDs...)
		}
	}
	return out
}

// RecordTables names the batch's tables that hold records (for the
// snapshot's meta: inventory, compaction, coverage).
func (b *Batch) RecordTables() (records, dated []string) {
	switch b.App {
	case "garage":
		return []string{"costs"}, []string{"costs"}
	case "money":
		return []string{"transactions"}, []string{"transactions"}
	}
	for _, t := range b.Extra {
		if t.Schema.Records {
			records = append(records, t.Schema.Name)
		}
		if t.Schema.Dated {
			dated = append(dated, t.Schema.Name)
		}
	}
	return records, dated
}

// Adapter turns one app's export into clean rows.
type Adapter interface {
	App() string
	Name() string
	Read(r io.Reader, max int64, insp *Inspector) (*Batch, int64, error)
}

// Adapters are the apps Insights can read (adapters follow analyses: the
// car-cost view needs Garage and Money, nothing else yet).
// Project economics brings Time and Invoicing; the cash-flow forecast and
// unusual spending bring Calendar, Places and Weather as context.
var Adapters = map[string]Adapter{"garage": Garage{}, "money": Money{}, "time": Time{}, "invoicing": Invoicing{},
	"calendar": Calendar{}, "places": Places{}, "weather": Weather{}}

// NeverPulled are apps Insights never asks for and has no adapter for.
var NeverPulled = []string{"vault", "wallet"}

// SchemaError means the export's format is one Insights does not know.
type SchemaError struct{ Msg string }

func (e *SchemaError) Error() string { return e.Msg }

// ---- Garage ----

// Garage reads GET /api/v1/export.json of Pocket Garage
// ({"format":"pocket-garage/vehicles","vehicles":[{vehicle,records,fuel,…}]}).
type Garage struct{}

func (Garage) App() string  { return "garage" }
func (Garage) Name() string { return "Pocket Garage" }

// GarageSchemas are the export contract versions this adapter reads. An
// export without schema_version is contract 1 (Garage ≤ the current release);
// any other number is refused rather than misread.
var GarageSchemas = map[string]bool{"1": true}

func (Garage) Read(r io.Reader, max int64, insp *Inspector) (*Batch, int64, error) {
	b := &Batch{App: "garage", Schema: "garage/1"}
	var format, schema string
	type vehicle struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Year     int    `json:"year"`
		Make     string `json:"make"`
		Model    string `json:"model"`
		Currency string `json:"currency"`
	}
	vehicles := map[int64]vehicle{}
	type record struct {
		ID          int64  `json:"id"`
		VehicleID   int64  `json:"vehicle_id"`
		Kind        string `json:"kind"`
		Date        string `json:"date"`
		Description string `json:"description"`
		Cost        int64  `json:"cost"`
		Currency    string `json:"currency"`
		MoneyTxID   *int64 `json:"money_tx_id"`
		UpdatedAt   string `json:"updated_at"`
	}
	var recs, fuels []record
	str := func(dst *string) Handler {
		return func(raw json.RawMessage) error { _ = json.Unmarshal(raw, dst); return nil }
	}
	w := &Walker{Inspect: insp, Handlers: map[string]Handler{
		"format":         str(&format),
		"version":        str(&b.AppVersion),
		"exported_at":    str(&b.ExportedAt),
		"schema_version": func(raw json.RawMessage) error { schema = strings.Trim(string(raw), `"`); return nil },
		"vehicles[].vehicle": func(raw json.RawMessage) error {
			var v vehicle
			if err := json.Unmarshal(raw, &v); err != nil {
				return fmt.Errorf("a vehicle: %w", err)
			}
			vehicles[v.ID] = v
			return nil
		},
		"vehicles[].records[]": func(raw json.RawMessage) error {
			var x record
			if err := json.Unmarshal(raw, &x); err != nil {
				return fmt.Errorf("a service record: %w", err)
			}
			recs = append(recs, x)
			return nil
		},
		"vehicles[].fuel[]": func(raw json.RawMessage) error {
			var x record
			if err := json.Unmarshal(raw, &x); err != nil {
				return fmt.Errorf("a fill-up: %w", err)
			}
			x.Kind = "fuel"
			fuels = append(fuels, x)
			return nil
		},
	}}
	b.Kept = []string{"format", "version", "exported_at", "schema_version",
		"vehicles[].vehicle", "vehicles[].vehicle.id", "vehicles[].vehicle.name", "vehicles[].vehicle.year", "vehicles[].vehicle.make", "vehicles[].vehicle.model", "vehicles[].vehicle.currency"}
	for _, p := range []string{"vehicles[].records[]", "vehicles[].fuel[]"} {
		b.Kept = append(b.Kept, p)
		for _, f := range []string{"id", "vehicle_id", "kind", "date", "description", "cost", "currency", "money_tx_id", "updated_at"} {
			if p == "vehicles[].fuel[]" && (f == "kind" || f == "description") {
				continue
			}
			b.Kept = append(b.Kept, p+"."+f)
		}
	}
	if err := w.Walk(r, max); err != nil {
		return nil, w.Bytes, err
	}
	if format != "pocket-garage/vehicles" {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("not a Pocket Garage export (format %q)", format)}
	}
	if schema == "" {
		schema = "1"
	}
	if !GarageSchemas[schema] {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("Pocket Garage export contract %s is newer than this Insights knows (it reads %s); update Insights", schema, keys(GarageSchemas))}
	}
	b.Schema = "garage/" + schema
	title := func(v vehicle) string {
		if v.Name != "" {
			return v.Name
		}
		s := strings.TrimSpace(v.Make + " " + v.Model)
		if v.Year > 0 {
			s = strconv.Itoa(v.Year) + " " + s
		}
		return strings.TrimSpace(s)
	}
	add := func(x record, prefix, tab string) {
		v := vehicles[x.VehicleID]
		cur := x.Currency
		if cur == "" {
			cur = v.Currency
		}
		c := Cost{App: "garage", RecordID: fmt.Sprintf("%s:%d", prefix, x.ID), Date: normDate(x.Date),
			Path: fmt.Sprintf("/vehicles/%d/%s", x.VehicleID, tab), Kind: x.Kind, VehicleID: x.VehicleID, Vehicle: title(v),
			Title: strings.TrimSpace(x.Description), Amount: x.Cost, Currency: strings.ToUpper(cur), UpdatedAt: x.UpdatedAt}
		if c.Title == "" {
			if x.Kind == "fuel" {
				c.Title = "Fill-up"
			} else {
				c.Title = strings.ToUpper(x.Kind[:min(1, len(x.Kind))]) + x.Kind[min(1, len(x.Kind)):]
			}
		}
		if x.MoneyTxID != nil {
			c.MoneyTxID = *x.MoneyTxID
		}
		if x.Cost == 0 {
			b.Dropped++ // nothing spent: not a cost
			return
		}
		b.Costs = append(b.Costs, c)
	}
	for _, x := range recs {
		add(x, "record", "service")
	}
	for _, x := range fuels {
		add(x, "fuel", "fuel")
	}
	sort.Slice(b.Costs, func(i, j int) bool { return b.Costs[i].RecordID < b.Costs[j].RecordID })
	for _, c := range b.Costs {
		b.span(c.Date)
	}
	b.Records = len(b.Costs)
	return b, w.Bytes, nil
}

// ---- Money ----

// Money reads GET /api/v1/export/money.json of Pocket Money
// ({"app":"pocket-money","home_currency":…,"categories":[…],"transactions":[…],…}).
// Receipts, rules, templates, goals and the rest are walked past unread.
type Money struct{}

func (Money) App() string  { return "money" }
func (Money) Name() string { return "Pocket Money" }

// MoneySchemas are the export contract versions this adapter reads.
var MoneySchemas = map[string]bool{"1": true}

func (Money) Read(r io.Reader, max int64, insp *Inspector) (*Batch, int64, error) {
	b := &Batch{App: "money", Schema: "money/1"}
	var app, schema string
	type tx struct {
		ID          int64  `json:"id"`
		Kind        string `json:"kind"`
		Date        string `json:"date"`
		Amount      int64  `json:"amount"`
		Currency    string `json:"currency"`
		AmountHome  int64  `json:"amount_home"`
		CategoryID  *int64 `json:"category_id"`
		Payee       string `json:"payee"`
		Description string `json:"description"`
		Source      string `json:"source"`
		ExternalID  string `json:"external_id"`
		UpdatedAt   string `json:"updated_at"`
	}
	var txs []tx
	str := func(dst *string) Handler {
		return func(raw json.RawMessage) error { _ = json.Unmarshal(raw, dst); return nil }
	}
	w := &Walker{Inspect: insp, Handlers: map[string]Handler{
		"app":            str(&app),
		"version":        str(&b.AppVersion),
		"exported_at":    str(&b.ExportedAt),
		"home_currency":  str(&b.HomeCurrency),
		"schema_version": func(raw json.RawMessage) error { schema = strings.Trim(string(raw), `"`); return nil },
		"categories[]": func(raw json.RawMessage) error {
			var c struct {
				ID       int64  `json:"id"`
				ParentID *int64 `json:"parent_id"`
				Name     string `json:"name"`
				Kind     string `json:"kind"`
			}
			if err := json.Unmarshal(raw, &c); err != nil {
				return fmt.Errorf("a category: %w", err)
			}
			cat := Category{ID: c.ID, Name: c.Name, Kind: c.Kind}
			if c.ParentID != nil {
				cat.ParentID = *c.ParentID
			}
			b.Categories = append(b.Categories, cat)
			return nil
		},
		"transactions[]": func(raw json.RawMessage) error {
			var x tx
			if err := json.Unmarshal(raw, &x); err != nil {
				return fmt.Errorf("a transaction: %w", err)
			}
			txs = append(txs, x)
			return nil
		},
	}}
	b.Kept = []string{"app", "version", "exported_at", "home_currency", "schema_version", "categories[]", "categories[].id", "categories[].parent_id", "categories[].name", "categories[].kind", "transactions[]"}
	for _, f := range []string{"id", "kind", "date", "amount", "currency", "amount_home", "category_id", "payee", "description", "source", "external_id", "updated_at"} {
		b.Kept = append(b.Kept, "transactions[]."+f)
	}
	if err := w.Walk(r, max); err != nil {
		return nil, w.Bytes, err
	}
	if app != "pocket-money" {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("not a Pocket Money export (app %q)", app)}
	}
	if schema == "" {
		schema = "1"
	}
	if !MoneySchemas[schema] {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("Pocket Money export contract %s is newer than this Insights knows (it reads %s); update Insights", schema, keys(MoneySchemas))}
	}
	b.Schema = "money/" + schema
	b.HomeCurrency = strings.ToUpper(b.HomeCurrency)
	sort.Slice(b.Categories, func(i, j int) bool { return b.Categories[i].ID < b.Categories[j].ID })
	names := map[int64]Category{}
	for _, c := range b.Categories {
		names[c.ID] = c
	}
	for _, x := range txs {
		t := Tx{App: "money", RecordID: fmt.Sprintf("tx:%d", x.ID), Date: normDate(x.Date), Path: fmt.Sprintf("/transactions/%d", x.ID),
			Kind: x.Kind, Amount: x.Amount, Currency: strings.ToUpper(x.Currency), AmountHome: x.AmountHome,
			Payee: x.Payee, Description: x.Description, Source: x.Source, ExternalID: x.ExternalID, UpdatedAt: x.UpdatedAt, HomeCurrency: b.HomeCurrency}
		if x.CategoryID != nil {
			t.CategoryID = *x.CategoryID
			c := names[t.CategoryID]
			t.Category = c.Name
			if p, ok := names[c.ParentID]; ok && c.ParentID != 0 {
				t.Category = p.Name + " › " + c.Name
			}
		}
		b.Txs = append(b.Txs, t)
	}
	sort.Slice(b.Txs, func(i, j int) bool { return b.Txs[i].RecordID < b.Txs[j].RecordID })
	for _, t := range b.Txs {
		b.span(t.Date)
	}
	b.Records = len(b.Txs)
	return b, w.Bytes, nil
}

// ---- checks (run before anything is published) ----

// Check runs the after-intake checks: no duplicate ids; money is in whole
// minor units (the JSON decode already refuses fractions). A record without a
// readable date is kept but has Date "" and is left out of totals, listed.
// A failed check stops the publish with a notice.
func (b *Batch) Check() error {
	if len(b.Inexact) > 0 {
		more := ""
		if len(b.Inexact) > 3 {
			more = fmt.Sprintf(" and %d more", len(b.Inexact)-3)
		}
		return fmt.Errorf("money must be in whole minor units (cents); %s%s %s more than two decimals", strings.Join(b.Inexact[:min(3, len(b.Inexact))], ", "), more, plural(len(b.Inexact), "has", "have"))
	}
	seen := map[string]bool{}
	for _, id := range b.IDs() {
		if seen[id] {
			return fmt.Errorf("record %s appears twice in the export", id)
		}
		seen[id] = true
	}
	return nil
}

func (b *Batch) span(d string) {
	if d == "" {
		return
	}
	if b.DateMin == "" || d < b.DateMin {
		b.DateMin = d
	}
	if d > b.DateMax {
		b.DateMax = d
	}
}

// normDate keeps YYYY-MM-DD from a date or timestamp ("" when absent or
// unreadable).
func normDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		s = s[:10]
	}
	if !validDate(s) {
		return ""
	}
	return s
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func keys(m map[string]bool) string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
