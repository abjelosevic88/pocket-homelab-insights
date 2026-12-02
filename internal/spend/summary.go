package spend

import (
	"sort"
	"strings"
)

// ---- the summary on the home page ----
//
// One month in plain numbers: what went out and came in, what is usual, and
// where the money went. "Usual" is the median of the complete months before
// (at most six; the first, half-logged month of the history does not count),
// so one odd month barely moves it.

// CatLine is one category in a month, beside its usual month.
type CatLine struct {
	Category string `json:"category"`
	Amount   int64  `json:"amount"`
	Usual    int64  `json:"usual"` // median of the same months as the month's usual; 0 when there are none
	Count    int    `json:"count"`
}

// MonthSummary is one month of money.
type MonthSummary struct {
	Month       string    `json:"month"`
	Spent       int64     `json:"spent"`
	Income      int64     `json:"income"`
	Count       int       `json:"count"`
	UsualSpent  int64     `json:"usual_spent"`
	UsualIncome int64     `json:"usual_income"`
	UsualMonths []string  `json:"usual_months"` // the months "usual" is the median of (empty = not enough history)
	Categories  []CatLine `json:"categories"`   // expenses by top-level category, largest first
}

// Summarize is the month m from the confirmed flows.
func Summarize(confirmed []Flow, m Month) MonthSummary {
	out := MonthSummary{Month: string(m), Categories: []CatLine{}, UsualMonths: []string{}}
	start, ok := firstMonth(confirmed)
	totals := monthTotals(confirmed)
	type key struct {
		m   Month
		cat string
	}
	cats := map[key]int64{}
	cnt := map[key]int{}
	for _, f := range confirmed {
		if f.Kind != "expense" || f.Month == "" {
			continue
		}
		c := strings.TrimSpace(f.CategoryTop)
		if c == "" {
			c = "No category"
		}
		k := key{Month(f.Month), c}
		cats[k] += f.Home()
		cnt[k]++
	}
	if t := totals[m]; t != nil {
		out.Spent, out.Income, out.Count = t.Expense, t.Income, t.Count
	}
	var window []Month
	if ok {
		for i := MonthWindow; i >= 1; i-- {
			if w := m.Add(-i); w >= start {
				window = append(window, w)
			}
		}
	}
	var sp, in []int64
	for _, w := range window {
		out.UsualMonths = append(out.UsualMonths, string(w))
		if t := totals[w]; t != nil {
			sp, in = append(sp, t.Expense), append(in, t.Income)
		} else {
			sp, in = append(sp, 0), append(in, 0)
		}
	}
	if len(window) > 0 {
		out.UsualSpent, out.UsualIncome = median(sp), median(in)
	}
	seen := map[string]bool{}
	for k, v := range cats {
		if k.m != m {
			continue
		}
		seen[k.cat] = true
		cl := CatLine{Category: k.cat, Amount: v, Count: cnt[k]}
		if len(window) > 0 {
			var w []int64
			for _, p := range window {
				w = append(w, cats[key{p, k.cat}])
			}
			cl.Usual = median(w)
		}
		out.Categories = append(out.Categories, cl)
	}
	sort.Slice(out.Categories, func(i, j int) bool {
		if out.Categories[i].Amount != out.Categories[j].Amount {
			return out.Categories[i].Amount > out.Categories[j].Amount
		}
		return out.Categories[i].Category < out.Categories[j].Category
	})
	return out
}
