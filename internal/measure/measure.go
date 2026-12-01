// Package measure declares the counting rules of every measure Insights
// shows, and what each analysis needs before it can be trusted (the
// readiness check).
//
// Every measure declares what one row stands for, which date counts, how
// currency is handled, how a total traces back to its inputs, and how joins
// keep that grain. Every total then splits into three parts, each of which
// opens its list of records:
//
//	Confirmed   counted once (records that share an id are one)
//	Unresolved  possible duplicates: shown beside the total, never quietly
//	            added in and never quietly left out
//	Left out    no date, another currency with no rate, a failed check,
//	            still running, a draft
package measure

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Rule is one measure's counting rule.
type Rule struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	View       string   `json:"view"`
	Grain      string   `json:"grain"`
	Date       string   `json:"date"`
	Currency   string   `json:"currency"`
	Trace      string   `json:"trace"`
	Joins      string   `json:"joins"`
	Confirmed  string   `json:"confirmed"`
	Unresolved string   `json:"unresolved"`
	LeftOut    string   `json:"left_out"`
	Reads      []string `json:"reads"`
}

// Rules are every measure's counting rule.
var Rules = []Rule{
	{
		ID: "car_cost", Name: "Car cost", View: "car-costs",
		Grain:      "One cost: a Garage service record, repair, upgrade, expense or fill-up, or a Money expense in a car category. A Garage record and the Money payment it was booked as are one cost.",
		Date:       "The day it happened: Garage's date; Money's booking date for costs only in Money.",
		Currency:   "Money's home currency (else Garage's). A cost in another currency counts with Money's home amount when it has one; otherwise it is left out.",
		Trace:      "Each cost lists its Garage record and the Money payment it shares an id with; both open in their apps.",
		Joins:      "Garage → Money by shared id (Garage's money_tx_id, or Money's source \"garage\" + external_id), one to one: a payment is never counted for two records.",
		Confirmed:  "Costs counted once, including a Garage record and its Money payment.",
		Unresolved: "A Money car expense on the same day and with the same amount as a Garage cost, with no shared id.",
		LeftOut:    "No date; another currency with no home amount.",
		Reads:      []string{"garage_costs", "money_transactions", "money_categories"},
	},
	{
		ID: "hours_worked", Name: "Hours worked", View: "projects",
		Grain:      "One work session. A Pocket Time entry and the Invoicing entry Time wrote for it are one session.",
		Date:       "The day the session was worked (its local date).",
		Currency:   "Not money.",
		Trace:      "Each session opens in Invoicing (its client's time) or in Pocket Time (its week); a session in both lists both.",
		Joins:      "Time ↔ Invoicing by shared id (Time's remote_id, Invoicing's external_id \"time:<entry>\"), one to one. A session's client: Invoicing's; for a Time-only session, the client you chose for its project, else the client it was sent to.",
		Confirmed:  "Sessions counted once.",
		Unresolved: "A Time entry and an Invoicing entry on the same day with the same length (within a minute) and no shared id: the Invoicing one counts, the Time one waits beside the total until you decide.",
		LeftOut:    "Still running; no date.",
		Reads:      []string{"work_sessions"},
	},
	{
		ID: "invoiced", Name: "Invoiced", View: "projects",
		Grain:      "One invoice, its whole amount before tax (subtotal less discounts). However many sessions were billed on it, its amount is counted once.",
		Date:       "The issue date.",
		Currency:   "Invoicing's base currency, converted with the invoice's own exchange rate (as Invoicing's reports do).",
		Trace:      "Each invoice opens in Invoicing and lists the sessions billed on it.",
		Joins:      "Sessions → invoice by the session's invoice_id, summed per invoice before joining, so the invoice's row is never repeated (checked: one row per invoice).",
		Confirmed:  "Invoices sent, viewed, partly paid, paid or overdue.",
		Unresolved: "None: an invoice is a single record in a single app.",
		LeftOut:    "Drafts, cancelled invoices, no issue date, another currency with no exchange rate.",
		Reads:      []string{"invoices_base"},
	},
	{
		ID: "paid", Name: "Paid", View: "projects",
		Grain:      "The amount paid against an invoice (Invoicing's amount_paid).",
		Date:       "The invoice's issue date (so paid and invoiced cover the same invoices).",
		Currency:   "Base currency, with the invoice's exchange rate.",
		Trace:      "Each invoice shows what was paid; its payments open with it in Invoicing.",
		Joins:      "None (a field of the invoice).",
		Confirmed:  "Paid amounts of the counted invoices.",
		Unresolved: "None.",
		LeftOut:    "As for the invoices.",
		Reads:      []string{"invoices_base"},
	},
	{
		ID: "effective_rate", Name: "Effective hourly rate", View: "projects",
		Grain:      "Invoiced amount per hour billed: the counted invoices that have sessions billed on them, their amounts over those sessions' hours.",
		Date:       "The invoices' issue dates (the sessions may be older).",
		Currency:   "Base currency per hour.",
		Trace:      "Each invoice shows its amount, its sessions and their hours.",
		Joins:      "Per invoice: one amount, the sum of its sessions' minutes. Invoices with no sessions billed on them (a fixed fee) are not in the rate.",
		Confirmed:  "Invoices with at least one session billed on them.",
		Unresolved: "None.",
		LeftOut:    "Invoices with no sessions billed on them; left-out invoices.",
		Reads:      []string{"invoices_base", "work_sessions"},
	},
}

// RulesFor lists the rules of one view.
func RulesFor(view string) []Rule {
	var out []Rule
	for _, r := range Rules {
		if r.View == view {
			out = append(out, r)
		}
	}
	return out
}

// ---- readiness ----

// Analysis is something Insights shows, with what it needs to be trusted.
type Analysis struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Path     string   `json:"path"`
	Apps     []string `json:"apps"`     // must be linked and readable
	Optional []string `json:"optional"` // used when there
	Reads    []string `json:"reads"`    // model tables whose checks must pass
	// MinRows: the table must hold at least this many counted rows.
	MinRows map[string]int `json:"min_rows"`
	// MinDays of history across Apps before the result is more than thin.
	MinDays int    `json:"min_days"`
	Doc     string `json:"doc"`
}

// Analyses are every analysis with its needs.
var Analyses = []Analysis{
	{ID: "car-costs", Name: "Car costs", Path: "/car-costs", Apps: []string{"garage", "money"},
		Reads: []string{"links_car"}, MinRows: map[string]int{"garage_costs": 1}, MinDays: 30,
		Doc: "Totals of real costs, so a short history is still right; a month or more is needed before months compare."},
	{ID: "projects", Name: "Project economics", Path: "/projects", Apps: []string{"invoicing"}, Optional: []string{"time"},
		Reads: []string{"work_sessions", "invoices_base"}, MinRows: map[string]int{"invoices_base": 1, "work_sessions": 1}, MinDays: 30,
		Doc: "Hours from Invoicing (and Pocket Time when linked), invoices from Invoicing. An effective rate needs at least one invoice with sessions billed on it."},
	{ID: "timeline", Name: "Timeline", Path: "/timeline", Optional: []string{"garage", "money", "time", "invoicing"},
		Reads: []string{"timeline"}, MinRows: map[string]int{"timeline": 1},
		Doc: "Everything from every linked app, in time order."},
}

// AnalysisByID finds an analysis.
func AnalysisByID(id string) (Analysis, bool) {
	for _, a := range Analyses {
		if a.ID == id {
			return a, true
		}
	}
	return Analysis{}, false
}

// AppFact is what the server knows about one app for one person right now.
type AppFact struct {
	App          string
	Name         string
	Readable     bool
	Why          string // when not readable
	Stale        bool   // the last pull failed; the previous one is shown
	LastComplete string // RFC3339
	DateMin      string
	DateMax      string
	Demo         bool
}

// Facts are the inputs of a readiness check.
type Facts struct {
	Apps    map[string]AppFact
	Rows    map[string]int64 // model/source table → counted rows
	Failed  map[string]string
	Pending int // possible duplicates waiting
	Now     time.Time
	// Extra advice from the analysis itself (e.g. no rate without billed sessions).
	Advice []string
}

// Item is one line of a readiness check.
type Item struct {
	OK   bool   `json:"ok"`
	Need bool   `json:"need"` // a failed need hides the result
	Text string `json:"text"`
}

// Readiness is whether an analysis can be trusted, and why not.
type Readiness struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	State string `json:"state"` // ready | thin | not_ready
	// Missing is the short reason when not ready.
	Missing string `json:"missing,omitempty"`
	Items   []Item `json:"items"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Days    int    `json:"days"`
}

// Evaluate runs the readiness check of one analysis.
func Evaluate(a Analysis, f Facts) Readiness {
	r := Readiness{ID: a.ID, Name: a.Name, Path: a.Path, State: "ready", Items: []Item{}}
	need := func(ok bool, text string) {
		r.Items = append(r.Items, Item{OK: ok, Need: true, Text: text})
		if !ok && r.State != "not_ready" {
			r.State, r.Missing = "not_ready", text
		}
	}
	advise := func(ok bool, text string) {
		r.Items = append(r.Items, Item{OK: ok, Text: text})
		if !ok && r.State == "ready" {
			r.State = "thin"
		}
	}
	now := f.Now
	if now.IsZero() {
		now = time.Now()
	}
	var have []AppFact
	for _, app := range a.Apps {
		af := f.Apps[app]
		if af.Readable {
			need(true, fmt.Sprintf("%s is linked and read%s.", af.Name, when(af, now)))
			have = append(have, af)
		} else {
			need(false, fmt.Sprintf("%s: %s.", orName(af), strings.TrimSuffix(orText(af.Why, "not linked"), ".")))
		}
	}
	anyOptional := false
	for _, app := range a.Optional {
		af := f.Apps[app]
		if af.Readable {
			anyOptional = true
			r.Items = append(r.Items, Item{OK: true, Text: fmt.Sprintf("%s is linked and read%s.", af.Name, when(af, now))})
			have = append(have, af)
		} else if len(a.Apps) > 0 {
			advise(false, fmt.Sprintf("Without %s (%s), this uses %s only.", orName(af), strings.TrimSuffix(orText(af.Why, "not linked"), "."), names(a.Apps, f)))
		}
	}
	if len(a.Apps) == 0 && !anyOptional {
		need(false, "No app is linked and readable yet.")
	}
	for _, af := range have {
		if af.Stale {
			advise(false, fmt.Sprintf("The last %s pull failed; this shows the previous one.", af.Name))
		} else if t, err := time.Parse(time.RFC3339Nano, af.LastComplete); err == nil && now.Sub(t) > 50*time.Hour && !af.Demo {
			advise(false, fmt.Sprintf("%s was last read %d days ago; newer records are not in yet.", af.Name, int(now.Sub(t).Hours()/24)))
		}
	}
	var failed []string
	for _, t := range a.Reads {
		if why, ok := f.Failed[t]; ok {
			failed = append(failed, t+": "+why)
		}
	}
	sort.Strings(failed)
	if len(failed) > 0 {
		need(false, "A check failed, so this is not shown: "+strings.Join(failed, "; ")+".")
	} else if len(a.Reads) > 0 && r.State != "not_ready" {
		need(true, "Every check on the tables it reads passed.")
	}
	if r.State != "not_ready" {
		keys := make([]string, 0, len(a.MinRows))
		for k := range a.MinRows {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			n := f.Rows[k]
			if n < int64(a.MinRows[k]) {
				need(false, fmt.Sprintf("Nothing to count yet: %s.", emptyText(k)))
			}
		}
	}
	// history
	for _, af := range have {
		if af.DateMin == "" || af.DateMax == "" {
			continue
		}
		if r.From == "" || af.DateMin < r.From {
			r.From = af.DateMin
		}
		if af.DateMax > r.To {
			r.To = af.DateMax
		}
	}
	if r.From != "" {
		a0, _ := time.Parse("2006-01-02", r.From)
		b0, _ := time.Parse("2006-01-02", r.To)
		r.Days = int(b0.Sub(a0).Hours()/24) + 1
	}
	if a.MinDays > 0 && r.State != "not_ready" {
		if r.Days < a.MinDays {
			advise(false, fmt.Sprintf("Only %d days of records so far; months compare once there are %d or more.", r.Days, a.MinDays))
		} else {
			r.Items = append(r.Items, Item{OK: true, Text: fmt.Sprintf("%d days of records (%s to %s).", r.Days, r.From, r.To)})
		}
	}
	if f.Pending > 0 {
		advise(false, fmt.Sprintf("%d possible %s waiting for review; until then %s beside the totals, not in them.", f.Pending, pl(f.Pending, "duplicate", "duplicates"), pl(f.Pending, "it is", "they are")))
	}
	for _, t := range f.Advice {
		advise(false, t)
	}
	return r
}

func when(af AppFact, now time.Time) string {
	if af.Demo {
		return " (invented demo data)"
	}
	t, err := time.Parse(time.RFC3339Nano, af.LastComplete)
	if err != nil {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Hour:
		return " within the hour"
	case d < 48*time.Hour:
		return fmt.Sprintf(" %d hours ago", int(d.Hours()))
	}
	return fmt.Sprintf(" %d days ago", int(d.Hours()/24))
}

func orName(af AppFact) string {
	if af.Name != "" {
		return af.Name
	}
	return "Pocket " + strings.ToUpper(af.App[:1]) + af.App[1:]
}

func orText(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func names(apps []string, f Facts) string {
	var out []string
	for _, a := range apps {
		out = append(out, orName(f.Apps[a]))
	}
	return strings.Join(out, " and ")
}

func emptyText(table string) string {
	switch table {
	case "garage_costs":
		return "Garage has no costs"
	case "invoices_base":
		return "Invoicing has no invoices that count (sent, paid or overdue)"
	case "work_sessions":
		return "there are no work sessions in Invoicing or Pocket Time"
	case "timeline":
		return "the linked apps have no dated records"
	}
	return table + " is empty"
}

func pl(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
