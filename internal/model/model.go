// Package model is Insights' built-in models (in place of dbt): SQL steps
// that run in order over one person's current snapshots, each followed by
// checks, from the clean source tables to the joined tables the views read.
//
// The graph:
//
//	source (clean) tables, one set per app, written by the adapters
//	   garage_costs · money_transactions · money_categories
//	   time_entries · time_projects
//	   invoicing_clients · invoicing_invoices · invoicing_lines · invoicing_payments · invoicing_time
//	state tables, from SQLite: the person's corrections and settings
//	   state_project_clients · state_meta
//	steps (joined → outputs):
//	   links_car      Garage records and the Money payments they were booked as
//	   links_work     Time entries and their Invoicing twins; sessions → invoices; payments → invoices
//	   links          both, for the timeline and the API
//	   clients        Invoicing clients
//	   projects       Time projects, with the client the person chose (or a suggestion)
//	   work_sessions  one row per work session, counted once across Time and Invoicing
//	   invoices_base  one row per invoice, in the base currency, with the hours billed on it
//	   timeline       everything the person did, every connected app, in time order
//	   days           one row per day, records per app
//
// A step is built with CREATE TEMP TABLE on one DuckDB connection, checked,
// and written as Parquet into the run's folder. A failed check stops that
// step and every step that reads it; the person gets a notice and the views
// that need it say so instead of drawing a quietly wrong chart.
//
// Privacy tiers travel along the graph: a step's tier is the strictest tier
// of what it reads (see Tier).
package model

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
)

// Version changes whenever a step's SQL changes, so old runs are rebuilt.
const Version = "2.2"

// Check kinds.
const (
	Unique     = "unique"       // no two rows share Col
	Dated      = "dated"        // every row (matching Where) has a date in Col
	DateFormat = "date_format"  // Col is empty or YYYY-MM-DD
	Minor      = "minor_units"  // Col is a whole number (money in minor units), not null where Where holds
	SameRows   = "same_rows_as" // as many rows as Of (a join kept the grain)
	NonNeg     = "not_negative" // Col >= 0
	OneToOne   = "one_to_one"   // each record is linked at most once per kind (Col lists kinds)
)

// Check is one check after a step.
type Check struct {
	Kind  string `json:"kind"`
	Col   string `json:"col,omitempty"`
	Where string `json:"where,omitempty"`
	Of    string `json:"of,omitempty"`
	// Warn: a failure is reported but does not stop the step.
	Warn bool   `json:"warn,omitempty"`
	Doc  string `json:"doc"`
}

// Step is one SQL step.
type Step struct {
	Name   string   `json:"name"`
	Layer  string   `json:"layer"` // joined | output
	Doc    string   `json:"doc"`
	Reads  []string `json:"reads"`
	SQL    string   `json:"-"`
	Checks []Check  `json:"checks"`
}

// State tables come from SQLite; they carry no tier of their own.
var stateTables = map[string]string{
	"state_project_clients": "project_id BIGINT, client_id BIGINT",
	"state_meta":            "key VARCHAR, value VARCHAR",
}

// Steps run in this order (each reads only sources, state and steps above).
var Steps = []Step{
	{
		Name: "links_car", Layer: "joined",
		Doc:   "Car records that share an id: a Garage record and the Money payment it was booked as (booked_as), found from either side.",
		Reads: []string{"garage_costs", "money_transactions"},
		SQL: `SELECT DISTINCT kind, from_app, from_id, to_app, to_id FROM (
  SELECT 'booked_as' AS kind, 'garage' AS from_app, c.record_id AS from_id, 'money' AS to_app, t.record_id AS to_id
    FROM garage_costs c JOIN money_transactions t ON t.record_id = 'tx:' || CAST(c.money_tx_id AS VARCHAR) WHERE c.money_tx_id <> 0
  UNION ALL
  SELECT 'booked_as', 'garage', c.record_id, 'money', t.record_id
    FROM money_transactions t JOIN garage_costs c ON c.record_id = t.external_id WHERE t.source = 'garage'
)`,
		Checks: []Check{
			{Kind: OneToOne, Col: "booked_as", Warn: true, Doc: "a Garage record and a Money payment are linked to one other record at most (the car-cost view keeps the first)"},
		},
	},
	{
		Name: "links_work", Layer: "joined",
		Doc:   "Work records that share an id: a Pocket Time entry and the Invoicing entry Time wrote for it (sent_to, found from either side), an Invoicing entry and the invoice it was billed on (billed_on), a payment and its invoice (pays).",
		Reads: []string{"time_entries", "invoicing_time", "invoicing_invoices", "invoicing_payments"},
		SQL: `SELECT DISTINCT kind, from_app, from_id, to_app, to_id FROM (
  SELECT 'sent_to' AS kind, 'time' AS from_app, e.record_id AS from_id, 'invoicing' AS to_app, i.record_id AS to_id
    FROM time_entries e JOIN invoicing_time i ON i.record_id = 'time:' || e.remote_id WHERE e.sent_to = 'invoicing' AND e.remote_id <> ''
  UNION ALL
  SELECT 'sent_to', 'time', e.record_id, 'invoicing', i.record_id
    FROM invoicing_time i JOIN time_entries e ON e.record_id = 'entry:' || substr(i.external_id, 6) WHERE i.external_id LIKE 'time:%'
  UNION ALL
  SELECT 'billed_on', 'invoicing', i.record_id, 'invoicing', v.record_id
    FROM invoicing_time i JOIN invoicing_invoices v ON v.record_id = 'invoice:' || CAST(i.invoice_id AS VARCHAR) WHERE i.invoice_id <> 0
  UNION ALL
  SELECT 'pays', 'invoicing', p.record_id, 'invoicing', v.record_id
    FROM invoicing_payments p JOIN invoicing_invoices v ON v.record_id = 'invoice:' || CAST(p.invoice_id AS VARCHAR)
)`,
		Checks: []Check{
			{Kind: OneToOne, Col: "sent_to", Doc: "a Pocket Time entry and an Invoicing entry are linked to one other record at most"},
		},
	},
	{
		Name: "links", Layer: "output",
		Doc:   "Every shared-id link, car and work together.",
		Reads: []string{"links_car", "links_work"},
		SQL:   `SELECT * FROM links_car UNION ALL SELECT * FROM links_work`,
	},
	{
		Name: "clients", Layer: "joined",
		Doc:    "Invoicing clients (name and currency).",
		Reads:  []string{"invoicing_clients"},
		SQL:    `SELECT record_id, name, currency, archived, path FROM invoicing_clients`,
		Checks: []Check{{Kind: Unique, Col: "record_id", Doc: "no client twice"}},
	},
	{
		Name: "projects", Layer: "joined",
		Doc:   "Pocket Time projects with the Invoicing client the person chose for them, else a suggestion: the client their time was sent to from Time (shared ids), or a client with exactly the same name. A suggestion is never applied until the person confirms it.",
		Reads: []string{"time_projects", "time_entries", "invoicing_time", "invoicing_clients", "links_work", "state_project_clients"},
		SQL: `WITH sent AS (
  SELECT e.project_id, 'client:' || CAST(i.client_id AS VARCHAR) AS cid, count(*) AS n
  FROM links_work l JOIN time_entries e ON e.record_id = l.from_id JOIN invoicing_time i ON i.record_id = l.to_id
  WHERE l.kind = 'sent_to' AND e.project_id <> 0 AND i.client_id <> 0 GROUP BY 1, 2
), best AS (SELECT project_id, arg_max(cid, n) AS cid FROM sent GROUP BY 1),
named AS (SELECT lower(trim(name)) AS k, min(record_id) AS record_id FROM invoicing_clients GROUP BY 1 HAVING count(*) = 1)
SELECT p.record_id, CAST(substr(p.record_id, 9) AS BIGINT) AS project_id, p.name, p.client AS time_client, p.billable, p.archived, p.path,
  CASE WHEN m.client_id IS NULL THEN '' WHEN m.client_id = 0 THEN 'none' ELSE 'client:' || CAST(m.client_id AS VARCHAR) END AS chosen,
  coalesce(b.cid, nm.record_id, '') AS suggested,
  CASE WHEN b.cid IS NOT NULL THEN 'its time was sent there from Pocket Time' WHEN nm.record_id IS NOT NULL THEN 'same name' ELSE '' END AS suggested_why
FROM time_projects p
LEFT JOIN state_project_clients m ON m.project_id = CAST(substr(p.record_id, 9) AS BIGINT)
LEFT JOIN best b ON b.project_id = CAST(substr(p.record_id, 9) AS BIGINT)
LEFT JOIN named nm ON nm.k = lower(trim(p.client)) AND trim(p.client) <> ''`,
		Checks: []Check{{Kind: Unique, Col: "record_id", Doc: "no project twice"}, {Kind: SameRows, Of: "time_projects", Doc: "the joins kept one row per project"}},
	},
	{
		Name: "work_sessions", Layer: "joined",
		Doc:   "One row per work session. Every Invoicing time entry is one; a Pocket Time entry is one only when it is not the same session as an Invoicing entry (shared id: Time wrote it there), so a session in both apps counts once. A Time entry's client is the one the person chose for its project, else the client it was sent to. Running entries and entries with no date are listed as left out.",
		Reads: []string{"invoicing_time", "time_entries", "invoicing_clients", "links_work", "state_project_clients"},
		SQL: `WITH tl AS (SELECT from_id AS entry, to_id AS inv FROM links_work WHERE kind = 'sent_to'),
inv AS (
  SELECT 'invoicing:' || i.record_id AS session, 'invoicing' AS app, i.record_id, i.date, i.path, i.title, i.project, CAST(0 AS BIGINT) AS project_id,
    CASE WHEN i.client_id <> 0 THEN 'client:' || CAST(i.client_id AS VARCHAR) ELSE '' END AS client_id, '' AS time_client,
    i.minutes, i.billable,
    CASE WHEN i.invoice_id <> 0 THEN 'invoice:' || CAST(i.invoice_id AS VARCHAR) ELSE '' END AS invoice_id,
    coalesce('time:' || tl.entry, '') AS also_in, i.source,
    CASE WHEN coalesce(i.ended_at, '') = '' THEN 'still running' WHEN coalesce(i.date, '') = '' THEN 'no date' ELSE '' END AS left_out
  FROM invoicing_time i LEFT JOIN tl ON tl.inv = i.record_id
),
tim AS (
  SELECT 'time:' || e.record_id AS session, 'time' AS app, e.record_id, e.date, e.path, e.title, e.project, e.project_id,
    CASE WHEN m.client_id IS NOT NULL AND m.client_id <> 0 THEN 'client:' || CAST(m.client_id AS VARCHAR)
         WHEN m.client_id IS NULL AND e.sent_to = 'invoicing' AND e.sent_ref LIKE 'client:%' THEN e.sent_ref
         ELSE '' END AS client_id,
    e.client AS time_client,
    CAST(round(e.duration_s / 60.0) AS BIGINT) AS minutes, e.billable, '' AS invoice_id, '' AS also_in, e.source,
    CASE WHEN e.running THEN 'still running' WHEN coalesce(e.date, '') = '' THEN 'no date' ELSE '' END AS left_out
  FROM time_entries e LEFT JOIN state_project_clients m ON m.project_id = e.project_id AND e.project_id <> 0
  WHERE e.record_id NOT IN (SELECT entry FROM tl)
),
s AS (SELECT * FROM inv UNION ALL SELECT * FROM tim)
SELECT s.session, s.app, s.record_id, s.date, s.path, s.title, s.project, s.project_id, s.client_id, coalesce(c.name, '') AS client, s.time_client,
  s.minutes, s.billable, s.invoice_id, s.also_in, s.source, s.left_out
FROM s LEFT JOIN invoicing_clients c ON c.record_id = s.client_id`,
		Checks: []Check{
			{Kind: Unique, Col: "session", Doc: "each work session once (a shared id never makes two rows)"},
			{Kind: Dated, Col: "date", Where: "left_out = ''", Doc: "every counted session has a date"},
			{Kind: NonNeg, Col: "minutes", Doc: "no negative durations"},
		},
	},
	{
		Name: "invoices_base", Layer: "joined",
		Doc:   "One row per invoice, its amounts also in the base currency (Invoicing's own exchange rate), with the hours of the sessions billed on it summed first, so an invoice's amount stays whole however many sessions it has. Drafts, cancelled invoices and invoices with no rate to the base currency are listed as left out.",
		Reads: []string{"invoicing_invoices", "invoicing_lines", "work_sessions", "state_meta"},
		SQL: `WITH base AS (SELECT max(value) AS cur FROM state_meta WHERE key = 'invoicing.base_currency'),
hrs AS (SELECT invoice_id, CAST(sum(minutes) AS BIGINT) AS minutes, count(*) AS sessions FROM work_sessions WHERE invoice_id <> '' AND left_out = '' GROUP BY invoice_id),
ln AS (SELECT 'invoice:' || CAST(invoice_id AS VARCHAR) AS invoice_id, count(*) AS lines,
  CAST(sum(CASE WHEN lower(trim(unit)) IN ('h', 'h.', 'hr', 'hrs', 'hour', 'hours', 'sat', 'sati', 'sata', 'std', 'stunden') THEN quantity ELSE 0 END) AS DOUBLE) AS line_hours
  FROM invoicing_lines GROUP BY 1)
SELECT v.record_id, v.date, v.path, v.number, 'client:' || CAST(v.client_id AS VARCHAR) AS client_id, v.client, v.status, v.currency, v.exchange_rate,
  v.net, v.tax, v.total, v.paid,
  CASE WHEN v.currency = b.cur THEN v.net WHEN v.exchange_rate > 0 THEN CAST(round(v.net * v.exchange_rate) AS BIGINT) END AS net_base,
  CASE WHEN v.currency = b.cur THEN v.total WHEN v.exchange_rate > 0 THEN CAST(round(v.total * v.exchange_rate) AS BIGINT) END AS total_base,
  CASE WHEN v.currency = b.cur THEN v.paid WHEN v.exchange_rate > 0 THEN CAST(round(v.paid * v.exchange_rate) AS BIGINT) END AS paid_base,
  coalesce(h.minutes, 0) AS minutes, coalesce(h.sessions, 0) AS sessions, coalesce(ln.line_hours, 0) AS line_hours, coalesce(ln.lines, 0) AS lines,
  CASE WHEN v.status = 'draft' THEN 'a draft, not sent yet' WHEN v.status = 'cancelled' THEN 'cancelled'
       WHEN coalesce(v.date, '') = '' THEN 'no issue date'
       WHEN v.currency <> coalesce(b.cur, '') AND NOT (v.exchange_rate > 0) THEN 'in ' || v.currency || ' with no exchange rate to ' || coalesce(b.cur, 'the base currency')
       ELSE '' END AS left_out
FROM invoicing_invoices v CROSS JOIN base b LEFT JOIN hrs h ON h.invoice_id = v.record_id LEFT JOIN ln ON ln.invoice_id = v.record_id`,
		Checks: []Check{
			{Kind: Unique, Col: "record_id", Doc: "no invoice twice"},
			{Kind: SameRows, Of: "invoicing_invoices", Doc: "one row per invoice: joining sessions never repeats an invoice's amount"},
			{Kind: Minor, Col: "net_base", Where: "left_out = ''", Doc: "counted amounts are whole minor units"},
			{Kind: Minor, Col: "paid_base", Where: "left_out = ''", Doc: "paid amounts are whole minor units"},
			{Kind: Dated, Col: "date", Where: "left_out = ''", Doc: "every counted invoice has an issue date"},
		},
	},
	{
		Name: "timeline", Layer: "output",
		Doc:   "Everything the person did, from every connected app, in time order. Records that share an id (a Garage record and its Money payment, a Time entry and its Invoicing entry) carry the same group, so they show as one thing.",
		Reads: []string{"garage_costs", "money_transactions", "time_entries", "invoicing_time", "invoicing_invoices", "invoicing_payments", "links"},
		SQL: `WITH g AS (SELECT to_app || ':' || to_id AS key, from_app || ':' || from_id AS grp FROM links WHERE kind IN ('booked_as', 'sent_to')),
ev AS (
  SELECT 'garage' AS app, record_id, date, date AS ts, title, vehicle AS detail, 'cost' AS kind, amount, currency, CAST(NULL AS BIGINT) AS minutes, path FROM garage_costs
  UNION ALL SELECT 'money', record_id, date, date, coalesce(nullif(trim(description), ''), nullif(trim(payee), ''), 'Transaction'), category, kind, amount, currency, NULL, path FROM money_transactions
  UNION ALL SELECT 'time', record_id, date, started_at, title, project, 'work', NULL, NULL, CAST(round(duration_s / 60.0) AS BIGINT), path FROM time_entries
  UNION ALL SELECT 'invoicing', record_id, date, started_at, title, client || CASE WHEN project <> '' THEN ' · ' || project ELSE '' END, 'work', NULL, NULL, minutes, path FROM invoicing_time
  UNION ALL SELECT 'invoicing', record_id, date, date, 'Invoice ' || number, client, 'invoice', total, currency, NULL, path FROM invoicing_invoices WHERE status NOT IN ('draft', 'cancelled')
  UNION ALL SELECT 'invoicing', p.record_id, p.date, p.date, 'Payment received', coalesce('Invoice ' || v.number || ' · ' || v.client, ''), 'payment', p.amount, p.currency, NULL, p.path
    FROM invoicing_payments p LEFT JOIN invoicing_invoices v ON v.record_id = 'invoice:' || CAST(p.invoice_id AS VARCHAR)
)
SELECT ev.app || ':' || ev.record_id AS key, ev.app, ev.record_id, ev.date, ev.ts, ev.title, coalesce(ev.detail, '') AS detail, ev.kind, ev.amount, ev.currency, ev.minutes, ev.path,
  coalesce(g.grp, ev.app || ':' || ev.record_id) AS group_key
FROM ev LEFT JOIN g ON g.key = ev.app || ':' || ev.record_id
WHERE coalesce(ev.date, '') <> ''`,
		Checks: []Check{
			{Kind: Unique, Col: "key", Doc: "each record once"},
			{Kind: Dated, Col: "date", Doc: "every row has a date"},
			{Kind: DateFormat, Col: "date", Doc: "dates are YYYY-MM-DD"},
		},
	},
	{
		Name: "days", Layer: "output",
		Doc:   "One row per day from the first to the last record on the timeline, with how many records each app has that day and how many distinct things happened (records that share an id count once).",
		Reads: []string{"timeline"},
		SQL: `WITH b AS (SELECT min(CAST(date AS DATE)) AS lo, max(CAST(date AS DATE)) AS hi FROM timeline),
d AS (SELECT CAST(unnest(generate_series(CAST(lo AS TIMESTAMP), CAST(hi AS TIMESTAMP), INTERVAL 1 DAY)) AS DATE) AS day FROM b WHERE lo IS NOT NULL)
SELECT strftime(d.day, '%Y-%m-%d') AS date,
  count(t.key) FILTER (WHERE t.app = 'garage') AS garage,
  count(t.key) FILTER (WHERE t.app = 'money') AS money,
  count(t.key) FILTER (WHERE t.app = 'time') AS "time",
  count(t.key) FILTER (WHERE t.app = 'invoicing') AS invoicing,
  count(DISTINCT t.group_key) AS things
FROM d LEFT JOIN timeline t ON t.date = strftime(d.day, '%Y-%m-%d')
GROUP BY 1 ORDER BY 1`,
		Checks: []Check{{Kind: Unique, Col: "date", Doc: "one row per day"}, {Kind: Dated, Col: "date", Doc: "every row has a date"}},
	},
}

// StepByName finds a step.
func StepByName(name string) (Step, bool) {
	for _, s := range Steps {
		if s.Name == name {
			return s, true
		}
	}
	return Step{}, false
}

// AppOf is the app a source table belongs to ("" for steps and state).
func AppOf(table string) string {
	if s, ok := intake.Schemas[table]; ok {
		return s.App
	}
	return ""
}

// Apps are the apps a table depends on, along the graph.
func Apps(table string) []string {
	seen := map[string]bool{}
	var walk func(string)
	walk = func(t string) {
		if a := AppOf(t); a != "" {
			seen[a] = true
			return
		}
		if s, ok := StepByName(t); ok {
			for _, r := range s.Reads {
				walk(r)
			}
		}
	}
	walk(table)
	out := make([]string, 0, len(seen))
	for a := range seen {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

// Tier is a table's privacy tier: a source table has its app's tier; a step
// the strictest tier of everything it reads.
func Tier(table string, chosen map[string]string) string {
	apps := Apps(table)
	ts := make([]string, 0, len(apps))
	for _, a := range apps {
		ts = append(ts, tier.Of(a, chosen))
	}
	if t := tier.Strictest(ts...); t != "" {
		return t
	}
	return tier.A
}

// ---- running ----

// Input is one person's run: the Parquet file of each source table that is
// readable right now (others are empty), the tombstoned ids to hide, and the
// state from SQLite.
type Input struct {
	Files          map[string]string   // source table → absolute Parquet path
	Hide           map[string][]string // app → tombstoned record ids
	ProjectClients map[int64]int64
	Meta           map[string]string
	OutDir         string // absolute; created by Run
}

// CheckResult is how one check went.
type CheckResult struct {
	Check
	OK     bool   `json:"ok"`
	Bad    int64  `json:"bad"`
	Detail string `json:"detail,omitempty"`
}

// StepResult is how one step (or source table) went.
type StepResult struct {
	Name   string        `json:"name"`
	Layer  string        `json:"layer"`
	Doc    string        `json:"doc,omitempty"`
	Reads  []string      `json:"reads,omitempty"`
	State  string        `json:"state"` // ok | failed | skipped | empty
	Rows   int64         `json:"rows"`
	Ms     int64         `json:"ms"`
	Error  string        `json:"error,omitempty"`
	Checks []CheckResult `json:"checks"`
}

// Report is a run's outcome.
type Report struct {
	Version string       `json:"version"`
	OK      bool         `json:"ok"`
	Failed  []string     `json:"failed"`
	Sources []StepResult `json:"sources"`
	Steps   []StepResult `json:"steps"`
	Ms      int64        `json:"ms"`
}

// Failures are the failed checks of a report, as sentences.
func (r *Report) Failures() []string {
	var out []string
	for _, list := range [][]StepResult{r.Sources, r.Steps} {
		for _, s := range list {
			if s.State == "failed" {
				if s.Error != "" {
					out = append(out, fmt.Sprintf("%s: %s", s.Name, s.Error))
				}
				for _, c := range s.Checks {
					if !c.OK && !c.Warn {
						out = append(out, fmt.Sprintf("%s: %s (%s)", s.Name, c.Doc, c.Detail))
					}
				}
			}
		}
	}
	return out
}

// Step returns one step's result.
func (r *Report) Step(name string) (StepResult, bool) {
	for _, s := range r.Steps {
		if s.Name == name {
			return s, true
		}
	}
	return StepResult{}, false
}

// Run builds every step on conn (temp tables die with it) and writes each
// step that passed its checks to in.OutDir as <step>.parquet.
func Run(ctx context.Context, conn *sql.Conn, in Input) (*Report, error) {
	start := time.Now()
	rep := &Report{Version: Version, OK: true, Failed: []string{}, Sources: []StepResult{}, Steps: []StepResult{}}
	if err := os.MkdirAll(in.OutDir, 0o750); err != nil {
		return nil, err
	}
	exec := func(q string, args ...any) error {
		_, err := conn.ExecContext(ctx, q, args...)
		return err
	}
	// state tables
	for name, ddl := range stateTables {
		if err := exec(`CREATE OR REPLACE TEMP TABLE ` + name + ` (` + ddl + `)`); err != nil {
			return nil, err
		}
	}
	for p, c := range in.ProjectClients {
		if err := exec(`INSERT INTO state_project_clients VALUES (?, ?)`, p, c); err != nil {
			return nil, err
		}
	}
	for k, v := range in.Meta {
		if err := exec(`INSERT INTO state_meta VALUES (?, ?)`, k, v); err != nil {
			return nil, err
		}
	}
	failed := map[string]bool{}
	// source tables: the snapshot without its tombstoned records, or empty
	for _, name := range intake.SchemaNames() {
		sc := intake.Schemas[name]
		t0 := time.Now()
		res := StepResult{Name: name, Layer: "source", Doc: sc.Doc, State: "ok", Checks: []CheckResult{}}
		file := in.Files[name]
		var err error
		if file == "" {
			res.State = "empty"
			err = exec(`CREATE OR REPLACE TEMP TABLE ` + name + ` (` + sc.DDL() + `)`)
		} else {
			q := `CREATE OR REPLACE TEMP TABLE ` + name + ` AS SELECT ` + colList(sc) + ` FROM read_parquet(` + lit(file) + `)`
			if hide := in.Hide[sc.App]; sc.Records && len(hide) > 0 {
				q += ` WHERE NOT list_contains(` + litList(hide) + `, record_id)`
			}
			err = exec(q)
		}
		if err != nil {
			res.State, res.Error = "failed", err.Error()
		} else {
			res.Rows = count(ctx, conn, name)
			var checks []Check
			if sc.Records {
				checks = append(checks, Check{Kind: Unique, Col: "record_id", Doc: "no record twice"})
			}
			if hasCol(sc, "date") {
				checks = append(checks, Check{Kind: DateFormat, Col: "date", Doc: "dates are YYYY-MM-DD or empty"})
			}
			runChecks(ctx, conn, name, checks, &res)
		}
		res.Ms = time.Since(t0).Milliseconds()
		if res.State == "failed" {
			failed[name] = true
			rep.OK = false
			rep.Failed = append(rep.Failed, name)
		}
		rep.Sources = append(rep.Sources, res)
	}
	for _, st := range Steps {
		t0 := time.Now()
		res := StepResult{Name: st.Name, Layer: st.Layer, Doc: st.Doc, Reads: st.Reads, State: "ok", Checks: []CheckResult{}}
		for _, r := range st.Reads {
			if failed[r] {
				res.State, res.Error = "skipped", "it reads "+r+", which failed"
			}
		}
		if res.State == "ok" {
			if err := exec(`CREATE OR REPLACE TEMP TABLE ` + st.Name + ` AS ` + st.SQL); err != nil {
				res.State, res.Error = "failed", err.Error()
			} else {
				res.Rows = count(ctx, conn, st.Name)
				runChecks(ctx, conn, st.Name, st.Checks, &res)
			}
		}
		if res.State == "ok" {
			out := filepath.Join(in.OutDir, st.Name+".parquet")
			if err := exec(`COPY ` + st.Name + ` TO ` + lit(out) + ` (FORMAT parquet, COMPRESSION zstd)`); err != nil {
				res.State, res.Error = "failed", "writing it: "+err.Error()
			}
		}
		if res.State != "ok" {
			failed[st.Name] = true
			rep.OK = false
			rep.Failed = append(rep.Failed, st.Name)
			// an empty stand-in, so later steps can say why they were skipped
			_ = exec(`CREATE OR REPLACE TEMP TABLE ` + st.Name + ` AS SELECT 1 AS failed WHERE false`)
		}
		res.Ms = time.Since(t0).Milliseconds()
		rep.Steps = append(rep.Steps, res)
	}
	rep.Ms = time.Since(start).Milliseconds()
	return rep, nil
}

func runChecks(ctx context.Context, conn *sql.Conn, table string, checks []Check, res *StepResult) {
	for _, c := range checks {
		cr := CheckResult{Check: c, OK: true}
		var q string
		where := "true"
		if c.Where != "" {
			where = c.Where
		}
		switch c.Kind {
		case Unique:
			q = fmt.Sprintf(`SELECT count(*) FROM (SELECT %s FROM %s GROUP BY 1 HAVING count(*) > 1)`, c.Col, table)
		case Dated:
			q = fmt.Sprintf(`SELECT count(*) FROM %s WHERE coalesce(%s, '') = '' AND (%s)`, table, c.Col, where)
		case DateFormat:
			q = fmt.Sprintf(`SELECT count(*) FROM %s WHERE coalesce(%s, '') <> '' AND try_strptime(%s, '%%Y-%%m-%%d') IS NULL`, table, c.Col, c.Col)
		case NonNeg:
			q = fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s < 0`, table, c.Col)
		case SameRows:
			q = fmt.Sprintf(`SELECT abs((SELECT count(*) FROM %s) - (SELECT count(*) FROM %s))`, table, c.Of)
		case OneToOne:
			q = fmt.Sprintf(`SELECT count(*) FROM (SELECT from_id FROM %[1]s WHERE kind = '%[2]s' GROUP BY 1 HAVING count(*) > 1
				UNION ALL SELECT to_id FROM %[1]s WHERE kind = '%[2]s' GROUP BY 1 HAVING count(*) > 1)`, table, c.Col)
		case Minor:
			var typ string
			if err := conn.QueryRowContext(ctx, `SELECT column_type FROM (DESCRIBE `+table+`) WHERE column_name = ?`, c.Col).Scan(&typ); err != nil {
				cr.OK, cr.Detail = false, "no such column"
			} else if t := strings.ToUpper(typ); t != "BIGINT" && t != "INTEGER" && t != "HUGEINT" {
				cr.OK, cr.Detail = false, "the column is "+typ+", not a whole number"
			}
			q = fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s IS NULL AND (%s)`, table, c.Col, where)
		}
		if q != "" {
			if err := conn.QueryRowContext(ctx, q).Scan(&cr.Bad); err != nil {
				cr.OK, cr.Detail = false, err.Error()
			} else if cr.Bad > 0 {
				cr.OK = false
				if cr.Detail == "" {
					cr.Detail = fmt.Sprintf("%d %s", cr.Bad, plural(cr.Bad, "row breaks it", "rows break it"))
				}
			}
		}
		if !cr.OK && !c.Warn {
			res.State = "failed"
		}
		res.Checks = append(res.Checks, cr)
	}
}

func count(ctx context.Context, conn *sql.Conn, table string) int64 {
	var n int64
	_ = conn.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&n)
	return n
}

func colList(sc intake.Schema) string {
	names := make([]string, len(sc.Cols))
	for i, c := range sc.Cols {
		names[i] = c.Name
	}
	return strings.Join(names, ", ")
}

func hasCol(sc intake.Schema, name string) bool {
	for _, c := range sc.Cols {
		if c.Name == name {
			return true
		}
	}
	return false
}

func lit(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func litList(v []string) string {
	q := make([]string, len(v))
	for i, s := range v {
		q[i] = lit(s)
	}
	return "[" + strings.Join(q, ", ") + "]::VARCHAR[]"
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
