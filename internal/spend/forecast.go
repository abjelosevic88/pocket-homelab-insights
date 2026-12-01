package spend

import (
	"fmt"
	"sort"
	"time"
)

// ---- the cash-flow forecast ----
//
// The method, as a person would check it by hand:
//
//  1. A forecast is made on the first day of a month (M0) from the complete
//     months before it. The window is the last WindowMonths (6) of them,
//     not counting the first month of the person's Money history (likely
//     half-logged) unless it starts on the 1st. Fewer than MinMonths (3):
//     no forecast.
//  2. For every category (top level) and direction (income, expense), take
//     its total in each window month (0 in a month with none) and use the
//     median. The month's forecast is the sum of the medians. A one-off
//     (new tyres, a bonus) moves a median far less than an average.
//  3. A subscription Money booked in the same month a year before the
//     target month, from a payee not charged at all in the window, is added
//     (a yearly subscription the medians cannot see).
//  4. The same forecast holds for M0 and the two months after it.
//
// It is always shown next to two simple baselines: last month (the last
// complete month, as it was) and the same month last year. And it is tested
// only on what Insights held at each forecast date (Backtest).

const (
	WindowMonths = 6
	MinMonths    = 3
	Horizon      = 3
)

// CategoryLine is one category's part of a forecast.
type CategoryLine struct {
	Kind     string  `json:"kind"`
	Category string  `json:"category"`
	Window   []int64 `json:"window"` // per window month, oldest first
	Median   int64   `json:"median"`
}

// YearlyLine is a yearly subscription added to a month.
type YearlyLine struct {
	Line
	From string `json:"from"` // the month a year before
}

// MonthForecast is one forecast month.
type MonthForecast struct {
	Month     string       `json:"month"`
	Income    int64        `json:"income"`
	Expense   int64        `json:"expense"`
	Net       int64        `json:"net"`
	Yearly    []YearlyLine `json:"yearly"`
	LastMonth *Totals      `json:"last_month"` // baseline 1
	LastYear  *Totals      `json:"last_year"`  // baseline 2 (nil: no data a year before)
	Actual    *Totals      `json:"actual"`     // so far (the current month) or in full
	Partial   bool         `json:"partial"`    // the month is not over
}

// Forecast is the forecast made at one date from one set of flows.
type Forecast struct {
	Available  bool            `json:"available"`
	Why        string          `json:"why,omitempty"`
	MadeOn     string          `json:"made_on"` // the first day of M0
	Window     []string        `json:"window"`
	Months     []MonthForecast `json:"months"`
	Categories []CategoryLine  `json:"categories"`
	Income     int64           `json:"income"` // per month, before yearly items
	Expense    int64           `json:"expense"`
}

// firstMonth is the first month of history that counts as complete.
func firstMonth(flows []Flow) (Month, bool) {
	first := ""
	for _, f := range flows {
		if f.Date != "" && (first == "" || f.Date < first) {
			first = f.Date
		}
	}
	if first == "" {
		return "", false
	}
	m := Month(first[:7])
	if first[8:] != "01" {
		m = m.Add(1)
	}
	return m, true
}

// Make forecasts the months M0 .. M0+Horizon-1 from the confirmed flows,
// using only complete months before M0. links turn records into links for
// the yearly items.
func Make(confirmed []Flow, m0 Month, links Links) Forecast {
	fc := Forecast{MadeOn: m0.Time().Format("2006-01-02"), Window: []string{}, Months: []MonthForecast{}, Categories: []CategoryLine{}}
	start, ok := firstMonth(confirmed)
	if !ok {
		fc.Why = "There are no Money transactions yet."
		return fc
	}
	var window []Month
	for i := WindowMonths; i >= 1; i-- {
		m := m0.Add(-i)
		if m >= start {
			window = append(window, m)
		}
	}
	for _, m := range window {
		fc.Window = append(fc.Window, string(m))
	}
	if len(window) < MinMonths {
		fc.Why = fmt.Sprintf("A forecast needs %d complete months of Money history before %s; there %s %d.", MinMonths, m0.Time().Format("January 2006"), isAre(len(window)), len(window))
		return fc
	}
	inWindow := map[Month]int{}
	for i, m := range window {
		inWindow[m] = i
	}
	type ck struct{ kind, cat string }
	cats := map[ck][]int64{}
	payees := map[string]bool{}
	for _, f := range confirmed {
		i, ok := inWindow[Month(f.Month)]
		if !ok || (f.Kind != "income" && f.Kind != "expense") {
			continue
		}
		k := ck{f.Kind, f.CategoryTop}
		if cats[k] == nil {
			cats[k] = make([]int64, len(window))
		}
		cats[k][i] += f.Home()
		payees[f.Label()] = true
	}
	keys := make([]ck, 0, len(cats))
	for k := range cats {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].kind != keys[j].kind {
			return keys[i].kind > keys[j].kind // income first
		}
		return keys[i].cat < keys[j].cat
	})
	for _, k := range keys {
		md := median(cats[k])
		fc.Categories = append(fc.Categories, CategoryLine{Kind: k.kind, Category: k.cat, Window: cats[k], Median: md})
		if k.kind == "income" {
			fc.Income += md
		} else {
			fc.Expense += md
		}
	}
	totals := monthTotals(confirmed)
	last := totals[m0.Add(-1)]
	for h := 0; h < Horizon; h++ {
		t := m0.Add(h)
		mf := MonthForecast{Month: string(t), Income: fc.Income, Expense: fc.Expense, Yearly: []YearlyLine{}}
		ago := t.Add(-12)
		for _, f := range confirmed {
			if Month(f.Month) == ago && f.Subscription && !payees[f.Label()] {
				mf.Yearly = append(mf.Yearly, YearlyLine{Line: links.LineOf(f, "a yearly subscription: booked in "+ago.Time().Format("January 2006")), From: string(ago)})
				if f.Kind == "income" {
					mf.Income += f.Home()
				} else if f.Kind == "expense" {
					mf.Expense += f.Home()
				}
			}
		}
		mf.Net = mf.Income - mf.Expense
		if last != nil {
			c := *last
			mf.LastMonth = &c
		} else {
			mf.LastMonth = &Totals{Month: string(m0.Add(-1))}
		}
		if ago >= start {
			if y := totals[ago]; y != nil {
				c := *y
				mf.LastYear = &c
			} else {
				mf.LastYear = &Totals{Month: string(ago)}
			}
		}
		fc.Months = append(fc.Months, mf)
	}
	fc.Available = true
	return fc
}

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// ---- the backtest ----

// Snapshot is one Money snapshot Insights held, with its flows (counted the
// same way as today's).
type Snapshot struct {
	ID          int64
	PublishedAt time.Time
	Confirmed   []Flow
}

// BacktestRow is one month forecast in the past and what happened.
type BacktestRow struct {
	Month       string  `json:"month"`
	Snapshot    int64   `json:"snapshot"`
	SnapshotAt  string  `json:"snapshot_at"`
	Forecast    Totals  `json:"forecast"`
	Actual      Totals  `json:"actual"`
	LastMonth   *Totals `json:"last_month"`
	LastYear    *Totals `json:"last_year"`
	ErrForecast int64   `json:"err_forecast"` // |net forecast − net actual|
	ErrLast     *int64  `json:"err_last_month"`
	ErrYear     *int64  `json:"err_last_year"`
	Skipped     string  `json:"skipped,omitempty"`
}

// Score is a method's mean absolute error over the months it could forecast.
type Score struct {
	Method string `json:"method"`
	Months int    `json:"months"`
	MAE    int64  `json:"mae"` // net, home currency minor units
	// On the months the same-month-last-year baseline could also forecast
	// (so the two compare on equal terms).
	MAEShared int64 `json:"mae_shared"`
}

// Backtest is how the forecast did on the past, made only from the
// snapshots that existed at each forecast date.
type Backtest struct {
	Available bool          `json:"available"`
	Why       string        `json:"why,omitempty"`
	FirstOn   string        `json:"first_on,omitempty"` // when the first backtest becomes possible
	Rows      []BacktestRow `json:"rows"`
	Scores    []Score       `json:"scores"`
}

// Test backtests: for each complete month T before now (newest MaxBacktest),
// the snapshot that existed on T's first day forecasts T; the actual is
// from today's data. Snapshots must be sorted by PublishedAt.
func Test(current []Flow, snaps []Snapshot, now time.Time, links Links) Backtest {
	bt := Backtest{Rows: []BacktestRow{}, Scores: []Score{}}
	if len(snaps) == 0 {
		bt.Why = "Insights holds no Money snapshot yet."
		return bt
	}
	sort.Slice(snaps, func(i, j int) bool { return snaps[i].PublishedAt.Before(snaps[j].PublishedAt) })
	actual := monthTotals(current)
	cur := monthOf(now)
	first := snaps[0].PublishedAt
	// the first month that starts after the first snapshot
	t0 := monthOf(first)
	if !t0.Time().Equal(first) {
		t0 = t0.Add(1)
	}
	if t0 >= cur {
		done := t0.Add(1).Time()
		bt.Why = fmt.Sprintf("Backtesting is not available yet. Insights first held your Money data on %s, and a backtest may only use what Insights held at the time. The first one is possible once %s is over, on %s.",
			first.Local().Format("2 January 2006"), t0.Time().Format("January 2006"), done.Format("2 January 2006"))
		bt.FirstOn = done.Format("2006-01-02")
		return bt
	}
	if lo := cur.Add(-MaxBacktest); t0 < lo {
		t0 = lo
	}
	for t := t0; t < cur; t = t.Add(1) {
		at := t.Time()
		var snap *Snapshot
		for i := range snaps {
			if !snaps[i].PublishedAt.After(at) {
				snap = &snaps[i]
			}
		}
		row := BacktestRow{Month: string(t)}
		if a := actual[t]; a != nil {
			row.Actual = *a
		} else {
			row.Actual = Totals{Month: string(t)}
		}
		if snap == nil {
			row.Skipped = "no snapshot existed on " + at.Format("2 Jan 2006")
			bt.Rows = append(bt.Rows, row)
			continue
		}
		row.Snapshot, row.SnapshotAt = snap.ID, snap.PublishedAt.UTC().Format(time.RFC3339)
		fc := Make(snap.Confirmed, t, links)
		if !fc.Available {
			row.Skipped = fc.Why
			bt.Rows = append(bt.Rows, row)
			continue
		}
		m := fc.Months[0]
		row.Forecast = Totals{Month: m.Month, Income: m.Income, Expense: m.Expense, Net: m.Net}
		row.LastMonth, row.LastYear = m.LastMonth, m.LastYear
		row.ErrForecast = abs(m.Net - row.Actual.Net)
		if m.LastMonth != nil {
			e := abs(m.LastMonth.Net - row.Actual.Net)
			row.ErrLast = &e
		}
		if m.LastYear != nil {
			e := abs(m.LastYear.Net - row.Actual.Net)
			row.ErrYear = &e
		}
		bt.Rows = append(bt.Rows, row)
	}
	var f, l, y, fs, ls []int64
	for _, r := range bt.Rows {
		if r.Skipped != "" {
			continue
		}
		f = append(f, r.ErrForecast)
		if r.ErrLast != nil {
			l = append(l, *r.ErrLast)
		}
		if r.ErrYear != nil {
			y = append(y, *r.ErrYear)
			fs = append(fs, r.ErrForecast)
			if r.ErrLast != nil {
				ls = append(ls, *r.ErrLast)
			}
		}
	}
	if len(f) == 0 {
		bt.Why = "No past month could be forecast from the snapshots Insights held at the time (see each month)."
		return bt
	}
	bt.Available = true
	bt.Scores = []Score{
		{Method: "forecast", Months: len(f), MAE: mean(f), MAEShared: mean(fs)},
		{Method: "last_month", Months: len(l), MAE: mean(l), MAEShared: mean(ls)},
		{Method: "last_year", Months: len(y), MAE: mean(y), MAEShared: mean(y)},
	}
	return bt
}

// MaxBacktest is how many past months are backtested at most.
const MaxBacktest = 24

func mean(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	var s int64
	for _, x := range v {
		s += x
	}
	n := int64(len(v))
	return (s + n/2) / n
}
