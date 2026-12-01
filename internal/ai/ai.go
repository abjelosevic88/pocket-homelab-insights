// Package ai answers the fixed measures Pocket AI may ask Insights for,
// within the privacy tier of what each measure reads. It holds no data and
// asks nobody: the server hands it the counted records (facts) of one
// measure and the policy, and it returns the answer, or refuses.
//
// The rules:
//
//   - Only fixed measures, each with its counting rule (package measure).
//     There is no free-form query: the groupings and filters are a fixed
//     list per measure.
//   - Tier A (details): any range, every grouping of the measure, a filter
//     on one of its dimensions, and the records behind a total with a link
//     to each in its app.
//   - Tier B (approved totals only): whole, finished months; only the
//     groupings marked for Tier B; no filter, no records, no record links.
//     Every Tier B number is a sum of cells of one fixed partition (part ×
//     month × every Tier B dimension of the measure), and a cell counts
//     only when it holds at least MinGroup records and, where the records
//     have a person (payee, client, place), at least MinGroup people. A
//     smaller cell is left out of every number, totals included. So any
//     two Tier B numbers differ by whole cells that each passed the minimum:
//     never by one record or one person's value (the paired-query case).
//   - Tier C is never answered (the server never calls in with it).
package ai

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Parts of a total (see package measure).
const (
	Confirmed  = "confirmed"
	Unresolved = "unresolved"
	LeftOut    = "left_out"
)

// Modes an answer is given in.
const (
	ModeDetails = "details" // Tier A
	ModeTotals  = "totals"  // Tier B
)

// Fact is one counted record of a measure.
type Fact struct {
	Key     string            // "money:tx:12": app and its record id
	Date    string            // YYYY-MM-DD ("" only for a left-out record with no date)
	Part    string            // Confirmed | Unresolved | LeftOut
	Amount  int64             // minor units of the answer's currency
	Paid    int64             // invoices: what was paid against it
	Minutes int64             // hours, events, visits
	Who     string            // the person in the record (payee, client, place); "" when none
	Title   string            // what it is, for a Tier A record list
	URL     string            // the record in its app (Tier A only)
	Note    string            // why it waits or is left out
	Dims    map[string]string // category, payee, vehicle, kind, client, project, city, place, calendar
}

// Dim is one way a measure can be split.
type Dim struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	TierB bool   `json:"tier_b"` // part of the Tier B partition (a group, not a person)
}

// Measure is one fixed measure.
type Measure struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Doc      string   `json:"doc"`
	Rule     string   `json:"rule"`               // the counting rule (measure.Rules id)
	Apps     []string `json:"apps"`               // every one must be readable
	Optional []string `json:"optional,omitempty"` // read when linked
	Tables   []string `json:"tables"`             // the model tables it reads: its tier
	Values   []string `json:"values"`             // amount | paid | minutes | count
	Dims     []Dim    `json:"dims"`
	Who      string   `json:"who,omitempty"` // what one person is here ("payees"); "" when the records have none
	TierB    bool     `json:"tier_b"`        // may be answered with totals at Tier B
	View     string   `json:"view"`          // the Insights page with these records
	Facts    bool     `json:"-"`             // answered from facts (else by its own handler)
}

var (
	month    = Dim{"month", "Month", true}
	category = Dim{"category", "Category", true}
	payee    = Dim{"payee", "Payee", false}
	city     = Dim{"city", "City (Places visit)", false}
	place    = Dim{"place", "Place", false}
)

// Measures are every measure an AI connection may ask for.
var Measures = []Measure{
	{ID: "spend", Name: "Spending", Doc: "Money expenses in the home currency, each transaction once; transfers are not spending.", Rule: "cash_flow",
		Apps: []string{"money"}, Tables: []string{"money_flow"}, Values: []string{"amount", "count"},
		Dims: []Dim{month, category, payee, city, place}, Who: "payees", TierB: true, View: "/cash-flow", Facts: true},
	{ID: "income", Name: "Income", Doc: "Money income in the home currency, each transaction once.", Rule: "cash_flow",
		Apps: []string{"money"}, Tables: []string{"money_flow"}, Values: []string{"amount", "count"},
		Dims: []Dim{month, category, payee}, Who: "payees", TierB: true, View: "/cash-flow", Facts: true},
	{ID: "car_cost", Name: "Car costs", Doc: "Garage costs and Money car expenses; a Garage record and the Money payment it was booked as count once.", Rule: "car_cost",
		Apps: []string{"garage", "money"}, Tables: []string{"garage_costs", "money_transactions", "money_categories", "links_car"}, Values: []string{"amount", "count"},
		Dims: []Dim{month, {"vehicle", "Vehicle", true}, {"kind", "Kind (service, repair, fuel…)", true}}, TierB: true, View: "/car-costs", Facts: true},
	{ID: "hours", Name: "Hours worked", Doc: "Work sessions from Pocket Time and Invoicing, a session in both counted once.", Rule: "hours_worked",
		Apps: []string{"invoicing"}, Optional: []string{"time"}, Tables: []string{"work_sessions"}, Values: []string{"minutes", "count"},
		Dims: []Dim{month, {"client", "Client", false}, {"project", "Project", false}}, Who: "clients", TierB: true, View: "/projects", Facts: true},
	{ID: "invoiced", Name: "Invoiced and paid", Doc: "Invoices sent (net, base currency), each kept whole, and what was paid against them.", Rule: "invoiced",
		Apps: []string{"invoicing"}, Tables: []string{"invoices_base"}, Values: []string{"amount", "paid", "count"},
		Dims: []Dim{month, {"client", "Client", false}}, Who: "clients", TierB: true, View: "/projects", Facts: true},
	{ID: "events", Name: "Calendar events", Doc: "Events on the calendar and their minutes (an all-day event counts as an event, not as hours).", Rule: "",
		Apps: []string{"calendar"}, Tables: []string{"app_calendar"}, Values: []string{"count", "minutes"},
		Dims: []Dim{month, {"calendar", "Calendar", true}, {"kind", "Timed or all day", true}}, TierB: true, View: "/apps/calendar", Facts: true},
	{ID: "visits", Name: "Places visits", Doc: "Visits in Pocket Places (planned ones are left out until they happen), their time and what was spent.", Rule: "",
		Apps: []string{"places"}, Tables: []string{"app_places"}, Values: []string{"count", "minutes", "amount"},
		Dims: []Dim{month, {"kind", "Kind of place", true}, {"city", "City", true}, place}, Who: "places", TierB: true, View: "/apps/places", Facts: true},
	{ID: "forecast", Name: "Cash-flow forecast", Doc: "This month and the next two from each category's median of the last six complete months, beside last month and the same month last year, with the backtest.", Rule: "forecast",
		Apps: []string{"money"}, Tables: []string{"money_flow"}, View: "/cash-flow"},
	{ID: "unusual", Name: "Unusual spending", Doc: "Expenses far above their category's usual, rare big ones and categories that ran high, each with the rule it broke and the day around it. Single records by nature: Tier A only.", Rule: "unusual_spend",
		Apps: []string{"money"}, Optional: []string{"calendar", "places", "weather"}, Tables: []string{"money_flow", "day_context"}, View: "/spending"},
}

// ByID finds a measure.
func ByID(id string) (Measure, bool) {
	for _, m := range Measures {
		if m.ID == id {
			return m, true
		}
	}
	return Measure{}, false
}

// Dim finds one of the measure's dimensions.
func (m Measure) Dim(id string) (Dim, bool) {
	for _, d := range m.Dims {
		if d.ID == id {
			return d, true
		}
	}
	return Dim{}, false
}

// Groups are the groupings allowed in a mode.
func (m Measure) Groups(mode string) []string {
	out := []string{}
	for _, d := range m.Dims {
		if mode == ModeDetails || d.TierB {
			out = append(out, d.ID)
		}
	}
	return out
}

// partition is the fixed Tier B partition: every Tier B dimension but month
// (month is in the cell on its own).
func (m Measure) partition() []string {
	var out []string
	for _, d := range m.Dims {
		if d.TierB && d.ID != "month" {
			out = append(out, d.ID)
		}
	}
	return out
}

// Refusal is a question Insights will not answer as asked; its text says
// why and what can be asked instead.
type Refusal struct{ Msg string }

func (r *Refusal) Error() string { return r.Msg }

func refuse(format string, a ...any) error { return &Refusal{fmt.Sprintf(format, a...)} }

// IsRefusal reports whether err is a Refusal.
func IsRefusal(err error) bool {
	var r *Refusal
	return errors.As(err, &r)
}

// Query is what was asked.
type Query struct {
	From, To string // YYYY-MM or YYYY-MM-DD; empty = the last 12 finished months
	Group    string
	Filter   string // dim:value (Tier A)
	Records  bool   // list the records (Tier A)
	Limit    int    // records listed (default 20, at most 100)
}

// Policy is how the question may be answered.
type Policy struct {
	Mode     string // ModeDetails | Totals
	MinGroup int    // Totals: the smallest group (records, and people where the records have them)
	Today    time.Time
}

// Part is one part of a total.
type Part struct {
	Amount  int64  `json:"amount"`
	Paid    *int64 `json:"paid,omitempty"`
	Minutes *int64 `json:"minutes,omitempty"`
	Count   int    `json:"count"`
}

// Totals are the three parts.
type Totals struct {
	Confirmed  Part `json:"confirmed"`
	Unresolved Part `json:"unresolved"`
	LeftOut    Part `json:"left_out"`
}

// Row is one group.
type Row struct {
	Key string `json:"key"`
	Totals
}

// Range is the range an answer covers.
type Range struct {
	From string `json:"from"` // YYYY-MM-DD
	To   string `json:"to"`
	Text string `json:"text"`
	// ModeDetails only: the first and last record in it.
	FirstRecord string `json:"first_record,omitempty"`
	LastRecord  string `json:"last_record,omitempty"`
}

// Record is one record behind a Tier A total.
type Record struct {
	Key     string `json:"key"`
	Date    string `json:"date"`
	Part    string `json:"part"`
	Title   string `json:"title"`
	Amount  int64  `json:"amount,omitempty"`
	Minutes int64  `json:"minutes,omitempty"`
	URL     string `json:"url"`
	Note    string `json:"note,omitempty"`
}

// Result is an answer.
type Result struct {
	Mode    string   `json:"mode"`
	Range   Range    `json:"range"`
	Group   string   `json:"group,omitempty"`
	Filter  string   `json:"filter,omitempty"`
	Total   Totals   `json:"total"`
	Groups  []Row    `json:"groups,omitempty"`
	Records []Record `json:"records,omitempty"`
	More    int      `json:"more_records,omitempty"`
	// Totals only: some records were in groups below the minimum; they are
	// in no number of this answer.
	Suppressed string `json:"suppressed,omitempty"`
	// sets: which records each number is made of (for the tests).
	sets map[string][]string
}

// Sets returns which records each number of the answer is made of.
func (r *Result) Sets() map[string][]string { return r.sets }

// Answer answers q for measure m from its facts under policy p.
func Answer(m Measure, facts []Fact, q Query, p Policy) (*Result, error) {
	if !m.Facts {
		return nil, refuse("%s is answered by its own route", m.ID)
	}
	if p.Mode != ModeDetails && p.Mode != ModeTotals {
		return nil, refuse("not available to AI")
	}
	from, to, text, err := span(q.From, q.To, p)
	if err != nil {
		return nil, err
	}
	if q.Group != "" {
		d, ok := m.Dim(q.Group)
		if !ok {
			return nil, refuse("%s cannot be split by %s; it can be split by %s", m.ID, q.Group, strings.Join(m.Groups(ModeDetails), ", "))
		}
		if p.Mode == ModeTotals && !d.TierB {
			return nil, refuse("At Tier B, %s is given only as approved totals: it cannot be split by %s (that would show single %s). It can be split by %s.",
				m.Name, q.Group, orWord(m.Who, "records"), strings.Join(m.Groups(ModeTotals), ", "))
		}
	}
	var fdim, fval string
	if q.Filter != "" {
		if p.Mode == ModeTotals {
			return nil, refuse("At Tier B, %s takes no filter: only whole months and its fixed groups (%s), so two answers can never be subtracted to show one record.", m.Name, strings.Join(m.Groups(ModeTotals), ", "))
		}
		i := strings.Index(q.Filter, ":")
		if i <= 0 {
			return nil, refuse("filter is dim:value, e.g. category:Groceries")
		}
		fdim, fval = q.Filter[:i], strings.TrimSpace(q.Filter[i+1:])
		if _, ok := m.Dim(fdim); !ok || fdim == "month" {
			return nil, refuse("%s can be filtered by %s", m.ID, strings.Join(without(m.Groups(ModeDetails), "month"), ", "))
		}
	}
	if q.Records && p.Mode == ModeTotals {
		return nil, refuse("At Tier B, %s is given only as approved totals, never as single records. The aggregate view in Insights shows the same totals.", m.Name)
	}
	in := make([]Fact, 0, len(facts))
	for _, f := range facts {
		// a record with no date is in no range (the view lists it as left out)
		if f.Date == "" || f.Date < from || f.Date > to {
			continue
		}
		if fdim != "" && !strings.EqualFold(strings.TrimSpace(dimOf(f, fdim)), fval) {
			continue
		}
		in = append(in, f)
	}
	res := &Result{Mode: p.Mode, Range: Range{From: from, To: to, Text: text}, Group: q.Group, Filter: q.Filter, sets: map[string][]string{}}
	if p.Mode == ModeTotals {
		in = res.suppress(m, in, p.MinGroup)
	} else {
		for _, f := range in {
			if res.Range.FirstRecord == "" || f.Date < res.Range.FirstRecord {
				res.Range.FirstRecord = f.Date
			}
			if f.Date > res.Range.LastRecord {
				res.Range.LastRecord = f.Date
			}
		}
	}
	res.Total = res.add(m, "total", in)
	if q.Group != "" {
		by := map[string][]Fact{}
		for _, f := range in {
			k := dimOf(f, q.Group)
			if k == "" {
				k = "(none)"
			}
			by[k] = append(by[k], f)
		}
		for _, k := range sortKeys(by) {
			res.Groups = append(res.Groups, Row{Key: k, Totals: res.add(m, "group:"+k, by[k])})
		}
		if q.Group != "month" {
			sort.SliceStable(res.Groups, func(i, j int) bool {
				a, b := res.Groups[i].Confirmed, res.Groups[j].Confirmed
				if a.Amount != b.Amount {
					return a.Amount > b.Amount
				}
				if mi, mj := deref(a.Minutes), deref(b.Minutes); mi != mj {
					return mi > mj
				}
				return a.Count > b.Count
			})
		}
	}
	if q.Records {
		list := append([]Fact(nil), in...)
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Date != list[j].Date {
				return list[i].Date > list[j].Date
			}
			return list[i].Key < list[j].Key
		})
		limit := q.Limit
		if limit <= 0 {
			limit = 20
		}
		if limit > 100 {
			limit = 100
		}
		if len(list) > limit {
			res.More = len(list) - limit
			list = list[:limit]
		}
		for _, f := range list {
			res.Records = append(res.Records, Record{Key: f.Key, Date: f.Date, Part: f.Part, Title: f.Title, Amount: f.Amount, Minutes: f.Minutes, URL: f.URL, Note: f.Note})
		}
	}
	return res, nil
}

// suppress keeps the facts whose Tier B cell passed the minimum.
func (r *Result) suppress(m Measure, in []Fact, k int) []Fact {
	if k < 1 {
		k = 1
	}
	cells := map[string][]Fact{}
	for _, f := range in {
		cells[CellOf(m, f)] = append(cells[CellOf(m, f)], f)
	}
	var out []Fact
	dropped := false
	for _, c := range cells {
		if Passes(m, c, k) {
			out = append(out, c...)
		} else {
			dropped = true
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	if dropped {
		who := ""
		if m.Who != "" {
			who = fmt.Sprintf(" or fewer than %d different %s", k, m.Who)
		}
		r.Suppressed = fmt.Sprintf("Some records are in groups of fewer than %d records%s (by part, month and %s); they are in no number here, totals included.",
			k, who, orWord(strings.Join(m.partition(), " and "), "month"))
	}
	return out
}

// CellOf is the Tier B cell of a fact: its part, its month and every Tier B
// dimension of the measure.
func CellOf(m Measure, f Fact) string {
	parts := []string{f.Part, monthOf(f.Date)}
	for _, d := range m.partition() {
		parts = append(parts, strings.ToLower(strings.TrimSpace(dimOf(f, d))))
	}
	return strings.Join(parts, "\x1f")
}

// Passes reports whether a Tier B cell may be counted.
func Passes(m Measure, cell []Fact, k int) bool {
	if len(cell) < k {
		return false
	}
	if m.Who == "" {
		return true
	}
	people := map[string]bool{}
	for _, f := range cell {
		if w := strings.ToLower(strings.TrimSpace(f.Who)); w != "" {
			people[w] = true
		}
	}
	return len(people) >= k
}

// add sums facts into the three parts and remembers which records each is.
func (r *Result) add(m Measure, id string, facts []Fact) Totals {
	var t Totals
	has := map[string]bool{}
	for _, v := range m.Values {
		has[v] = true
	}
	for _, f := range facts {
		var p *Part
		switch f.Part {
		case Confirmed:
			p = &t.Confirmed
		case Unresolved:
			p = &t.Unresolved
		case LeftOut:
			p = &t.LeftOut
		default:
			continue
		}
		p.Count++
		if has["amount"] {
			p.Amount += f.Amount
		}
		if has["paid"] {
			if p.Paid == nil {
				p.Paid = new(int64)
			}
			*p.Paid += f.Paid
		}
		if has["minutes"] {
			if p.Minutes == nil {
				p.Minutes = new(int64)
			}
			*p.Minutes += f.Minutes
		}
		r.sets[id+"/"+f.Part] = append(r.sets[id+"/"+f.Part], f.Key)
	}
	for _, p := range []*Part{&t.Confirmed, &t.Unresolved, &t.LeftOut} {
		if has["minutes"] && p.Minutes == nil {
			p.Minutes = new(int64)
		}
		if has["paid"] && p.Paid == nil {
			p.Paid = new(int64)
		}
	}
	return t
}

// span turns from/to into the days answered, under the mode's rules.
func span(from, to string, p Policy) (string, string, string, error) {
	today := p.Today
	if today.IsZero() {
		today = time.Now()
	}
	thisMonth := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	if from == "" && to == "" {
		from, to = thisMonth.AddDate(0, -12, 0).Format("2006-01"), thisMonth.AddDate(0, -1, 0).Format("2006-01")
	}
	if from == "" {
		from = to
	}
	if to == "" {
		if p.Mode == ModeTotals {
			to = thisMonth.AddDate(0, -1, 0).Format("2006-01")
			if from > to {
				to = from
			}
		} else {
			to = today.Format("2006-01-02")
		}
	}
	f, err := day(from, false)
	if err != nil {
		return "", "", "", err
	}
	t, err := day(to, true)
	if err != nil {
		return "", "", "", err
	}
	if f > t { // asked the wrong way round
		f, _ = day(to, false)
		t, _ = day(from, true)
	}
	if p.Mode == ModeTotals {
		if !wholeMonth(f, true) || !wholeMonth(t, false) {
			return "", "", "", refuse("At Tier B only whole months can be asked for (from=YYYY-MM, to=YYYY-MM), so two answers can never be subtracted to show one day's records.")
		}
		if t >= thisMonth.Format("2006-01-02") {
			return "", "", "", refuse("At Tier B only finished months can be asked for; %s is not finished yet (the last finished month is %s).",
				thisMonth.Format("January 2006"), thisMonth.AddDate(0, -1, 0).Format("2006-01"))
		}
	}
	return f, t, rangeText(f, t), nil
}

// day reads YYYY-MM or YYYY-MM-DD; a month is its first day, or its last
// when end is set.
func day(s string, end bool) (string, error) {
	if t, err := time.Parse("2006-01", s); err == nil && len(s) == 7 {
		if end {
			return lastDay(t.Format("2006-01-02")), nil
		}
		return t.Format("2006-01-02"), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil && len(s) == 10 {
		return t.Format("2006-01-02"), nil
	}
	return "", refuse("%q is not a month (YYYY-MM) or a day (YYYY-MM-DD)", s)
}

func lastDay(d string) string {
	t, _ := time.Parse("2006-01-02", d[:8]+"01")
	return t.AddDate(0, 1, -1).Format("2006-01-02")
}

func wholeMonth(d string, start bool) bool {
	if start {
		return strings.HasSuffix(d, "-01")
	}
	return d == lastDay(d)
}

func rangeText(f, t string) string {
	ft, _ := time.Parse("2006-01-02", f)
	tt, _ := time.Parse("2006-01-02", t)
	if wholeMonth(f, true) && wholeMonth(t, false) {
		if f[:7] == t[:7] {
			return ft.Format("January 2006")
		}
		return ft.Format("January 2006") + " to " + tt.Format("January 2006")
	}
	if f == t {
		return ft.Format("2 January 2006")
	}
	return ft.Format("2 January 2006") + " to " + tt.Format("2 January 2006")
}

func monthOf(d string) string {
	if len(d) >= 7 {
		return d[:7]
	}
	return ""
}

func dimOf(f Fact, d string) string {
	if d == "month" {
		return monthOf(f.Date)
	}
	return f.Dims[d]
}

func sortKeys(m map[string][]Fact) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func orWord(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func without(list []string, s string) []string {
	var out []string
	for _, v := range list {
		if v != s {
			out = append(out, v)
		}
	}
	return out
}
