package wide

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.4 Behaviour: time-lagged correlations between the daily features of
// different apps. Patterns worth testing, never causes.

const (
	patMinDays = 60   // days two features must share
	patMaxLag  = 3    // days later
	patQ       = 0.05 // Benjamini–Hochberg false discovery rate
	patMinR    = 0.1  // weaker ones are not shown even when they pass
)

// patSay is how a feature reads in a sentence.
var patSay = map[string]string{
	"spent": "spending", "work_time": "work (Time)", "work_invoicing": "work (Invoicing)", "meetings": "meetings",
	"busy_min": "time in meetings", "with_people": "one-off events with others", "away_min": "time away from home",
	"out_of_town_min": "time out of town", "distance_km": "distance moved", "on_trip": "trip days", "place_visits": "Places visits",
	"steps": "steps", "sleep_min": "sleep", "workout_min": "workouts", "habits_done": "habits done", "mood": "mood",
	"music_min": "music", "podcast_min": "podcasts", "audiobook_min": "audiobooks", "reading_min": "reading",
	"notes_written": "notes written", "tasks_done": "tasks done", "photos": "photos", "mail_sent": "mail sent",
	"mail_received": "mail received", "outing_min": "outings", "outing_people": "outing companions",
}

// patCount: features counted in things (fewer, not less).
var patCount = map[string]bool{"meetings": true, "with_people": true, "on_trip": true, "place_visits": true, "steps": true, "habits_done": true,
	"notes_written": true, "tasks_done": true, "photos": true, "outing_people": true}

// patGroup: features that measure the same thing in two apps are never
// paired.
var patGroup = map[string]string{"work_time": "work", "work_invoicing": "work"}

var patWhen = []string{"the same day", "the next day", "2 days later", "3 days later"}

type patSeries struct {
	f     DayFeature
	resid []float64 // by day number from the first day; NaN where unknown
	n     int
}

type patTest struct {
	a, b  int
	lag   int
	r, p  float64
	n     int
	q     float64
	label string
}

func buildPatterns(ctx context.Context, conn *sql.Conn) error {
	dates, vals, err := dailyRows(ctx, conn)
	if err != nil {
		return err
	}
	cols := []Col{{"section", "VARCHAR"}, {"pos", "BIGINT"}, {"title", "VARCHAR"}, {"a", "VARCHAR"}, {"a_key", "VARCHAR"}, {"a_app", "VARCHAR"},
		{"b", "VARCHAR"}, {"b_key", "VARCHAR"}, {"b_app", "VARCHAR"}, {"lag", "BIGINT"}, {"r", "DOUBLE"}, {"strength", "DOUBLE"}, {"n", "BIGINT"},
		{"p", "DOUBLE"}, {"q", "DOUBLE"}, {"direction", "VARCHAR"}, {"tests", "BIGINT"}, {"features", "BIGINT"}, {"weather", "VARCHAR"}}
	if len(dates) == 0 {
		return Write(ctx, conn, "an_patterns", cols, nil)
	}
	first, _ := time.Parse("2006-01-02", dates[0])
	last, _ := time.Parse("2006-01-02", dates[len(dates)-1])
	span := int(last.Sub(first).Hours()/24) + 1
	dayNo := make([]int, len(dates))
	for i, d := range dates {
		t, _ := time.Parse("2006-01-02", d)
		dayNo[i] = int(t.Sub(first).Hours() / 24)
	}
	// weather is controlled for when there are enough days of it; then
	// only those days are used
	wxDays := 0
	for _, v := range vals {
		if _, ok := v["t_max"]; ok {
			if _, ok := v["precip"]; ok {
				wxDays++
			}
		}
	}
	weatherOn := wxDays >= patMinDays
	usable := func(v map[string]float64) bool {
		if !weatherOn {
			return true
		}
		_, a := v["t_max"]
		_, b := v["precip"]
		return a && b
	}
	var series []patSeries
	for _, f := range DayFeatures {
		if f.App == "weather" {
			continue
		}
		var idx []int
		var y []float64
		for i, v := range vals {
			if x, ok := v[f.Key]; ok && usable(v) {
				idx = append(idx, i)
				y = append(y, x)
			}
		}
		if len(idx) < patMinDays || !varied(y) {
			continue
		}
		ctl := make([][]float64, 0, 9)
		for wd := 1; wd <= 6; wd++ { // Monday … Saturday; Sunday is the base
			c := make([]float64, len(idx))
			for k, i := range idx {
				if first.AddDate(0, 0, dayNo[i]).Weekday() == time.Weekday(wd) {
					c[k] = 1
				}
			}
			ctl = append(ctl, c)
		}
		trend := make([]float64, len(idx))
		for k, i := range idx {
			trend[k] = float64(dayNo[i])
		}
		ctl = append(ctl, trend)
		if weatherOn {
			tx, pr := make([]float64, len(idx)), make([]float64, len(idx))
			for k, i := range idx {
				tx[k], pr[k] = vals[i]["t_max"], vals[i]["precip"]
			}
			ctl = append(ctl, ranks(tx), ranks(pr))
		}
		res := residualise(ranks(y), ctl)
		dense := make([]float64, span+patMaxLag+1)
		for i := range dense {
			dense[i] = math.NaN()
		}
		for k, i := range idx {
			dense[dayNo[i]] = res[k]
		}
		series = append(series, patSeries{f: f, resid: dense, n: len(idx)})
	}
	k := 7
	if weatherOn {
		k = 9
	}
	var tests []patTest
	pair := func(a, b, lag int) {
		var x, y []float64
		for d := 0; d+lag < span; d++ {
			xa, yb := series[a].resid[d], series[b].resid[d+lag]
			if !math.IsNaN(xa) && !math.IsNaN(yb) {
				x = append(x, xa)
				y = append(y, yb)
			}
		}
		if len(x) < patMinDays {
			return
		}
		r := pearson(x, y)
		if math.IsNaN(r) {
			return
		}
		tests = append(tests, patTest{a: a, b: b, lag: lag, r: r, n: len(x), p: corrP(r, len(x), k)})
	}
	for a := range series {
		for b := a + 1; b < len(series); b++ {
			fa, fb := series[a].f, series[b].f
			if fa.App == fb.App || (patGroup[fa.Key] != "" && patGroup[fa.Key] == patGroup[fb.Key]) {
				continue
			}
			pair(a, b, 0)
			for lag := 1; lag <= patMaxLag; lag++ {
				pair(a, b, lag)
				pair(b, a, lag)
			}
		}
	}
	ps := make([]float64, len(tests))
	for i, t := range tests {
		ps[i] = t.p
	}
	qs := bhAdjust(ps)
	// per pair of features, the lag that is surest
	best := map[[2]int]int{}
	for i := range tests {
		tests[i].q = qs[i]
		key := [2]int{min(tests[i].a, tests[i].b), max(tests[i].a, tests[i].b)}
		if j, ok := best[key]; !ok || tests[i].p < tests[j].p {
			best[key] = i
		}
	}
	var found []patTest
	for _, i := range best {
		t := tests[i]
		if t.q <= patQ && math.Abs(t.r) >= patMinR {
			found = append(found, t)
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if math.Abs(found[i].r) != math.Abs(found[j].r) {
			return math.Abs(found[i].r) > math.Abs(found[j].r)
		}
		return found[i].p < found[j].p
	})
	wx := "not controlled: fewer than 60 days of weather"
	if weatherOn {
		wx = "controlled"
	}
	var rows [][]any
	for i, t := range found {
		fa, fb := series[t.a].f, series[t.b].f
		dir, more := "together", "more"
		if t.r < 0 {
			dir, more = "opposite", "less"
			if patCount[fb.Key] {
				more = "fewer"
			}
		}
		title := "Days with more " + patSay[fa.Key] + ": " + more + " " + patSay[fb.Key] + " " + patWhen[t.lag]
		rows = append(rows, []any{"patterns", i, title, fa.Label, fa.Key, fa.App, fb.Label, fb.Key, fb.App, t.lag, t.r, math.Abs(t.r), t.n,
			t.p, t.q, dir, nil, nil, nil})
	}
	rows = append(rows, []any{"tested", 0, "What was compared", nil, nil, nil, nil, nil, nil, nil, nil, nil, len(dates),
		nil, nil, nil, len(tests), len(series), wx})
	return Write(ctx, conn, "an_patterns", cols, rows)
}

// varied: not (almost) always the same value, so there is something to
// correlate (the commonest value on at most 95 % of days).
func varied(y []float64) bool {
	count := map[float64]int{}
	top := 0
	for _, v := range y {
		count[v]++
		top = max(top, count[v])
	}
	return float64(top) <= 0.95*float64(len(y))
}

func init() {
	Register(&Analysis{
		ID: "patterns", Name: "Patterns worth testing", Area: "9.4",
		Doc:      "Things in your days that tend to move together across apps, the same day or up to three days later: for example more steps and more podcasts, or more meetings and less music the next day. Patterns worth testing, never causes.",
		Method:   "Every pair of daily features from two different apps (weather aside) is compared on the days both have, the second feature the same day or 1 to 3 days later. Each feature is first turned into ranks (Spearman's way, so a few extreme days do not decide it) and the part explained by the weekday and a slow drift over the years is taken out, and the day's top temperature and rain too when Pocket Weather has 60 days or more (then only days with weather count). A pair needs 60 shared days. With hundreds of comparisons some look strong by chance, so only those that pass the Benjamini–Hochberg test at a 5 % false discovery rate are shown (p from Fisher's z), with r of at least 0.1; for each pair the lag that is surest. r runs from −1 to +1: + means more of one goes with more of the other, − with less. Days are not independent of each other, so treat the p-values as optimistic.",
		Caveat:   "These are patterns worth testing, never causes: something else may drive both. A pattern becomes a claim only after a self-experiment (Behaviour → Self-experiments) confirms it.",
		Optional: dayApps(),
		Steps: []model.Step{{
			Name: "an_patterns", Doc: "Pairs of daily features from different apps that move together at a lag of 0 to 3 days, controlled for weekday, drift and weather, after the Benjamini–Hochberg guard (patterns worth testing).",
			Reads: []string{"daily"},
			Go:    buildPatterns,
		}},
		Columns: []Column{
			{Key: "title", Label: "Pattern", Kind: Text},
			{Key: "a", Label: "First", Kind: Text, Wide: true},
			{Key: "b", Label: "Then", Kind: Text, Wide: true},
			{Key: "lag", Label: "Days later", Kind: Int},
			{Key: "r", Label: "r", Kind: Score},
			{Key: "n", Label: "Days", Kind: Int},
			{Key: "tests", Label: "Comparisons", Kind: Int, Wide: true},
			{Key: "features", Label: "Features compared", Kind: Int, Wide: true},
			{Key: "weather", Label: "Weather", Kind: Text, Wide: true},
		},
		Sections: []Section{
			{Key: "patterns", Title: "Worth testing", Doc: "Strongest first. Pick one and test it with a self-experiment."},
			{Key: "tested", Title: "What was compared"},
		},
		Tiles: []Tile{
			{Label: "Patterns", Agg: "count", Kind: Int, Section: "patterns"},
			{Label: "Comparisons", Agg: "sum", Col: "tests", Kind: Int, Section: "tested"},
			{Label: "Strongest r", Agg: "max", Col: "strength", Kind: Score, Section: "patterns"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "Strength (|r|)", X: "title", Y: "strength", YKind: Score, Section: "patterns", Top: 10}},
		Sort:   "section, pos",
	})
}
