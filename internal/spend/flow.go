// Package spend is the first analyses on Money: the cash-flow forecast and
// unusual spending. Both read the money_flow model (one row per Money
// transaction, in the home currency, or why it is left out) and count the
// same way:
//
//	Confirmed   income and expenses, each transaction once
//	Unresolved  possible duplicates inside Money: two transactions of the
//	            same kind, day, amount and payee with no shared id. The
//	            later one waits beside the total until the person decides
//	            (same → counted once; separate → both count)
//	Left out    transfers between own accounts, no date, another currency
//	            with no home amount
//
// The rules are written so that a person can check them with a calculator.
package spend

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Flow is one row of the money_flow model.
type Flow struct {
	RecordID     string `json:"record_id"`
	Date         string `json:"date"`
	Month        string `json:"month"`
	Kind         string `json:"kind"` // income | expense | transfer
	Path         string `json:"path"`
	Category     string `json:"category"`
	CategoryTop  string `json:"category_top"`
	Payee        string `json:"payee"`
	Description  string `json:"description"`
	Amount       int64  `json:"amount"`
	Currency     string `json:"currency"`
	AmountHome   *int64 `json:"amount_home"`
	Subscription bool   `json:"subscription"`
	Source       string `json:"source"`
	ExternalID   string `json:"external_id"`
	Visit        string `json:"visit"`
	Place        string `json:"place"`
	City         string `json:"city"`
	VisitPath    string `json:"visit_path"`
	LeftOut      string `json:"left_out"`
}

// Home is the counted amount (0 when left out).
func (f Flow) Home() int64 {
	if f.AmountHome == nil || f.LeftOut != "" {
		return 0
	}
	return *f.AmountHome
}

// Signed is the amount with its direction: income +, expense −.
func (f Flow) Signed() int64 {
	if f.Kind == "expense" {
		return -f.Home()
	}
	return f.Home()
}

// Label is how a transaction is named in a list.
func (f Flow) Label() string {
	for _, s := range []string{f.Payee, f.Description, f.Category} {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return "Transaction"
}

// Line is one transaction in a list, with a link to it.
type Line struct {
	Key      string `json:"key"` // "money:tx:12"
	Date     string `json:"date"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Amount   int64  `json:"amount"`   // home currency, minor units
	Original int64  `json:"original"` // in its own currency
	Currency string `json:"currency"`
	URL      string `json:"url"`
	Note     string `json:"note,omitempty"`
	Place    string `json:"place,omitempty"`
	PlaceURL string `json:"place_url,omitempty"`
}

// Links make record links absolute.
type Links struct{ Money, Places string }

func (l Links) money(path string) string { return join(l.Money, path) }

func join(base, path string) string {
	if base == "" || path == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + path
}

// LineOf is a Flow as a list line.
func (l Links) LineOf(f Flow, note string) Line {
	ln := Line{Key: "money:" + f.RecordID, Date: f.Date, Kind: f.Kind, Title: f.Label(), Category: f.Category, Amount: f.Home(),
		Original: f.Amount, Currency: f.Currency, URL: l.money(f.Path), Note: note}
	if f.Place != "" {
		ln.Place = f.Place
		if f.City != "" {
			ln.Place += ", " + f.City
		}
		ln.PlaceURL = join(l.Places, f.VisitPath)
	}
	return ln
}

// Pair is a possible duplicate inside Money.
type Pair struct {
	Key     string `json:"key"` // "money:tx:1|money:tx:2"
	Date    string `json:"date"`
	Amount  int64  `json:"amount"`
	Kind    string `json:"kind"`
	First   Line   `json:"first"`  // counted
	Second  Line   `json:"second"` // waits (unless decided "separate")
	Outcome string `json:"outcome"`
	// Also is the car-cost review that asks the same question (the first was
	// booked by Garage): deciding either one decides both.
	Also string `json:"also,omitempty"`
}

// Counted is the outcome of counting: the confirmed flows, the possible
// duplicates and what is left out.
type Counted struct {
	Confirmed []Flow
	Pending   []Pair // undecided: the second is not counted
	Decided   []Pair // decided: "same" (counted once) or "separate" (both count)
	Waiting   map[string]bool
	LeftOut   []Flow
}

// Count splits the flows into confirmed, possible duplicates and left out.
// Decisions are by pair key ("money:tx:1|money:tx:2").
func Count(flows []Flow, decisions map[string]string, links Links) Counted {
	c := Counted{Waiting: map[string]bool{}}
	var ok []Flow
	for _, f := range flows {
		if f.LeftOut != "" {
			c.LeftOut = append(c.LeftOut, f)
			continue
		}
		ok = append(ok, f)
	}
	// same kind, day, amount and payee (or description), no shared id:
	// a transaction Money booked for another app (source + external id)
	// is never a duplicate of one typed by hand with the same id there.
	groups := map[string][]Flow{}
	var order []string
	for _, f := range ok {
		who := strings.ToLower(strings.TrimSpace(f.Payee))
		if who == "" {
			who = strings.ToLower(strings.TrimSpace(f.Description))
		}
		if who == "" {
			continue
		}
		k := fmt.Sprintf("%s|%s|%d|%s", f.Kind, f.Date, f.Home(), who)
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], f)
	}
	hold := map[string]bool{}
	for _, k := range order {
		g := groups[k]
		if len(g) < 2 {
			continue
		}
		sort.Slice(g, func(i, j int) bool { return txNum(g[i].RecordID) < txNum(g[j].RecordID) })
		first := g[0]
		for _, second := range g[1:] {
			if first.ExternalID != "" && first.ExternalID == second.ExternalID && first.Source == second.Source {
				continue // the same thing booked twice by an app: Money's own concern
			}
			p := Pair{Key: "money:" + first.RecordID + "|money:" + second.RecordID, Date: first.Date, Amount: first.Home(), Kind: first.Kind,
				First: links.LineOf(first, ""), Second: links.LineOf(second, "")}
			p.Outcome = decisions[p.Key]
			if p.Outcome == "" && first.Source == "garage" && first.ExternalID != "" {
				// the same question as the car-cost review of the Garage record
				// and the hand-typed payment: one answer settles both
				p.Outcome = decisions["garage:"+first.ExternalID+"|money:"+second.RecordID]
				p.Also = "garage:" + first.ExternalID + "|money:" + second.RecordID
			}
			switch p.Outcome {
			case "same", "separate":
				c.Decided = append(c.Decided, p)
				if p.Outcome == "same" {
					hold[second.RecordID] = true
				}
			default:
				p.Outcome = ""
				c.Pending = append(c.Pending, p)
				hold[second.RecordID] = true
				c.Waiting[second.RecordID] = true
			}
		}
	}
	for _, f := range ok {
		if !hold[f.RecordID] {
			c.Confirmed = append(c.Confirmed, f)
		}
	}
	return c
}

func txNum(id string) int64 {
	var n int64
	_, _ = fmt.Sscanf(strings.TrimPrefix(id, "tx:"), "%d", &n)
	return n
}

// ---- months ----

// Month is "2026-11".
type Month string

func monthOf(t time.Time) Month { return Month(t.Format("2006-01")) }

func (m Month) Time() time.Time {
	t, _ := time.ParseInLocation("2006-01", string(m), time.Local)
	return t
}

func (m Month) Add(n int) Month { return monthOf(m.Time().AddDate(0, n, 0)) }

// Totals are one month's income and expenses (home currency).
type Totals struct {
	Month   string `json:"month"`
	Income  int64  `json:"income"`
	Expense int64  `json:"expense"`
	Net     int64  `json:"net"`
	Count   int    `json:"count"`
}

// MonthTotals are each month's confirmed income and expenses.
func MonthTotals(flows []Flow) map[Month]*Totals { return monthTotals(flows) }

func monthTotals(flows []Flow) map[Month]*Totals {
	out := map[Month]*Totals{}
	for _, f := range flows {
		if f.Month == "" {
			continue
		}
		m := Month(f.Month)
		t := out[m]
		if t == nil {
			t = &Totals{Month: f.Month}
			out[m] = t
		}
		switch f.Kind {
		case "income":
			t.Income += f.Home()
		case "expense":
			t.Expense += f.Home()
		}
		t.Count++
		t.Net = t.Income - t.Expense
	}
	return out
}

func median(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]int64(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	// half a cent rounds away from zero
	sum := s[n/2-1] + s[n/2]
	if sum >= 0 {
		return (sum + 1) / 2
	}
	return (sum - 1) / 2
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
