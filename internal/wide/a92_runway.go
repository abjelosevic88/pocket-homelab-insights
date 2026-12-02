package wide

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"sort"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.2 Money: how long the money lasts. The result is the weekly cash-flow
// history (income less spending, every whole week); the simulator on the
// runway page replays real past weeks in random order, many times, from a
// balance the person enters (Money's export has no balances).

// RunwayMinWeeks is the fewest whole weeks the simulator replays.
const (
	RunwayMinWeeks  = 8
	RunwayMaxWeeks  = 52 // the newest ones, when there are more
	RunwayBlock     = 4  // weeks replayed together, so a month's rent and pay stay in step
	runwaySeedLimit = 1<<53 - 1
)

func init() {
	Register(&Analysis{
		ID: "runway", Name: "How long the money lasts", Area: "9.2",
		Doc:      "Your real past weeks, replayed in random order many times, starting from the balance you enter: how your balance might move over the next months and how often it would drop below zero. A simulation of past weeks, not a prediction.",
		Method:   "One row per whole week (Monday to Sunday) from your first to your newest Money transaction: income less spending, in Money's home currency (other currencies count with their home amount). Transfers between your own accounts are not counted. A week with no transactions counts as zero; the first and last weeks count only when whole. The simulator takes the newest 52 whole weeks (at least 8) and replays them in runs of four weeks in a row, picked at random, 2000 times. Your changes (a monthly amount more or less, income up or down) are added to every replayed week. The same inputs always give the same result (the seed is shown).",
		Caveat:   "A simulation of your past weeks, not a prediction: it assumes the next months look like a random mix of the last year.",
		Apps:     []string{"money"},
		Optional: []string{},
		MinRows:  map[string]int{"an_runway": RunwayMinWeeks},
		Page:     "/analyses/runway",
		Steps: []model.Step{{
			Name: "money_weeks", Layer: "joined",
			Doc:   "One row per week from the first to the newest Money transaction: income, spending and their difference in the home currency (money_flow counted rows), and whether the week is whole.",
			Reads: []string{"money_flow"},
			SQL: `WITH f AS (
  SELECT CAST(date AS DATE) AS d, kind, amount_home FROM money_flow WHERE left_out = '' AND kind IN ('income', 'expense')
), span AS (SELECT min(d) AS first, max(d) AS last FROM f),
weeks AS (
  SELECT CAST(unnest(generate_series(CAST(date_trunc('week', first) AS TIMESTAMP), CAST(last AS TIMESTAMP), INTERVAL 7 DAY)) AS DATE) AS week
  FROM span WHERE first IS NOT NULL
), per AS (
  SELECT CAST(date_trunc('week', d) AS DATE) AS week,
    CAST(coalesce(sum(amount_home) FILTER (WHERE kind = 'income'), 0) AS BIGINT) AS income,
    CAST(coalesce(sum(amount_home) FILTER (WHERE kind = 'expense'), 0) AS BIGINT) AS spent,
    count(*) AS payments
  FROM f GROUP BY 1
)
SELECT strftime(w.week, '%Y-%m-%d') AS week, strftime(w.week + 6, '%Y-%m-%d') AS week_end,
  coalesce(p.income, 0) AS income, coalesce(p.spent, 0) AS spent, coalesce(p.income, 0) - coalesce(p.spent, 0) AS net,
  coalesce(p.payments, 0) AS payments,
  w.week >= (SELECT first FROM span) AND w.week + 6 <= (SELECT last FROM span) AS whole
FROM weeks w LEFT JOIN per p ON p.week = w.week`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "week", Doc: "one row per week"},
				{Kind: model.Minor, Col: "net", Doc: "weekly amounts are whole minor units"},
				{Kind: model.NonNeg, Col: "income", Doc: "income is never negative"},
				{Kind: model.NonNeg, Col: "spent", Doc: "spending is never negative"},
			},
		}, {
			Name: "an_runway", Doc: "Whole weeks of income and spending, for the runway simulator.",
			Reads: []string{"money_weeks"},
			SQL: `SELECT 'weeks' AS section, week AS title, week, week_end, income, spent, net, payments, CAST(NULL AS VARCHAR) AS currency
FROM money_weeks WHERE whole`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "week", Doc: "one row per week"},
				{Kind: model.Minor, Col: "net", Doc: "weekly amounts are whole minor units"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Week of", Kind: Date},
			{Key: "income", Label: "In", Kind: Money},
			{Key: "spent", Label: "Out", Kind: Money},
			{Key: "net", Label: "Left", Kind: Money},
			{Key: "payments", Label: "Payments", Kind: Int},
		},
		Sections: []Section{{Key: "weeks", Title: "Whole weeks", Doc: "The weeks the simulator replays (the newest 52)."}},
		Tiles: []Tile{
			{Label: "Whole weeks", Agg: "count", Kind: Int},
			{Label: "Average week", Agg: "avg", Col: "net", Kind: Money},
			{Label: "Worst week", Agg: "min", Col: "net", Kind: Money},
			{Label: "Best week", Agg: "max", Col: "net", Kind: Money},
		},
		Charts: []Chart{{Kind: "bars", Title: "Left over each week", X: "week", Y: "net", YKind: Money, Top: 52}},
		Sort:   "week",
		Limit:  1000,
		Output: true,
	})
}

// RunwayWeek is one whole week of the history.
type RunwayWeek struct {
	Week   string
	Income int64
	Spent  int64
}

// RunwayInput is what the person asks the simulator.
type RunwayInput struct {
	Balance      int64   // today's balance, minor units
	ExtraMonthly int64   // added each month (negative: spent), minor units
	IncomeChange float64 // percent: income up (+) or down (−)
	Months       int
	Runs         int
	Seed         int64 // 0: worked out from the inputs
}

// RunwayMonth is the balance at the end of one simulated month.
type RunwayMonth struct {
	Month int   `json:"month"`
	P10   int64 `json:"p10"`
	P50   int64 `json:"p50"`
	P90   int64 `json:"p90"`
}

// RunwayResult is one simulation.
type RunwayResult struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
	// the weeks it replayed
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	Weeks int    `json:"weeks"`
	Block int    `json:"block_weeks"`
	// what was asked
	Balance      int64   `json:"balance"`
	ExtraMonthly int64   `json:"extra_monthly"`
	IncomeChange float64 `json:"income_change"`
	Runs         int     `json:"runs"`
	Seed         int64   `json:"seed"`
	// what came out
	Months []RunwayMonth `json:"months"`
	// BelowZero: the share of runs whose balance dropped below zero at the
	// end of some week within the horizon.
	BelowZero     float64 `json:"below_zero"`
	BelowZeroRuns int     `json:"below_zero_runs"`
	// FirstBelow: the median month of the first drop, among those runs (0: none).
	FirstBelow int `json:"first_below_month"`
	// MedianWeek: the middle week of the history (after the changes).
	MedianWeek int64 `json:"median_week"`
}

// RunwaySeed is the seed the inputs give: the same inputs and weeks, the
// same result.
func RunwaySeed(in RunwayInput, from, to string, n int) int64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "runway|%d|%d|%.4f|%d|%d|%s|%s|%d", in.Balance, in.ExtraMonthly, in.IncomeChange, in.Months, in.Runs, from, to, n)
	s := int64(h.Sum64() & runwaySeedLimit)
	if s == 0 {
		s = 1
	}
	return s
}

// SimulateRunway replays whole past weeks (sorted oldest first) in blocks
// of RunwayBlock weeks in a row, picked at random with wrap-around (a
// circular block bootstrap), in.Runs times over in.Months months.
func SimulateRunway(weeks []RunwayWeek, in RunwayInput) RunwayResult {
	if in.Months <= 0 {
		in.Months = 12
	}
	if in.Runs <= 0 {
		in.Runs = 2000
	}
	res := RunwayResult{Balance: in.Balance, ExtraMonthly: in.ExtraMonthly, IncomeChange: in.IncomeChange, Runs: in.Runs, Block: RunwayBlock, Months: []RunwayMonth{}}
	ws := append([]RunwayWeek(nil), weeks...)
	sort.Slice(ws, func(i, j int) bool { return ws[i].Week < ws[j].Week })
	if len(ws) > RunwayMaxWeeks {
		ws = ws[len(ws)-RunwayMaxWeeks:]
	}
	res.Weeks = len(ws)
	if len(ws) > 0 {
		res.From, res.To = ws[0].Week, ws[len(ws)-1].Week
	}
	if len(ws) < RunwayMinWeeks {
		res.Reason = fmt.Sprintf("Only %d whole weeks of Money transactions so far; the simulator needs at least %d.", len(ws), RunwayMinWeeks)
		return res
	}
	if in.IncomeChange < -100 {
		in.IncomeChange = -100
	}
	res.Seed = in.Seed
	if res.Seed == 0 {
		res.Seed = RunwaySeed(in, res.From, res.To, len(ws))
	}
	res.OK = true
	// each week's amount after the person's changes
	perWeek := float64(in.ExtraMonthly) * 12 / 52
	nets := make([]float64, len(ws))
	for i, w := range ws {
		nets[i] = float64(w.Income)*(1+in.IncomeChange/100) - float64(w.Spent) + perWeek
	}
	sorted := append([]float64(nil), nets...)
	sort.Float64s(sorted)
	res.MedianWeek = int64(math.Round(quantile(sorted, 0.5)))
	// month m ends after round(m·52/12) weeks
	ends := make([]int, in.Months)
	for m := range ends {
		ends[m] = int(math.Round(float64(m+1) * 52 / 12))
	}
	horizon := ends[len(ends)-1]
	rng := rand.New(rand.NewPCG(uint64(res.Seed), 0x9e3779b97f4a7c15))
	atMonth := make([][]float64, in.Months)
	for m := range atMonth {
		atMonth[m] = make([]float64, in.Runs)
	}
	var firsts []int
	n := len(nets)
	for r := 0; r < in.Runs; r++ {
		bal := float64(in.Balance)
		below := false
		m, start, k := 0, 0, RunwayBlock
		for w := 1; w <= horizon; w++ {
			if k == RunwayBlock {
				start, k = rng.IntN(n), 0
			}
			bal += nets[(start+k)%n]
			k++
			if bal < 0 && !below {
				below = true
				firsts = append(firsts, monthOfWeek(ends, w))
			}
			for m < len(ends) && ends[m] == w {
				atMonth[m][r] = bal
				m++
			}
		}
		if below {
			res.BelowZeroRuns++
		}
	}
	for m, vals := range atMonth {
		sort.Float64s(vals)
		res.Months = append(res.Months, RunwayMonth{Month: m + 1,
			P10: int64(math.Round(quantile(vals, 0.1))), P50: int64(math.Round(quantile(vals, 0.5))), P90: int64(math.Round(quantile(vals, 0.9)))})
	}
	res.BelowZero = float64(res.BelowZeroRuns) / float64(in.Runs)
	if len(firsts) > 0 {
		sort.Ints(firsts)
		res.FirstBelow = firsts[len(firsts)/2]
	}
	return res
}

func monthOfWeek(ends []int, w int) int {
	for m, e := range ends {
		if w <= e {
			return m + 1
		}
	}
	return len(ends)
}

// quantile of sorted values (linear between the two nearest).
func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	p := q * float64(len(sorted)-1)
	lo := int(math.Floor(p))
	hi := int(math.Ceil(p))
	return sorted[lo] + (sorted[hi]-sorted[lo])*(p-float64(lo))
}
