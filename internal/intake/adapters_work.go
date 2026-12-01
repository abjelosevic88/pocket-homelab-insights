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

// Project economics (Time + Invoicing). Both apps keep work sessions; the
// ones Pocket Time wrote into Invoicing share an id with their Time entry
// (Time's remote_id, Invoicing's external_id "time:<entry id>"), and an
// Invoicing entry names the invoice it was billed on (invoice_id).

// ---- Time ----

// TimeEntry is one Pocket Time entry.
type TimeEntry struct {
	App         string `json:"app"`
	RecordID    string `json:"record_id"` // "entry:12"
	Date        string `json:"date"`
	Path        string `json:"path"`
	Title       string `json:"title"`
	ProjectID   int64  `json:"project_id"`
	Project     string `json:"project"`
	Client      string `json:"client"` // the Time project's client (a name, not an id)
	Billable    bool   `json:"billable"`
	StartedAt   string `json:"started_at"`
	EndedAt     string `json:"ended_at"`
	DurationS   int64  `json:"duration_s"`
	Running     bool   `json:"running"`
	SentTo      string `json:"sent_to"`  // the Pocket app this time was for ("invoicing")
	SentRef     string `json:"sent_ref"` // that app's id for it ("client:3")
	RemoteID    string `json:"remote_id"`
	DeliveredAt string `json:"delivered_at"`
	Source      string `json:"source"`
	UpdatedAt   string `json:"updated_at"`
}

// TimeProject is one Pocket Time project.
type TimeProject struct {
	App       string `json:"app"`
	RecordID  string `json:"record_id"` // "project:3"
	Path      string `json:"path"`
	Name      string `json:"name"`
	Client    string `json:"client"`
	Billable  bool   `json:"billable"`
	Archived  bool   `json:"archived"`
	UpdatedAt string `json:"updated_at"`
}

// Time reads GET /api/v1/export.json of Pocket Time
// ({"app":"pocket-time","projects":[…],"entries":[…]}). Notes and tags are
// walked past unread.
type Time struct{}

func (Time) App() string  { return "time" }
func (Time) Name() string { return "Pocket Time" }

// TimeSchemas are the export contract versions this adapter reads.
var TimeSchemas = map[string]bool{"1": true}

func (Time) Read(r io.Reader, max int64, insp *Inspector) (*Batch, int64, error) {
	b := &Batch{App: "time", Schema: "time/1"}
	var app, schema string
	type project struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		Client    string `json:"client"`
		Billable  bool   `json:"billable"`
		Archived  bool   `json:"archived"`
		UpdatedAt string `json:"updated_at"`
	}
	type entry struct {
		ID          int64  `json:"id"`
		Title       string `json:"title"`
		ProjectID   *int64 `json:"project_id"`
		Billable    bool   `json:"billable"`
		StartedAt   string `json:"started_at"`
		EndedAt     string `json:"ended_at"`
		Date        string `json:"date"`
		DurationS   int64  `json:"duration_s"`
		Running     bool   `json:"running"`
		Source      string `json:"source"`
		App         string `json:"app"`
		AppRef      string `json:"app_ref"`
		AppLabel    string `json:"app_label"`
		Collected   bool   `json:"collected"`
		RemoteID    string `json:"remote_id"`
		DeliveredAt string `json:"delivered_at"`
		UpdatedAt   string `json:"updated_at"`
	}
	var projects []project
	var entries []entry
	str := func(dst *string) Handler {
		return func(raw json.RawMessage) error { _ = json.Unmarshal(raw, dst); return nil }
	}
	w := &Walker{Inspect: insp, Handlers: map[string]Handler{
		"app":            str(&app),
		"version":        str(&b.AppVersion),
		"exported_at":    str(&b.ExportedAt),
		"schema_version": func(raw json.RawMessage) error { schema = strings.Trim(string(raw), `"`); return nil },
		"projects[]": func(raw json.RawMessage) error {
			var p project
			if err := json.Unmarshal(raw, &p); err != nil {
				return fmt.Errorf("a project: %w", err)
			}
			projects = append(projects, p)
			return nil
		},
		"entries[]": func(raw json.RawMessage) error {
			var e entry
			if err := json.Unmarshal(raw, &e); err != nil {
				return fmt.Errorf("an entry: %w", err)
			}
			entries = append(entries, e)
			return nil
		},
	}}
	b.Kept = []string{"app", "version", "exported_at", "schema_version", "projects[]", "entries[]"}
	for _, f := range []string{"id", "name", "client", "billable", "archived", "updated_at"} {
		b.Kept = append(b.Kept, "projects[]."+f)
	}
	for _, f := range []string{"id", "title", "project_id", "billable", "started_at", "ended_at", "date", "duration_s", "running", "source", "app", "app_ref", "app_label", "collected", "remote_id", "delivered_at", "updated_at"} {
		b.Kept = append(b.Kept, "entries[]."+f)
	}
	if err := w.Walk(r, max); err != nil {
		return nil, w.Bytes, err
	}
	if app != "pocket-time" {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("not a Pocket Time export (app %q)", app)}
	}
	if schema == "" {
		schema = "1"
	}
	if !TimeSchemas[schema] {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("Pocket Time export contract %s is newer than this Insights knows (it reads %s); update Insights", schema, keys(TimeSchemas))}
	}
	b.Schema = "time/" + schema
	byID := map[int64]project{}
	pt := Table{Schema: Schemas["time_projects"]}
	sort.Slice(projects, func(i, j int) bool { return projects[i].ID < projects[j].ID })
	for _, p := range projects {
		byID[p.ID] = p
		row := TimeProject{App: "time", RecordID: fmt.Sprintf("project:%d", p.ID), Path: "/projects", Name: strings.TrimSpace(p.Name),
			Client: strings.TrimSpace(p.Client), Billable: p.Billable, Archived: p.Archived, UpdatedAt: p.UpdatedAt}
		pt.Rows, pt.IDs = append(pt.Rows, row), append(pt.IDs, row.RecordID)
	}
	et := Table{Schema: Schemas["time_entries"]}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	for _, e := range entries {
		if e.Collected {
			b.Dropped++ // a mirror of time kept in another app: that app is the source
			continue
		}
		row := TimeEntry{App: "time", RecordID: fmt.Sprintf("entry:%d", e.ID), Date: normDate(e.Date), Title: strings.TrimSpace(firstOf(e.Title, e.AppLabel, "Time entry")),
			Billable: e.Billable, StartedAt: e.StartedAt, EndedAt: e.EndedAt, DurationS: e.DurationS, Running: e.Running || e.EndedAt == "",
			SentTo: e.App, SentRef: e.AppRef, RemoteID: e.RemoteID, DeliveredAt: e.DeliveredAt, Source: e.Source, UpdatedAt: e.UpdatedAt}
		if row.Date == "" {
			row.Date = localDate(e.StartedAt)
		}
		if row.Date != "" {
			row.Path = "/entries?week=" + row.Date
		} else {
			row.Path = "/entries"
		}
		if e.ProjectID != nil {
			row.ProjectID = *e.ProjectID
			p := byID[row.ProjectID]
			row.Project, row.Client = strings.TrimSpace(p.Name), strings.TrimSpace(p.Client)
			if row.Date != "" {
				row.Path += "&project=" + strconv.FormatInt(row.ProjectID, 10)
			}
		}
		et.Rows, et.IDs = append(et.Rows, row), append(et.IDs, row.RecordID)
		b.span(row.Date)
	}
	b.Extra = []Table{et, pt}
	b.Records = len(et.Rows)
	return b, w.Bytes, nil
}

// ---- Invoicing ----

// InvClient is one Invoicing client: its name and currency, nothing else
// (no address, e-mail, tax id or notes).
type InvClient struct {
	App      string `json:"app"`
	RecordID string `json:"record_id"` // "client:3"
	Path     string `json:"path"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Archived bool   `json:"archived"`
}

// Invoice is one invoice; amounts in minor units of its currency.
type Invoice struct {
	App          string  `json:"app"`
	RecordID     string  `json:"record_id"` // "invoice:12"
	Date         string  `json:"date"`      // issue date
	Path         string  `json:"path"`
	Number       string  `json:"number"`
	ClientID     int64   `json:"client_id"`
	Client       string  `json:"client"`
	Status       string  `json:"status"`
	Currency     string  `json:"currency"`
	ExchangeRate float64 `json:"exchange_rate"` // to the base currency
	Net          int64   `json:"net"`           // subtotal less discounts, before tax
	Tax          int64   `json:"tax"`
	Total        int64   `json:"total"`
	Paid         int64   `json:"paid"`
	DueDate      string  `json:"due_date"`
	BillingMode  string  `json:"billing_mode"`
	UpdatedAt    string  `json:"updated_at"`
}

// InvLine is one invoice line.
type InvLine struct {
	App         string  `json:"app"`
	RecordID    string  `json:"record_id"` // "line:40"
	Path        string  `json:"path"`
	InvoiceID   int64   `json:"invoice_id"`
	Description string  `json:"description"`
	Unit        string  `json:"unit"`
	Quantity    float64 `json:"quantity"`
	UnitPrice   int64   `json:"unit_price"`
	LineTotal   int64   `json:"line_total"`
}

// InvPayment is one payment against an invoice.
type InvPayment struct {
	App          string  `json:"app"`
	RecordID     string  `json:"record_id"` // "payment:4"
	Date         string  `json:"date"`
	Path         string  `json:"path"`
	InvoiceID    int64   `json:"invoice_id"`
	Amount       int64   `json:"amount"`
	Currency     string  `json:"currency"`
	ExchangeRate float64 `json:"exchange_rate"`
	Applied      int64   `json:"applied"` // in the invoice's currency
}

// InvTime is one time entry kept in Invoicing.
type InvTime struct {
	App        string `json:"app"`
	RecordID   string `json:"record_id"` // "time:7"
	Date       string `json:"date"`
	Path       string `json:"path"`
	ClientID   int64  `json:"client_id"`
	Client     string `json:"client"`
	Project    string `json:"project"`
	Title      string `json:"title"`
	StartedAt  string `json:"started_at"`
	EndedAt    string `json:"ended_at"`
	Minutes    int64  `json:"minutes"`
	Billable   bool   `json:"billable"`
	Rate       int64  `json:"rate"` // per hour, minor units (0 = the client's default)
	InvoiceID  int64  `json:"invoice_id"`
	Source     string `json:"source"`      // "app" (typed in Invoicing) | "time" (written by Pocket Time)
	ExternalID string `json:"external_id"` // "time:<Pocket Time entry id>"
}

// Invoicing reads GET /api/v1/export.json of Pocket Invoicing ({"settings":
// {…}, "clients":[…], "invoices":[…], "payments":[…], "time_entries":[…],
// …}). Templates, products, recurring profiles, expenses, attachments and
// every address, e-mail or note are walked past unread.
type Invoicing struct{}

func (Invoicing) App() string  { return "invoicing" }
func (Invoicing) Name() string { return "Pocket Invoicing" }

// InvoicingSchemas are the export contract versions this adapter reads.
var InvoicingSchemas = map[string]bool{"1": true}

func (Invoicing) Read(r io.Reader, max int64, insp *Inspector) (*Batch, int64, error) {
	b := &Batch{App: "invoicing", Schema: "invoicing/1"}
	var schema string
	var sawSettings bool
	type client struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Currency string `json:"currency"`
		Archived bool   `json:"archived"`
	}
	type item struct {
		ID          int64   `json:"id"`
		Description string  `json:"description"`
		Unit        string  `json:"unit"`
		Quantity    float64 `json:"quantity"`
		UnitPrice   float64 `json:"unit_price"`
		LineTotal   float64 `json:"line_total"`
	}
	type invoice struct {
		ID            int64   `json:"id"`
		Number        string  `json:"number"`
		ClientID      int64   `json:"client_id"`
		ClientName    string  `json:"client_name"`
		Status        string  `json:"status"`
		IssueDate     string  `json:"issue_date"`
		DueDate       string  `json:"due_date"`
		Currency      string  `json:"currency"`
		ExchangeRate  float64 `json:"exchange_rate"`
		BillingMode   string  `json:"billing_mode"`
		Subtotal      float64 `json:"subtotal"`
		DiscountTotal float64 `json:"discount_total"`
		TaxTotal      float64 `json:"tax_total"`
		Total         float64 `json:"total"`
		AmountPaid    float64 `json:"amount_paid"`
		UpdatedAt     string  `json:"updated_at"`
		Items         []item  `json:"items"`
	}
	type payment struct {
		ID            int64   `json:"id"`
		InvoiceID     int64   `json:"invoice_id"`
		Date          string  `json:"date"`
		Amount        float64 `json:"amount"`
		Currency      string  `json:"currency"`
		ExchangeRate  float64 `json:"exchange_rate"`
		AppliedAmount float64 `json:"applied_amount"`
	}
	type timeEntry struct {
		ID              int64    `json:"id"`
		ClientID        int64    `json:"client_id"`
		ClientName      string   `json:"client_name"`
		Project         string   `json:"project"`
		Description     string   `json:"description"`
		StartedAt       string   `json:"started_at"`
		EndedAt         *string  `json:"ended_at"`
		DurationMinutes int64    `json:"duration_minutes"`
		Billable        bool     `json:"billable"`
		Rate            *float64 `json:"rate"`
		InvoiceID       *int64   `json:"invoice_id"`
		Source          string   `json:"source"`
		ExternalID      string   `json:"external_id"`
	}
	var clients []client
	var invoices []invoice
	var payments []payment
	var times []timeEntry
	w := &Walker{Inspect: insp, Handlers: map[string]Handler{
		"version":     func(raw json.RawMessage) error { _ = json.Unmarshal(raw, &b.AppVersion); return nil },
		"exported_at": func(raw json.RawMessage) error { _ = json.Unmarshal(raw, &b.ExportedAt); return nil },
		"schema_version": func(raw json.RawMessage) error {
			schema = strings.Trim(string(raw), `"`)
			return nil
		},
		"settings.base_currency": func(raw json.RawMessage) error {
			sawSettings = true
			_ = json.Unmarshal(raw, &b.HomeCurrency)
			return nil
		},
		"clients[]": func(raw json.RawMessage) error {
			var c client
			if err := json.Unmarshal(raw, &c); err != nil {
				return fmt.Errorf("a client: %w", err)
			}
			clients = append(clients, c)
			return nil
		},
		"invoices[]": func(raw json.RawMessage) error {
			var v invoice
			if err := json.Unmarshal(raw, &v); err != nil {
				return fmt.Errorf("an invoice: %w", err)
			}
			invoices = append(invoices, v)
			return nil
		},
		"payments[]": func(raw json.RawMessage) error {
			var p payment
			if err := json.Unmarshal(raw, &p); err != nil {
				return fmt.Errorf("a payment: %w", err)
			}
			payments = append(payments, p)
			return nil
		},
		"time_entries[]": func(raw json.RawMessage) error {
			var t timeEntry
			if err := json.Unmarshal(raw, &t); err != nil {
				return fmt.Errorf("a time entry: %w", err)
			}
			times = append(times, t)
			return nil
		},
	}}
	b.Kept = []string{"version", "exported_at", "schema_version", "settings.base_currency", "clients[]", "invoices[]", "invoices[].items", "invoices[].items[]", "payments[]", "time_entries[]"}
	for _, f := range []string{"id", "name", "currency", "archived"} {
		b.Kept = append(b.Kept, "clients[]."+f)
	}
	for _, f := range []string{"id", "number", "client_id", "client_name", "status", "issue_date", "due_date", "currency", "exchange_rate", "billing_mode", "subtotal", "discount_total", "tax_total", "total", "amount_paid", "updated_at"} {
		b.Kept = append(b.Kept, "invoices[]."+f)
	}
	for _, f := range []string{"id", "description", "unit", "quantity", "unit_price", "line_total"} {
		b.Kept = append(b.Kept, "invoices[].items[]."+f)
	}
	for _, f := range []string{"id", "invoice_id", "date", "amount", "currency", "exchange_rate", "applied_amount"} {
		b.Kept = append(b.Kept, "payments[]."+f)
	}
	for _, f := range []string{"id", "client_id", "client_name", "project", "description", "started_at", "ended_at", "duration_minutes", "billable", "rate", "invoice_id", "source", "external_id"} {
		b.Kept = append(b.Kept, "time_entries[]."+f)
	}
	if err := w.Walk(r, max); err != nil {
		return nil, w.Bytes, err
	}
	if !sawSettings || b.ExportedAt == "" {
		return nil, w.Bytes, &SchemaError{"not a Pocket Invoicing export (no settings.base_currency)"}
	}
	if schema == "" {
		schema = "1"
	}
	if !InvoicingSchemas[schema] {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("Pocket Invoicing export contract %s is newer than this Insights knows (it reads %s); update Insights", schema, keys(InvoicingSchemas))}
	}
	b.Schema = "invoicing/" + schema
	b.HomeCurrency = strings.ToUpper(strings.TrimSpace(b.HomeCurrency))
	minor := func(x float64, what string) int64 {
		v, ok := Minor(x)
		if !ok {
			b.Inexact = append(b.Inexact, what)
		}
		return v
	}

	ct := Table{Schema: Schemas["invoicing_clients"]}
	sort.Slice(clients, func(i, j int) bool { return clients[i].ID < clients[j].ID })
	for _, c := range clients {
		row := InvClient{App: "invoicing", RecordID: fmt.Sprintf("client:%d", c.ID), Path: fmt.Sprintf("/clients/%d", c.ID), Name: strings.TrimSpace(c.Name),
			Currency: strings.ToUpper(c.Currency), Archived: c.Archived}
		ct.Rows, ct.IDs = append(ct.Rows, row), append(ct.IDs, row.RecordID)
	}
	vt := Table{Schema: Schemas["invoicing_invoices"]}
	lt := Table{Schema: Schemas["invoicing_lines"]}
	sort.Slice(invoices, func(i, j int) bool { return invoices[i].ID < invoices[j].ID })
	for _, v := range invoices {
		id := fmt.Sprintf("invoice:%d", v.ID)
		row := Invoice{App: "invoicing", RecordID: id, Date: normDate(v.IssueDate), Path: fmt.Sprintf("/invoices/%d", v.ID), Number: v.Number,
			ClientID: v.ClientID, Client: strings.TrimSpace(v.ClientName), Status: v.Status, Currency: strings.ToUpper(v.Currency), ExchangeRate: v.ExchangeRate,
			Net: minor(v.Subtotal, id+" subtotal") - minor(v.DiscountTotal, id+" discount"),
			Tax: minor(v.TaxTotal, id+" tax"), Total: minor(v.Total, id+" total"), Paid: minor(v.AmountPaid, id+" paid"),
			DueDate: normDate(v.DueDate), BillingMode: v.BillingMode, UpdatedAt: v.UpdatedAt}
		vt.Rows, vt.IDs = append(vt.Rows, row), append(vt.IDs, id)
		b.span(row.Date)
		for _, it := range v.Items {
			lid := fmt.Sprintf("line:%d", it.ID)
			l := InvLine{App: "invoicing", RecordID: lid, Path: row.Path, InvoiceID: v.ID, Description: strings.TrimSpace(it.Description), Unit: strings.TrimSpace(it.Unit),
				Quantity: it.Quantity, UnitPrice: roundMinor(it.UnitPrice), LineTotal: roundMinor(it.LineTotal)}
			lt.Rows, lt.IDs = append(lt.Rows, l), append(lt.IDs, lid)
		}
	}
	pt := Table{Schema: Schemas["invoicing_payments"]}
	sort.Slice(payments, func(i, j int) bool { return payments[i].ID < payments[j].ID })
	for _, p := range payments {
		id := fmt.Sprintf("payment:%d", p.ID)
		row := InvPayment{App: "invoicing", RecordID: id, Date: normDate(p.Date), Path: fmt.Sprintf("/invoices/%d", p.InvoiceID), InvoiceID: p.InvoiceID,
			Amount: minor(p.Amount, id+" amount"), Currency: strings.ToUpper(p.Currency), ExchangeRate: p.ExchangeRate, Applied: minor(p.AppliedAmount, id+" applied")}
		pt.Rows, pt.IDs = append(pt.Rows, row), append(pt.IDs, id)
		b.span(row.Date)
	}
	tt := Table{Schema: Schemas["invoicing_time"]}
	sort.Slice(times, func(i, j int) bool { return times[i].ID < times[j].ID })
	for _, t := range times {
		id := fmt.Sprintf("time:%d", t.ID)
		row := InvTime{App: "invoicing", RecordID: id, Date: localDate(t.StartedAt), Path: fmt.Sprintf("/time?client_id=%d", t.ClientID), ClientID: t.ClientID,
			Client: strings.TrimSpace(t.ClientName), Project: strings.TrimSpace(t.Project), Title: strings.TrimSpace(firstOf(t.Description, t.Project, "Time entry")),
			StartedAt: t.StartedAt, Minutes: t.DurationMinutes, Billable: t.Billable, Source: t.Source, ExternalID: t.ExternalID}
		if t.EndedAt != nil {
			row.EndedAt = *t.EndedAt
		}
		if t.Rate != nil {
			row.Rate = roundMinor(*t.Rate)
		}
		if t.InvoiceID != nil {
			row.InvoiceID = *t.InvoiceID
		}
		tt.Rows, tt.IDs = append(tt.Rows, row), append(tt.IDs, id)
		b.span(row.Date)
	}
	b.Extra = []Table{ct, vt, lt, pt, tt}
	b.Records = len(vt.Rows) + len(pt.Rows) + len(tt.Rows)
	return b, w.Bytes, nil
}

// roundMinor keeps a unit price or line total in minor units, rounded (a
// rate times a fraction of an hour may have more decimals; only invoice
// totals and payments are held to whole cents).
func roundMinor(x float64) int64 {
	v, _ := Minor(x)
	return v
}

// localDate is the local date of a timestamp ("" when unreadable).
func localDate(ts string) string {
	ts = strings.TrimSpace(ts)
	if ts == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04"} {
		if t, err := time.Parse(layout, ts); err == nil {
			if strings.HasSuffix(layout, "07:00") || strings.Contains(layout, "Z07") {
				return t.Local().Format("2006-01-02")
			}
			return t.Format("2006-01-02")
		}
	}
	return normDate(ts)
}

func firstOf(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
