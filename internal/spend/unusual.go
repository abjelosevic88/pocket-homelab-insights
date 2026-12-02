package spend

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ---- unusual spending ----
//
// The rules, as a person would check them by hand. Only confirmed expenses
// count (possible duplicates wait, transfers are not spending).
//
//	History      an expense is judged only when at least 3 complete months
//	             of Money history come before its month (the first,
//	             half-logged month does not count)
//	Regular      the same payee paid about the same (within 10 %) at least
//	             twice in the 365 days before: a regular payment, not unusual
//	Floor        5 % of the median monthly spending over the 6 complete
//	             months before (anything smaller is never flagged)
//	Category     the expenses of the same top-level category in the 365 days
//	             before it: at least 5 of them, median m, spread
//	             s = max(MAD, m/4) (MAD: the median distance from m).
//	             Unusual when the amount ≥ m + 4·s (so at least twice m).
//	Rare         fewer than 5 such expenses: unusual when the amount is at
//	             least the 90th percentile of every expense in those 365
//	             days (at least 20 of them).
//	Month        a category's total in a month against the median of its
//	             totals in the 6 months before (at least 3): unusual when it
//	             is at least twice that median and higher by at least the
//	             floor.
//
// Unusual is a pattern worth a look, not a mistake: each item says what it
// was compared with, and what else was going on that day (calendar, places,
// weather), so the person can tell a trip from a surprise.

const (
	FloorShare  = 5 // % of the median monthly spending
	MinHistory  = 5
	SpreadTimes = 4
	RareMin     = 20
	RarePct     = 90
	MonthWindow = 6
	MonthMin    = 3
	JudgeMin    = 3  // complete months of history before an expense's month
	RegularMin  = 2  // earlier payments to the same payee that make it regular
	RegularPct  = 10 // within this many % of the amount
)

// DayContext is one row of the day_context model.
type DayContext struct {
	Date         string   `json:"date"`
	Events       int64    `json:"events"`
	EventMinutes int64    `json:"event_minutes"`
	AllDay       string   `json:"all_day"`
	EventTitles  string   `json:"event_titles"`
	Visits       int64    `json:"visits"`
	VisitSpent   int64    `json:"visit_spent"`
	Places       string   `json:"places"`
	Away         string   `json:"away"`
	Trips        string   `json:"trips"`
	WeatherAt    string   `json:"weather_at"`
	WeatherCode  *int64   `json:"weather_code"`
	TMin         *float64 `json:"t_min"`
	TMax         *float64 `json:"t_max"`
	Precip       *float64 `json:"precip"`
	Snow         *float64 `json:"snow"`
}

// Item is one unusual expense.
type Item struct {
	Line
	Rule      string      `json:"rule"` // category | rare
	Why       string      `json:"why"`
	Median    int64       `json:"median"`
	Spread    int64       `json:"spread"`
	Threshold int64       `json:"threshold"`
	History   int         `json:"history"` // how many it was compared with
	Excess    int64       `json:"excess"`  // above the threshold
	Context   *DayContext `json:"context,omitempty"`
	Signals   []string    `json:"signals"`
	DayURL    string      `json:"day_url,omitempty"` // that day in Pocket Calendar
}

// CatMonth is a category that ran high in a month.
type CatMonth struct {
	Month    string  `json:"month"`
	Category string  `json:"category"`
	Total    int64   `json:"total"`
	Median   int64   `json:"median"`
	Window   []int64 `json:"window"`
	Excess   int64   `json:"excess"`
	Partial  bool    `json:"partial"`
	Count    int     `json:"count"`
	Why      string  `json:"why"`
}

// Unusual is the unusual-spending view.
type Unusual struct {
	From       string     `json:"from"`
	To         string     `json:"to"`
	Spent      int64      `json:"spent"` // confirmed expenses in the range
	Count      int        `json:"count"`
	Unresolved int64      `json:"unresolved"`
	Pending    []Pair     `json:"pending"`
	Decided    []Pair     `json:"decided"`
	LeftOut    []Line     `json:"left_out"`
	Items      []Item     `json:"items"`
	Months     []CatMonth `json:"months"`
	Floor      int64      `json:"floor"`
	TooEarly   int        `json:"too_early"` // expenses in the range with too little history before them
	Regular    int        `json:"regular"`   // expenses not flagged because they are regular payments
	Skipped    int        `json:"skipped"`   // expenses not judged because the person said their category or payee is never unusual
	Context    struct {
		Calendar bool `json:"calendar"`
		Places   bool `json:"places"`
		Weather  bool `json:"weather"`
		Travel   bool `json:"travel"`
	} `json:"context"`
}

// Skip is what the person said is never unusual: whole categories (a
// catch-all, business costs, taxes) and payees (rent to a landlord, money to
// a family member). Compared without case and surrounding spaces.
type Skip struct {
	Categories []string
	Payees     []string
}

func hasFold(list []string, v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), v) {
			return true
		}
	}
	return false
}

// Category says whether a category (top-level or full) is never judged.
func (s Skip) Category(top, full string) bool {
	return hasFold(s.Categories, top) || hasFold(s.Categories, full)
}

// Payee says whether a payee (or, with none, the description) is never judged.
func (s Skip) Payee(label string) bool { return hasFold(s.Payees, label) }

// Find runs the rules over the range [from, to] ("" = open). days is the
// day_context by date; now is today; skip (at most one) is what the person
// said is never unusual.
func Find(c Counted, from, to string, days map[string]DayContext, now time.Time, links Links, skips ...Skip) Unusual {
	var skip Skip
	if len(skips) > 0 {
		skip = skips[0]
	}
	u := Unusual{From: from, To: to, Pending: []Pair{}, Decided: []Pair{}, LeftOut: []Line{}, Items: []Item{}, Months: []CatMonth{}}
	in := func(d string) bool { return d != "" && (from == "" || d >= from) && (to == "" || d <= to) }
	var exp []Flow
	for _, f := range c.Confirmed {
		if f.Kind == "expense" {
			exp = append(exp, f)
		}
	}
	sort.Slice(exp, func(i, j int) bool {
		if exp[i].Date != exp[j].Date {
			return exp[i].Date < exp[j].Date
		}
		return txNum(exp[i].RecordID) < txNum(exp[j].RecordID)
	})
	for _, f := range exp {
		if in(f.Date) {
			u.Spent += f.Home()
			u.Count++
		}
	}
	for _, p := range c.Pending {
		if p.Kind == "expense" && in(p.Date) {
			u.Pending = append(u.Pending, p)
			u.Unresolved += p.Amount
		}
	}
	for _, p := range c.Decided {
		if p.Kind == "expense" && in(p.Date) {
			u.Decided = append(u.Decided, p)
		}
	}
	for _, f := range c.LeftOut {
		if f.Kind == "expense" && (f.Date == "" || in(f.Date)) {
			u.LeftOut = append(u.LeftOut, links.LineOf(f, f.LeftOut))
		}
	}
	monthly := map[Month]int64{}
	for _, f := range exp {
		monthly[Month(f.Month)] += f.Home()
	}
	start, _ := firstMonth(exp)
	floorFor := func(m Month) int64 {
		var v []int64
		for i := MonthWindow; i >= 1; i-- {
			if w := m.Add(-i); w >= start {
				v = append(v, monthly[w])
			}
		}
		return median(v) * FloorShare / 100
	}
	if to != "" {
		u.Floor = floorFor(Month(to[:7]))
	} else {
		u.Floor = floorFor(monthOf(now))
	}

	judgeable := func(m Month) bool {
		n := 0
		for i := MonthWindow; i >= 1; i-- {
			if m.Add(-i) >= start {
				n++
			}
		}
		return n >= JudgeMin
	}
	// transactions
	for i, f := range exp {
		if !in(f.Date) {
			continue
		}
		if skip.Category(f.CategoryTop, f.Category) || skip.Payee(f.Label()) {
			u.Skipped++
			continue
		}
		if !judgeable(Month(f.Month)) {
			u.TooEarly++
			continue
		}
		day, _ := time.ParseInLocation("2006-01-02", f.Date, time.Local)
		lo := day.AddDate(-1, 0, 0).Format("2006-01-02")
		var same, all []int64
		regular := 0
		amt := f.Home()
		who := strings.ToLower(f.Label())
		for _, g := range exp[:i] {
			if g.Date < lo || g.Date >= f.Date {
				continue
			}
			all = append(all, g.Home())
			if g.CategoryTop == f.CategoryTop {
				same = append(same, g.Home())
			}
			if strings.ToLower(g.Label()) == who && abs(g.Home()-amt)*100 <= amt*RegularPct {
				regular++
			}
		}
		if regular >= RegularMin {
			u.Regular++
			continue
		}
		floor := floorFor(Month(f.Month))
		if amt < floor || amt <= 0 {
			continue
		}
		it := Item{Line: links.LineOf(f, ""), History: len(same), Signals: []string{}}
		switch {
		case len(same) >= MinHistory:
			m := median(same)
			dev := make([]int64, len(same))
			for k, x := range same {
				dev[k] = abs(x - m)
			}
			mad := median(dev)
			s := max(mad, (m+2)/4)
			th := m + SpreadTimes*s
			if amt < th {
				continue
			}
			it.Rule, it.Median, it.Spread, it.Threshold, it.Excess = "category", m, s, th, amt-th
			it.Why = fmt.Sprintf("A payment in %s is usually about %s (the middle of your %d %s payments in the year before). Only payments above %s are flagged.",
				f.CategoryTop, money(m), len(same), f.CategoryTop, money(th))
		case len(all) >= RareMin:
			p := percentile(all, RarePct)
			if amt < p {
				continue
			}
			it.Rule, it.Threshold, it.Excess = "rare", p, amt-p
			it.Why = fmt.Sprintf("You rarely pay for %s (%d %s in the year before), and this is bigger than 9 in 10 of all your payments that year (above %s).",
				f.CategoryTop, len(same), plural(len(same), "time", "times"), money(p))
		default:
			continue
		}
		if dc, ok := days[f.Date]; ok {
			d := dc
			it.Context = &d
		}
		it.Signals = signals(f, days)
		u.Items = append(u.Items, it)
	}
	sort.SliceStable(u.Items, func(i, j int) bool { return u.Items[i].Date > u.Items[j].Date })

	// category months
	type cm struct {
		m   Month
		cat string
	}
	tot := map[cm]int64{}
	cnt := map[cm]int{}
	cats := map[string]bool{}
	for _, f := range exp {
		k := cm{Month(f.Month), f.CategoryTop}
		tot[k] += f.Home()
		cnt[k]++
		cats[f.CategoryTop] = true
	}
	cur := monthOf(now)
	for k, v := range tot {
		mStart := k.m.Time().Format("2006-01-02")
		mEnd := k.m.Add(1).Time().AddDate(0, 0, -1).Format("2006-01-02")
		if (from != "" && mEnd < from) || (to != "" && mStart > to) {
			continue
		}
		var w []int64
		for i := MonthWindow; i >= 1; i-- {
			if p := k.m.Add(-i); p >= start {
				w = append(w, tot[cm{p, k.cat}])
			}
		}
		if len(w) < MonthMin || !judgeable(k.m) || skip.Category(k.cat, "") {
			continue
		}
		md := median(w)
		floor := floorFor(k.m)
		if v < 2*md || v-md < floor || v-md <= 0 {
			continue
		}
		c := CatMonth{Month: string(k.m), Category: k.cat, Total: v, Median: md, Window: w, Excess: v - md, Partial: k.m >= cur, Count: cnt[k]}
		if md == 0 {
			c.Why = fmt.Sprintf("Nothing in %s in the %d months before; %s this month.", k.cat, len(w), money(v))
		} else {
			c.Why = fmt.Sprintf("%s this month, where %s is usual (the middle of the %d months before): %s more.", money(v), money(md), len(w), money(v-md))
		}
		u.Months = append(u.Months, c)
	}
	sort.Slice(u.Months, func(i, j int) bool {
		if u.Months[i].Month != u.Months[j].Month {
			return u.Months[i].Month > u.Months[j].Month
		}
		return u.Months[i].Excess > u.Months[j].Excess
	})
	return u
}

// signals are the context of one expense in short sentences.
func signals(f Flow, days map[string]DayContext) []string {
	out := []string{}
	if f.Place != "" {
		s := "Paid at " + f.Place
		if f.City != "" {
			s += ", " + f.City
		}
		out = append(out, s+" (a Places visit with the same id)")
	}
	d, ok := days[f.Date]
	if !ok {
		return out
	}
	if d.AllDay != "" {
		out = append(out, "All day: "+short(d.AllDay))
	}
	if d.Trips != "" {
		out = append(out, "Trip: "+short(d.Trips))
	}
	if d.Away != "" {
		out = append(out, "Away from home: "+short(d.Away))
	}
	if d.Events > 0 {
		out = append(out, fmt.Sprintf("%d %s on the calendar: %s", d.Events, plural(int(d.Events), "event", "events"), short(d.EventTitles)))
	}
	if d.Visits > 0 && f.Place == "" {
		out = append(out, fmt.Sprintf("Visited %s", short(d.Places)))
	}
	if w := weatherText(d); w != "" {
		out = append(out, w)
	}
	return out
}

func weatherText(d DayContext) string {
	if d.TMax == nil && d.Precip == nil {
		return ""
	}
	var parts []string
	if d.TMin != nil && d.TMax != nil {
		parts = append(parts, fmt.Sprintf("%.0f–%.0f °C", *d.TMin, *d.TMax))
	}
	if d.Snow != nil && *d.Snow >= 1 {
		parts = append(parts, fmt.Sprintf("%.0f cm snow", *d.Snow))
	} else if d.Precip != nil && *d.Precip >= 1 {
		parts = append(parts, fmt.Sprintf("%.0f mm rain", *d.Precip))
	} else if d.Precip != nil {
		parts = append(parts, "dry")
	}
	at := d.WeatherAt
	if at == "" {
		at = "home"
	}
	return "Weather in " + at + ": " + strings.Join(parts, ", ")
}

func short(s string) string {
	parts := strings.Split(s, " · ")
	if len(parts) > 3 {
		return strings.Join(parts[:3], " · ") + fmt.Sprintf(" and %d more", len(parts)-3)
	}
	return s
}

// percentile by the nearest-rank method (the value at rank ⌈p/100·n⌉).
func percentile(v []int64, p int) int64 {
	s := append([]int64(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	rank := (p*len(s) + 99) / 100
	if rank < 1 {
		rank = 1
	}
	return s[rank-1]
}

// money writes minor units as 1,234.56 (the view adds the currency).
func money(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	whole, cents := v/100, v%100
	s := fmt.Sprint(whole)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		s = "−" + s
	}
	return fmt.Sprintf("%s.%02d", s, cents)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
