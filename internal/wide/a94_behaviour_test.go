package wide_test

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// The daily step has a date and one column per DayFeature, in order.
func TestDailyContract(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	cols := rowsOf(t, conn, `SELECT column_name, column_type AS data_type FROM (DESCRIBE daily)`)
	if len(cols) != len(wide.DayFeatures)+1 || cols[0]["column_name"] != "date" {
		t.Fatalf("%v", cols)
	}
	for i, f := range wide.DayFeatures {
		if cols[i+1]["column_name"] != f.Key || cols[i+1]["data_type"] != "DOUBLE" {
			t.Fatalf("%d: %v, want %s DOUBLE", i, cols[i+1], f.Key)
		}
	}
	// counts are 0 on covered days, NULL outside: Trails' fixture outings
	got := rowsOf(t, conn, `SELECT count(outing_min) AS n, sum(outing_min) AS m FROM daily`)
	want := rowsOf(t, conn, `SELECT CAST(sum(minutes) AS DOUBLE) AS m, date_diff('day', CAST(min(date) AS DATE), CAST(max(date) AS DATE)) + 1 AS days FROM trails_outings WHERE status = 'done'`)
	if wide.F(got[0]["m"]) != wide.F(want[0]["m"]) || wide.I(got[0]["n"]) != wide.I(want[0]["days"]) {
		t.Fatalf("outings %v %v", got, want)
	}
}

// makeDaily replaces the daily step with rows of the test's own.
func makeDaily(t *testing.T, conn interface{}, cols []string, rows [][]float64, start string) string {
	t.Helper()
	d0, _ := time.Parse("2006-01-02", start)
	var vals []string
	for i, r := range rows {
		parts := []string{wide.Lit(d0.AddDate(0, 0, i).Format("2006-01-02"))}
		for _, x := range r {
			if math.IsNaN(x) {
				parts = append(parts, "NULL")
			} else {
				parts = append(parts, fmt.Sprintf("CAST(%g AS DOUBLE)", x))
			}
		}
		vals = append(vals, "("+strings.Join(parts, ", ")+")")
	}
	return `CREATE OR REPLACE TEMP TABLE daily AS SELECT * FROM (VALUES ` + strings.Join(vals, ",\n") + `) v(date, ` + strings.Join(cols, ", ") + `)`
}

// Two perfectly lagged series give r ≈ 1 at lag 1; an unrelated one is
// not reported.
func TestPatternsLag(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	rng := rand.New(rand.NewSource(3))
	n := 150
	steps := make([]float64, n+1)
	for i := range steps {
		steps[i] = 3000 + rng.Float64()*12000
	}
	var rows [][]float64
	for i := 0; i < n; i++ {
		music := math.NaN()
		if i > 0 {
			music = steps[i-1] / 100 // music the day after mirrors the steps
		}
		rows = append(rows, []float64{steps[i], music, math.Floor(rng.Float64() * 20)})
	}
	exec(t, conn, makeDaily(t, conn, []string{"steps", "music_min", "photos"}, rows, "2026-01-01"))
	res := rerun(t, conn, "patterns")
	var found map[string]any
	for _, r := range res {
		if r["section"] == "patterns" && r["a_key"] == "steps" && r["b_key"] == "music_min" {
			found = r
		}
		if r["section"] == "patterns" && math.Abs(wide.F(r["r"])) > 0.5 && (r["a_key"] == "photos" || r["b_key"] == "photos") {
			t.Errorf("noise reported: %v", r)
		}
	}
	if found == nil || wide.I(found["lag"]) != 1 || wide.F(found["r"]) < 0.95 || found["direction"] != "together" || wide.I(found["n"]) < 140 {
		t.Fatalf("%v", res)
	}
	last := res[len(res)-1]
	if last["section"] != "tested" || wide.I(last["features"]) != 3 || !strings.HasPrefix(wide.Str(last["weather"]), "not controlled") {
		t.Fatalf("%v", last)
	}
}

func TestDayTypesRules(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	nan := math.NaN()
	rows := [][]float64{
		{360, 4, 3000, nan}, // 6 h worked and 4 meetings: meeting-heavy
		{300, 1, 4000, nan}, // a work day
		{0, 0, 18000, nan},  // outdoors
		{0, 0, 2000, nan},   // rest
		{nan, nan, nan, 4},  // mood only: left out
	}
	exec(t, conn, makeDaily(t, conn, []string{"work_time", "meetings", "steps", "mood"}, rows, "2026-05-04"))
	res := rerun(t, conn, "day-types")
	byDay := map[string]string{}
	types := map[string]int64{}
	for _, r := range res {
		if r["section"] == "days" {
			byDay[wide.Str(r["date"])] = wide.Str(r["type"])
		} else {
			types[wide.Str(r["type"])] = wide.I(r["days"])
		}
	}
	want := map[string]string{"2026-05-04": "Meeting-heavy", "2026-05-05": "Work day", "2026-05-06": "Outdoors", "2026-05-07": "Rest"}
	if len(byDay) != 4 {
		t.Fatalf("%v", byDay)
	}
	for d, w := range want {
		if byDay[d] != w {
			t.Fatalf("%s: %s, want %s (%v)", d, byDay[d], w, byDay)
		}
	}
	if types[wide.DayMeetings] != 1 || types[wide.DayRest] != 1 {
		t.Fatalf("%v", types)
	}
}

// Focus times from invented sessions (the person has no time entries).
func TestFocusTimes(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE work_sessions AS SELECT * FROM (VALUES
  ('invoicing', 'time:1', '2026-05-05', 120, ''),
  ('invoicing', 'time:2', '2026-05-12', 120, ''),
  ('invoicing', 'time:3', '2026-05-06', 30, ''),
  ('invoicing', 'time:4', '2026-05-07', 60, 'still running')
) v(app, record_id, date, minutes, left_out)`)
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE invoicing_time AS SELECT * FROM (VALUES
  ('time:1', '2026-05-05T09:00:00', '2026-05-05T11:00:00'),
  ('time:2', '2026-05-12T09:00:00', '2026-05-12T11:00:00'),
  ('time:3', '2026-05-06T14:00:00', '2026-05-06T14:30:00'),
  ('time:4', '2026-05-07T08:00:00', '')
) v(record_id, started_at, ended_at)`)
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE calendar_events AS SELECT * FROM (VALUES
  ('2026-05-06', '2026-05-06T10:00:00', '2026-05-06T11:00:00', false, true),
  ('2026-05-06', '2026-05-06T00:00:00', '2026-05-07T00:00:00', true, true)
) v(date, started_at, ended_at, all_day, busy)`)
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE tasks_tasks AS SELECT * FROM (VALUES ('2026-05-05'), ('2026-05-12'), ('2026-04-01')) v(done)`)
	res := rerun(t, conn, "focus-times")
	weeks := 8.0 / 7
	var best map[string]any
	cells := map[string]map[string]any{}
	days := map[string]map[string]any{}
	for _, r := range res {
		switch r["section"] {
		case "windows":
			if best == nil {
				best = r
			}
		case "hours":
			cells[wide.Str(r["title"])] = r
		case "weekdays":
			days[wide.Str(r["title"])] = r
		}
	}
	if best == nil || best["title"] != "Tue 09:00–11:00" || wide.F(best["long_share"]) != 1 {
		t.Fatalf("best %v", best)
	}
	if c := cells["Tue 09:00"]; math.Abs(wide.F(c["minutes"])-120/weeks) > 1e-9 || wide.F(c["long_share"]) != 1 {
		t.Fatalf("Tue 09 %v", c)
	}
	if c := cells["Wed 10:00"]; math.Abs(wide.F(c["meeting_minutes"])-60/weeks) > 1e-9 || wide.F(c["minutes"]) != 0 {
		t.Fatalf("Wed 10 %v", c)
	}
	if c := cells["Wed 14:00"]; math.Abs(wide.F(c["minutes"])-30/weeks) > 1e-9 || wide.F(c["long_share"]) != 0 {
		t.Fatalf("Wed 14 %v", c)
	}
	if d := days["Tue"]; math.Abs(wide.F(d["tasks"])-2/weeks) > 1e-9 || math.Abs(wide.F(d["minutes"])-240/weeks) > 1e-9 {
		t.Fatalf("Tue %v", d)
	}
	// 7 weekdays × the hours from 09 to 14
	if len(cells) != 7*6 {
		t.Fatalf("%d cells", len(cells))
	}
}

// People: Trails names an outing companion once by address and once by
// name only; the name joins the address.
func TestPeopleFixture(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	res := rowsOf(t, conn, `SELECT * FROM an_people WHERE section = 'people'`)
	want := rowsOf(t, conn, `SELECT count(*) AS n FROM trails_outings WHERE status = 'done' AND people LIKE '%Amar%'`)
	n := 0
	for _, r := range res {
		if strings.HasPrefix(wide.Str(r["title"]), "Amar") {
			n++
			if wide.I(r["trails"]) != wide.I(want[0]["n"]) || wide.I(want[0]["n"]) == 0 {
				t.Fatalf("%v, want %v outings", r, want[0]["n"])
			}
		}
		if strings.Contains(wide.Str(r["title"]), "alice@") {
			t.Fatalf("your own address is a person: %v", r)
		}
	}
	if n != 1 {
		t.Fatalf("Amar %d times: %v", n, res)
	}
}

func TestTasteTrends(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	var vals []string
	add := func(artist, date string, k int) {
		for i := 0; i < k; i++ {
			vals = append(vals, fmt.Sprintf("('%s', 'Pop', '%s')", artist, date))
		}
	}
	add("Old Band", "2025-09-10", 6) // the year before, none lately: fading
	add("New Band", "2026-06-20", 5) // lately only: rising
	add("Steady", "2025-10-01", 4)
	add("Steady", "2026-06-25", 4)
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE music_listens AS SELECT * FROM (VALUES `+strings.Join(vals, ", ")+`) v(artist, genre, date)`)
	res := rerun(t, conn, "taste")
	trend := map[string]string{}
	for _, r := range res {
		if r["section"] == "music" && r["kind"] == "Artist" {
			trend[wide.Str(r["title"])] = wide.Str(r["trend"])
		}
	}
	if trend["Old Band"] != "fading" || trend["New Band"] != "rising" || trend["Steady"] != "" {
		t.Fatalf("%v", trend)
	}
}

// A shift in how far one moves gives one change and two chapters.
func TestChaptersShift(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	for _, tb := range []string{"money_flow", "movement_visits", "places_visits", "music_listens", "photos_photos"} {
		exec(t, conn, `CREATE OR REPLACE TEMP TABLE `+tb+` AS SELECT * FROM `+tb+` WHERE false`)
	}
	rng := rand.New(rand.NewSource(5))
	var vals []string
	m0, _ := time.Parse("2006-01-02", "2023-01-15")
	for i := 0; i < 30; i++ {
		km := 100 + rng.NormFloat64()*8
		if i >= 18 {
			km += 150
		}
		vals = append(vals, fmt.Sprintf("('%s', %f)", m0.AddDate(0, i, 0).Format("2006-01-02"), km))
	}
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE movement_days AS SELECT * FROM (VALUES `+strings.Join(vals, ", ")+`) v(date, distance_km)`)
	res := rerun(t, conn, "chapters")
	var chapters, changes []map[string]any
	for _, r := range res {
		if r["section"] == "chapters" {
			chapters = append(chapters, r)
		} else {
			changes = append(changes, r)
		}
	}
	if len(changes) != 1 || changes[0]["start"] != "2024-07" || len(chapters) != 2 {
		t.Fatalf("%v", res)
	}
	if chapters[0]["title"] != "Since Jul 2024" || !strings.Contains(wide.Str(chapters[0]["changes"]), "Distance moved a month up") || wide.I(chapters[1]["months"]) != 18 {
		t.Fatalf("%v", chapters)
	}
}
