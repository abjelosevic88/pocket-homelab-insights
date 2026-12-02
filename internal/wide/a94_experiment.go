package wide

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// 9.4 Behaviour: the self-experiment runner. The person says what they
// changed, the outcome (a daily feature) and when; the comparison is made
// at request time over the daily step of their current model run.

// Experiment modes.
const (
	ExpRange     = "range"     // every day from Start to End
	ExpAlternate = "alternate" // Start, Start+2, … up to End; the days between are the baseline
)

// Experiment is one experiment the person set up.
type Experiment struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Change    string `json:"change"`
	Outcome   string `json:"outcome"`
	Mode      string `json:"mode"`
	Start     string `json:"start"`
	End       string `json:"end"`
	BaseStart string `json:"baseline_start"`
	BaseEnd   string `json:"baseline_end"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// Minimum days on each side.
const (
	ExpMinDays     = 7
	ExpMinTypeDays = 4
	expPerms       = 5000
)

// ExpCompare is the outcome on experiment days against baseline days,
// over all days ("" type) or one type of day.
type ExpCompare struct {
	Type     string   `json:"type"`
	Label    string   `json:"label"`
	NExp     int      `json:"n_exp"`
	NBase    int      `json:"n_base"`
	MeanExp  *float64 `json:"mean_exp"`
	MeanBase *float64 `json:"mean_base"`
	Diff     *float64 `json:"diff"`
	Effect   *float64 `json:"effect"` // Cohen's d
	P        *float64 `json:"p"`      // permutation test, two-sided
	Enough   bool     `json:"enough"`
	Say      string   `json:"say"`
}

// ExpResult is an experiment's outcome.
type ExpResult struct {
	Outcome  DayFeature   `json:"outcome"`
	ExpFrom  string       `json:"exp_from"`
	ExpTo    string       `json:"exp_to"`
	BaseFrom string       `json:"base_from"`
	BaseTo   string       `json:"base_to"`
	Overall  ExpCompare   `json:"overall"`
	ByType   []ExpCompare `json:"by_type"`
}

const day = 24 * time.Hour

// CheckExperiment says what is wrong with an experiment ("" when nothing).
func CheckExperiment(e Experiment) string {
	if e.Name == "" || len(e.Name) > 200 || len(e.Change) > 2000 {
		return "a name (up to 200 characters) is needed; what you change up to 2,000"
	}
	if _, ok := DayFeatureByKey(e.Outcome); !ok {
		return "the outcome must be one of the daily features"
	}
	if e.Mode != ExpRange && e.Mode != ExpAlternate {
		return "the days are either a range or every other day"
	}
	s, err1 := time.Parse("2006-01-02", e.Start)
	t, err2 := time.Parse("2006-01-02", e.End)
	if err1 != nil || err2 != nil || t.Before(s) {
		return "a start and an end date (YYYY-MM-DD), the end not before the start"
	}
	if t.Sub(s) > 3*366*day {
		return "an experiment runs three years at most"
	}
	if (e.BaseStart == "") != (e.BaseEnd == "") {
		return "a baseline needs both a start and an end date, or neither"
	}
	if e.BaseStart != "" {
		bs, err1 := time.Parse("2006-01-02", e.BaseStart)
		be, err2 := time.Parse("2006-01-02", e.BaseEnd)
		if err1 != nil || err2 != nil || be.Before(bs) {
			return "the baseline's start and end dates (YYYY-MM-DD), the end not before the start"
		}
		if e.Mode == ExpRange && !(be.Before(s) || bs.After(t)) {
			return "the baseline must not overlap the experiment's days"
		}
	}
	return ""
}

// EvalExperiment compares the outcome on the experiment's days with the
// baseline days, overall and per type of day. dates and vals are the
// daily step's rows; a day's type is ClassifyDay over the apps have
// allows, without the outcome itself (a type made from the outcome would
// split it by its own value).
func EvalExperiment(e Experiment, dates []string, vals []map[string]float64, have func(app string) bool) ExpResult {
	f, _ := DayFeatureByKey(e.Outcome)
	res := ExpResult{Outcome: f}
	s, _ := time.Parse("2006-01-02", e.Start)
	t, _ := time.Parse("2006-01-02", e.End)
	var bs, be time.Time
	if e.BaseStart != "" {
		bs, _ = time.Parse("2006-01-02", e.BaseStart)
		be, _ = time.Parse("2006-01-02", e.BaseEnd)
	} else if e.Mode == ExpRange {
		n := int(t.Sub(s)/day) + 1
		n = min(max(n, 14), 90)
		bs, be = s.AddDate(0, 0, -n), s.AddDate(0, 0, -1)
	} else {
		bs, be = s, t
	}
	res.ExpFrom, res.ExpTo = e.Start, e.End
	res.BaseFrom, res.BaseTo = bs.Format("2006-01-02"), be.Format("2006-01-02")
	type obs struct {
		v   float64
		typ string
	}
	var ex, base []obs
	for i, ds := range dates {
		d, err := time.Parse("2006-01-02", ds)
		if err != nil {
			continue
		}
		x, ok := vals[i][e.Outcome]
		if !ok || math.IsNaN(x) {
			continue
		}
		inExp := !d.Before(s) && !d.After(t)
		if e.Mode == ExpAlternate && inExp && int(d.Sub(s)/day)%2 == 1 {
			inExp = false
		}
		inBase := !inExp && !d.Before(bs) && !d.After(be)
		if !inExp && !inBase {
			continue
		}
		v := make(map[string]float64, len(vals[i]))
		for k, x := range vals[i] {
			if k != e.Outcome {
				v[k] = x
			}
		}
		typ, _ := ClassifyDay(v, have)
		if inExp {
			ex = append(ex, obs{x, typ})
		} else {
			base = append(base, obs{x, typ})
		}
	}
	pick := func(list []obs, typ string) []float64 {
		var out []float64
		for _, o := range list {
			if typ == "" || o.typ == typ {
				out = append(out, o.v)
			}
		}
		return out
	}
	res.Overall = compare("", pick(ex, ""), pick(base, ""), ExpMinDays, f)
	for _, typ := range DayTypes {
		a, b := pick(ex, typ), pick(base, typ)
		if len(a) == 0 && len(b) == 0 {
			continue
		}
		res.ByType = append(res.ByType, compare(typ, a, b, ExpMinTypeDays, f))
	}
	return res
}

func fp(x float64) *float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil
	}
	return &x
}

func compare(typ string, a, b []float64, need int, f DayFeature) ExpCompare {
	c := ExpCompare{Type: typ, Label: DayTypeLabel(typ), NExp: len(a), NBase: len(b)}
	if len(a) > 0 {
		c.MeanExp = fp(mean(a))
	}
	if len(b) > 0 {
		c.MeanBase = fp(mean(b))
	}
	days, where := "days", "over all days"
	if typ != "" {
		days = strings.ToLower(DayTypeLabel(typ)) + " days"
		if typ == DayWork {
			days = "work days"
		}
		where = "on " + days
	}
	if len(a) < need || len(b) < need {
		c.Say = fmt.Sprintf("Too few %s: %d with the change and %d without have %s; at least %d each are needed.", days, len(a), len(b), f.Label, need)
		return c
	}
	c.Enough = true
	c.Diff = fp(mean(a) - mean(b))
	c.Effect = fp(cohenD(a, b))
	p := permP(a, b, expPerms)
	c.P = fp(p)
	size := "no clear difference"
	if c.Effect != nil {
		switch d := math.Abs(*c.Effect); {
		case d >= 0.8:
			size = "a large difference"
		case d >= 0.5:
			size = "a medium difference"
		case d >= 0.2:
			size = "a small difference"
		}
	}
	chance := "could well be chance"
	if p < 0.05 {
		chance = "unlikely to be chance alone"
	}
	c.Say = fmt.Sprintf("%s %s: %s with the change against %s without (%s; shuffling the days gives a gap this large %s of the time, so it %s).",
		f.Label, where, num1(mean(a)), num1(mean(b)), size, pctSay(p), chance)
	return c
}

func num1(x float64) string {
	if math.Abs(x) >= 100 {
		return whole(x)
	}
	return fmt.Sprintf("%.1f", x)
}

func pctSay(p float64) string {
	if p < 0.001 {
		return "under 0.1 %"
	}
	if p < 0.01 {
		return fmt.Sprintf("%.1f %%", p*100)
	}
	return fmt.Sprintf("%.0f %%", p*100)
}
