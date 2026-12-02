package wide

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

func mustDate(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestRanksAndSpearman(t *testing.T) {
	r := ranks([]float64{10, 20, 20, 5})
	if r[0] != 2 || r[1] != 3.5 || r[2] != 3.5 || r[3] != 1 {
		t.Fatalf("ranks %v", r)
	}
	// monotone but not linear: Spearman is 1
	x := []float64{1, 2, 3, 4, 5, 6}
	y := []float64{1, 4, 9, 16, 25, 1000}
	if s := spearman(x, y); math.Abs(s-1) > 1e-12 {
		t.Fatalf("spearman %v", s)
	}
}

// residualise takes out what the controls explain: y = 3·c + 2 leaves
// nothing; collinear controls do not break it.
func TestResidualise(t *testing.T) {
	c := []float64{1, 5, 2, 8, 3}
	y := make([]float64, len(c))
	for i := range c {
		y[i] = 3*c[i] + 2
	}
	res := residualise(y, [][]float64{c, c, {1, 1, 1, 1, 1}})
	for _, v := range res {
		if math.Abs(v) > 1e-9 {
			t.Fatalf("%v", res)
		}
	}
}

func TestBH(t *testing.T) {
	q := bhAdjust([]float64{0.01, 0.04, 0.03, 0.5})
	// sorted p: .01 .03 .04 .5 → .04 .053 .053 .5
	want := []float64{0.04, 0.04 * 4 / 3, 0.04 * 4 / 3, 0.5}
	for i := range q {
		if math.Abs(q[i]-want[i]) > 1e-12 {
			t.Fatalf("q %v want %v", q, want)
		}
	}
}

func TestPermutation(t *testing.T) {
	a := []float64{10, 11, 12, 10, 11, 12, 10, 11}
	b := []float64{1, 2, 3, 1, 2, 3, 1, 2}
	if p := permP(a, b, 2000); p > 0.01 {
		t.Fatalf("clear difference: p %v", p)
	}
	if p := permP(a, a, 2000); p < 0.9 {
		t.Fatalf("no difference: p %v", p)
	}
	if p1, p2 := permP(a, b, 500), permP(a, b, 500); p1 != p2 {
		t.Fatal("the same answer every time")
	}
}

// A shift in mean gives one change point, where it happens; noise alone
// gives none.
func TestChangePoints(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	x := make([]float64, 36)
	for i := range x {
		x[i] = 100 + rng.NormFloat64()*5
		if i >= 20 {
			x[i] += 40
		}
	}
	cps := changePoints(x, 3, 4)
	if len(cps) != 1 || cps[0] != 20 {
		t.Fatalf("one change at 20: %v", cps)
	}
	for i := range x {
		x[i] = 100 + rng.NormFloat64()*5
	}
	if cps := changePoints(x, 3, 4); len(cps) != 0 {
		t.Fatalf("noise: %v", cps)
	}
}

func all(string) bool { return true }

func TestClassifyDay(t *testing.T) {
	// six hours of work and four meetings: meeting-heavy, not a work day
	typ, why := ClassifyDay(map[string]float64{"work_time": 360, "meetings": 4, "busy_min": 200}, all)
	if typ != DayMeetings || len(why) == 0 || why[0] != "4 meetings" {
		t.Fatalf("%s %v", typ, why)
	}
	typ, _ = ClassifyDay(map[string]float64{"work_invoicing": 300, "meetings": 1}, all)
	if typ != DayWork {
		t.Fatal(typ)
	}
	typ, _ = ClassifyDay(map[string]float64{"on_trip": 1, "meetings": 5}, all)
	if typ != DayTravel {
		t.Fatal(typ)
	}
	day := map[string]float64{"steps": 20000, "meetings": 0, "work_time": 30}
	typ, why = ClassifyDay(day, all)
	if typ != DayOutdoors || why[0] != "20,000 steps" {
		t.Fatalf("%s %v", typ, why)
	}
	// Health excluded: its steps are unknown, not zero, and never named
	noHealth := func(app string) bool { return app != "health" }
	typ, why = ClassifyDay(day, noHealth)
	if typ != DayRest {
		t.Fatalf("%s %v", typ, why)
	}
	for _, w := range why {
		if w == "20,000 steps" || w == "0 steps" {
			t.Fatalf("an excluded app's feature was read: %v", why)
		}
	}
	// an excluded app's work does not count as no work
	if typ, _ := ClassifyDay(map[string]float64{"work_time": 300}, func(app string) bool { return app != "time" }); typ != "" {
		t.Fatalf("nothing to go by: %q", typ)
	}
	// mood and weather alone say nothing of the day
	if typ, _ := ClassifyDay(map[string]float64{"mood": 4, "t_max": 20}, all); typ != "" {
		t.Fatal(typ)
	}
	typ, _ = ClassifyDay(map[string]float64{"outing_people": 2, "work_time": 0, "meetings": 0}, all)
	if typ != DaySocial {
		t.Fatal(typ)
	}
	typ, _ = ClassifyDay(map[string]float64{"work_time": 150, "meetings": 2, "steps": 8000}, all)
	if typ != DayMixed {
		t.Fatal(typ)
	}
	for _, k := range DayTypes {
		if DayTypeLabel(k) == k || DayTypeLabel(k) == "" {
			t.Fatalf("no label for %s", k)
		}
	}
	// every key ClassifyDay reads is a daily column
	for k := range dayFeatApp {
		if _, ok := DayFeatureByKey(k); !ok {
			t.Fatal(k)
		}
	}
}

func TestEvalExperiment(t *testing.T) {
	var dates []string
	var vals []map[string]float64
	d0 := mustDate("2026-03-01")
	for i := 0; i < 40; i++ {
		v := map[string]float64{"steps": 5000 + float64(i%3)*10, "meetings": 0, "work_time": 0}
		if i >= 20 {
			v["steps"] += 3000 // the experiment from day 20
		}
		dates = append(dates, d0.AddDate(0, 0, i).Format("2006-01-02"))
		vals = append(vals, v)
	}
	e := Experiment{Outcome: "steps", Mode: ExpRange, Start: dates[20], End: dates[39]}
	res := EvalExperiment(e, dates, vals, all)
	o := res.Overall
	if !o.Enough || o.NExp != 20 || o.NBase != 20 || *o.Diff < 2999 || *o.P > 0.01 || res.BaseFrom != dates[0] {
		t.Fatalf("%+v %+v", res, o)
	}
	// too few days
	e.End = dates[23]
	if res := EvalExperiment(e, dates, vals, all); res.Overall.Enough || res.Overall.NExp != 4 {
		t.Fatalf("%+v", res.Overall)
	}
	// alternate days: every other day from the start; the others are the baseline
	alt := Experiment{Outcome: "steps", Mode: ExpAlternate, Start: dates[0], End: dates[19]}
	if res := EvalExperiment(alt, dates, vals, all); res.Overall.NExp != 10 || res.Overall.NBase != 10 {
		t.Fatalf("%+v", res.Overall)
	}
	if CheckExperiment(Experiment{Name: "x", Outcome: "nope", Mode: ExpRange, Start: dates[0], End: dates[1]}) == "" {
		t.Fatal("an unknown outcome is refused")
	}
	if CheckExperiment(Experiment{Name: "x", Outcome: "steps", Mode: ExpRange, Start: dates[5], End: dates[9], BaseStart: dates[8], BaseEnd: dates[12]}) == "" {
		t.Fatal("a baseline overlapping the experiment is refused")
	}
}
