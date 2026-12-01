package intake

import (
	"fmt"
	"math"
	"strings"
)

// Col is one column of a clean table.
type Col struct {
	Name string
	Type string // DuckDB type: VARCHAR | BIGINT | DOUBLE | BOOLEAN
}

// Schema is a clean table's shape: the one declaration the adapter, the
// Parquet writer (lake) and the built-in models all read.
type Schema struct {
	App  string
	Name string // file name in a snapshot ("entries" → entries.parquet)
	Cols []Col
	// Records: rows carry record_id; they go into the inventory, are
	// tombstoned when they disappear and compacted out of old snapshots.
	Records bool
	// Dated: rows carry date; they count in the coverage calendar.
	Dated bool
	Doc   string
}

// Table is the source table name the models see ("time_entries").
func (s Schema) Table() string { return s.App + "_" + s.Name }

// DuckColumns is the column spec for read_json(columns=…).
func (s Schema) DuckColumns() string {
	parts := make([]string, len(s.Cols))
	for i, c := range s.Cols {
		parts[i] = fmt.Sprintf("%s:'%s'", c.Name, c.Type)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// DDL is the column list for an empty table of this shape.
func (s Schema) DDL() string {
	parts := make([]string, len(s.Cols))
	for i, c := range s.Cols {
		parts[i] = c.Name + " " + c.Type
	}
	return strings.Join(parts, ", ")
}

func cols(spec string) []Col {
	var out []Col
	for _, f := range strings.Split(spec, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		name, typ, _ := strings.Cut(f, " ")
		out = append(out, Col{Name: name, Type: strings.TrimSpace(typ)})
	}
	return out
}

// Schemas are every clean table Insights keeps, by source table name. Every
// row of a record table keeps app, record_id, date (when dated) and path:
// which app, its id there, when it happened, and the page that opens it.
var Schemas = map[string]Schema{}

// SchemasOf lists one app's tables in a fixed order.
func SchemasOf(app string) []Schema {
	var out []Schema
	for _, name := range schemaOrder {
		if s := Schemas[name]; s.App == app {
			out = append(out, s)
		}
	}
	return out
}

// SchemaNames lists every source table in a fixed order.
func SchemaNames() []string { return append([]string(nil), schemaOrder...) }

var schemaOrder []string

func addSchema(s Schema) {
	Schemas[s.Table()] = s
	schemaOrder = append(schemaOrder, s.Table())
}

func init() {
	addSchema(Schema{App: "garage", Name: "costs", Records: true, Dated: true, Doc: "Garage service records, repairs, upgrades, expenses and fill-ups that cost something",
		Cols: cols(`app VARCHAR, record_id VARCHAR, date VARCHAR, path VARCHAR, kind VARCHAR, vehicle_id BIGINT, vehicle VARCHAR, title VARCHAR, amount BIGINT, currency VARCHAR, money_tx_id BIGINT, updated_at VARCHAR`)})
	addSchema(Schema{App: "money", Name: "transactions", Records: true, Dated: true, Doc: "Money transactions",
		Cols: cols(`app VARCHAR, record_id VARCHAR, date VARCHAR, path VARCHAR, kind VARCHAR, amount BIGINT, currency VARCHAR, amount_home BIGINT, category_id BIGINT, category VARCHAR, payee VARCHAR, description VARCHAR, source VARCHAR, external_id VARCHAR, updated_at VARCHAR`)})
	addSchema(Schema{App: "money", Name: "categories", Doc: "Money categories",
		Cols: cols(`id BIGINT, parent_id BIGINT, name VARCHAR, kind VARCHAR`)})
	addSchema(Schema{App: "time", Name: "entries", Records: true, Dated: true, Doc: "Time entries tracked in Pocket Time (not the time it collects from other apps)",
		Cols: cols(`app VARCHAR, record_id VARCHAR, date VARCHAR, path VARCHAR, title VARCHAR, project_id BIGINT, project VARCHAR, client VARCHAR, billable BOOLEAN, started_at VARCHAR, ended_at VARCHAR, duration_s BIGINT, running BOOLEAN, sent_to VARCHAR, sent_ref VARCHAR, remote_id VARCHAR, delivered_at VARCHAR, source VARCHAR, updated_at VARCHAR`)})
	addSchema(Schema{App: "time", Name: "projects", Records: true, Doc: "Pocket Time projects",
		Cols: cols(`app VARCHAR, record_id VARCHAR, path VARCHAR, name VARCHAR, client VARCHAR, billable BOOLEAN, archived BOOLEAN, updated_at VARCHAR`)})
	addSchema(Schema{App: "invoicing", Name: "clients", Records: true, Doc: "Invoicing clients (name and currency only)",
		Cols: cols(`app VARCHAR, record_id VARCHAR, path VARCHAR, name VARCHAR, currency VARCHAR, archived BOOLEAN`)})
	addSchema(Schema{App: "invoicing", Name: "invoices", Records: true, Dated: true, Doc: "Invoices (dated by issue date), amounts in minor units of the invoice's currency",
		Cols: cols(`app VARCHAR, record_id VARCHAR, date VARCHAR, path VARCHAR, number VARCHAR, client_id BIGINT, client VARCHAR, status VARCHAR, currency VARCHAR, exchange_rate DOUBLE, net BIGINT, tax BIGINT, total BIGINT, paid BIGINT, due_date VARCHAR, billing_mode VARCHAR, updated_at VARCHAR`)})
	addSchema(Schema{App: "invoicing", Name: "lines", Records: true, Doc: "Invoice lines",
		Cols: cols(`app VARCHAR, record_id VARCHAR, path VARCHAR, invoice_id BIGINT, description VARCHAR, unit VARCHAR, quantity DOUBLE, unit_price BIGINT, line_total BIGINT`)})
	addSchema(Schema{App: "invoicing", Name: "payments", Records: true, Dated: true, Doc: "Payments received against invoices",
		Cols: cols(`app VARCHAR, record_id VARCHAR, date VARCHAR, path VARCHAR, invoice_id BIGINT, amount BIGINT, currency VARCHAR, exchange_rate DOUBLE, applied BIGINT`)})
	addSchema(Schema{App: "invoicing", Name: "time", Records: true, Dated: true, Doc: "Time entries kept in Invoicing (typed there, or written there by Pocket Time)",
		Cols: cols(`app VARCHAR, record_id VARCHAR, date VARCHAR, path VARCHAR, client_id BIGINT, client VARCHAR, project VARCHAR, title VARCHAR, started_at VARCHAR, ended_at VARCHAR, minutes BIGINT, billable BOOLEAN, rate BIGINT, invoice_id BIGINT, source VARCHAR, external_id VARCHAR`)})
	addSchema(Schema{App: "calendar", Name: "events", Records: true, Dated: true, Doc: "Calendar events of the person's own calendars (title, calendar, location, when); a repeating event is one row per occurrence",
		Cols: cols(`app VARCHAR, record_id VARCHAR, date VARCHAR, path VARCHAR, title VARCHAR, calendar VARCHAR, location VARCHAR, all_day BOOLEAN, started_at VARCHAR, ended_at VARCHAR, minutes BIGINT, days BIGINT, recurring BOOLEAN, series VARCHAR, busy BOOLEAN, updated_at VARCHAR`)})
	addSchema(Schema{App: "calendar", Name: "people", Records: true, Dated: true, Doc: "Who calendar events were with: attendees and organisers, name and e-mail address only (one row per event and person)",
		Cols: cols(`app VARCHAR, record_id VARCHAR, date VARCHAR, path VARCHAR, series VARCHAR, event VARCHAR, name VARCHAR, email VARCHAR, role VARCHAR`)})
	addSchema(Schema{App: "places", Name: "visits", Records: true, Dated: true, Doc: "Places visits (done or planned), what was spent and the Money transaction it was paid with",
		Cols: cols(`app VARCHAR, record_id VARCHAR, date VARCHAR, path VARCHAR, place_id BIGINT, place VARCHAR, kind VARCHAR, city VARCHAR, country VARCHAR, minutes BIGINT, spent BIGINT, currency VARCHAR, money_tx_id BIGINT, planned BOOLEAN, trip VARCHAR, updated_at VARCHAR`)})
	addSchema(Schema{App: "places", Name: "places", Records: true, Doc: "Places (name, kind, city, country, position)",
		Cols: cols(`app VARCHAR, record_id VARCHAR, path VARCHAR, name VARCHAR, kind VARCHAR, city VARCHAR, country VARCHAR, lat DOUBLE, lng DOUBLE, status VARCHAR, updated_at VARCHAR`)})
	addSchema(Schema{App: "weather", Name: "days", Records: true, Dated: true, Doc: "The weather diary: one row per place and day (no notes)",
		Cols: cols(`app VARCHAR, record_id VARCHAR, date VARCHAR, path VARCHAR, location_id BIGINT, location VARCHAR, home BOOLEAN, code BIGINT, t_min DOUBLE, t_max DOUBLE, precip DOUBLE, snow DOUBLE, wind DOUBLE, sunshine_h DOUBLE, updated_at VARCHAR`)})
	// the apps read through pocket:records (app_<slug>.go)
	registerPending()
	addMentions()
}

// Table is one clean table of a batch: its schema, its rows (JSON-encodable
// structs whose json names match the columns) and, for record tables, the
// record ids.
type Table struct {
	Schema Schema
	Rows   []any
	IDs    []string
}

// Minor turns an amount in major units (as Invoicing keeps money: 12.50)
// into minor units (1250). exact is false when the amount has more than two
// decimals (it cannot be kept in minor units without rounding).
func Minor(x float64) (v int64, exact bool) {
	m := x * 100
	r := math.Round(m)
	return int64(r), math.Abs(m-r) < 0.001
}
