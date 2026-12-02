package wide

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.4 Behaviour: best focus times, from when work sessions began and ended
// (Time, Invoicing), the calendar's meetings and the tasks done.

const focusLong = 90 // minutes: a long session

var weekdayShort = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

// parseClock reads a timestamp as the apps write it: one with a zone is
// put into the server's local time (as the adapters date it), one without
// is taken as written.
func parseClock(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, l := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(l, s); err == nil {
			return t.Local(), true
		}
	}
	for _, l := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.Parse(l, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// spread adds the minutes of [from, to) to grid[weekday][hour] (weekday 0
// = Monday), hour by hour.
func spread(grid *[7][24]float64, from, to time.Time) {
	for t := from; t.Before(to); {
		next := t.Truncate(time.Hour).Add(time.Hour)
		if !next.After(t) { // a zone whose hours are not whole
			next = t.Add(time.Hour)
		}
		if next.After(to) {
			next = to
		}
		grid[(int(t.Weekday())+6)%7][t.Hour()] += next.Sub(t).Minutes()
		t = next
	}
}

func buildFocus(ctx context.Context, conn *sql.Conn) error {
	cols := []Col{{"section", "VARCHAR"}, {"pos", "BIGINT"}, {"title", "VARCHAR"}, {"weekday", "VARCHAR"}, {"hour", "VARCHAR"},
		{"minutes", "DOUBLE"}, {"long_share", "DOUBLE"}, {"meeting_minutes", "DOUBLE"}, {"tasks", "DOUBLE"}, {"score", "DOUBLE"}}
	sess, err := Query(ctx, conn, `SELECT w.date, w.minutes, coalesce(i.started_at, e.started_at, '') AS s, coalesce(i.ended_at, e.ended_at, '') AS e
FROM work_sessions w
LEFT JOIN invoicing_time i ON w.app = 'invoicing' AND i.record_id = w.record_id
LEFT JOIN time_entries e ON w.app = 'time' AND e.record_id = w.record_id
WHERE w.left_out = '' AND coalesce(w.date, '') <> ''`)
	if err != nil {
		return err
	}
	if len(sess) == 0 {
		return Write(ctx, conn, "an_focus_times", cols, nil)
	}
	var work, long, meet [7][24]float64
	var dayWork, dayLong [7]float64
	lo, hi := "9999", ""
	for _, r := range sess {
		d := Str(r["date"])
		lo, hi = min(lo, d), max(hi, d)
		mins := F(r["minutes"])
		st, okS := parseClock(Str(r["s"]))
		en, okE := parseClock(Str(r["e"]))
		if !okE || !en.After(st) {
			en, okE = st.Add(time.Duration(mins)*time.Minute), okS
		}
		if okS && okE && en.Sub(st) <= 16*time.Hour {
			spread(&work, st, en)
			if en.Sub(st) >= focusLong*time.Minute {
				spread(&long, st, en)
			}
			mins = en.Sub(st).Minutes()
		}
		if t, err := time.Parse("2006-01-02", d); err == nil {
			wd := (int(t.Weekday()) + 6) % 7
			dayWork[wd] += mins
			if mins >= focusLong {
				dayLong[wd] += mins
			}
		}
	}
	t0, _ := time.Parse("2006-01-02", lo)
	t1, _ := time.Parse("2006-01-02", hi)
	weeks := max(1, (t1.Sub(t0).Hours()/24+1)/7)
	evs, err := Query(ctx, conn, `SELECT started_at, ended_at FROM calendar_events WHERE NOT all_day AND busy AND date BETWEEN ? AND ?`, lo, hi)
	if err != nil {
		return err
	}
	var dayMeet [7]float64
	for _, r := range evs {
		st, ok1 := parseClock(Str(r["started_at"]))
		en, ok2 := parseClock(Str(r["ended_at"]))
		if ok1 && ok2 && en.After(st) && en.Sub(st) <= 16*time.Hour {
			spread(&meet, st, en)
			dayMeet[(int(st.Weekday())+6)%7] += en.Sub(st).Minutes()
		}
	}
	tasks, err := Query(ctx, conn, `SELECT substr(done, 1, 10) AS d FROM tasks_tasks WHERE coalesce(done, '') <> '' AND substr(done, 1, 10) BETWEEN ? AND ?`, lo, hi)
	if err != nil {
		return err
	}
	var dayTasks [7]float64
	for _, r := range tasks {
		if t, err := time.Parse("2006-01-02", Str(r["d"])); err == nil {
			dayTasks[(int(t.Weekday())+6)%7]++
		}
	}
	share := func(part, whole float64) any {
		if whole <= 0 {
			return nil
		}
		return part / whole
	}
	var rows [][]any
	// the hours: the range with any work or meetings, every weekday
	hMin, hMax := 24, -1
	for wd := 0; wd < 7; wd++ {
		for h := 0; h < 24; h++ {
			if work[wd][h] > 0 || meet[wd][h] > 0 {
				hMin, hMax = min(hMin, h), max(hMax, h)
			}
		}
	}
	for wd := 0; wd < 7 && hMax >= 0; wd++ {
		for h := hMin; h <= hMax; h++ {
			rows = append(rows, []any{"hours", wd*24 + h, fmt.Sprintf("%s %02d:00", weekdayShort[wd], h), weekdayShort[wd], fmt.Sprintf("%02d", h),
				work[wd][h] / weeks, share(long[wd][h], work[wd][h]), meet[wd][h] / weeks, nil, nil})
		}
	}
	// best windows: two hours with the most time in long sessions, less
	// the meetings there; at most one window per weekday overlapping none
	type win struct {
		wd, h             int
		work, long, meets float64
	}
	var wins []win
	for wd := 0; wd < 7; wd++ {
		for h := 0; h < 23; h++ {
			w := win{wd, h, work[wd][h] + work[wd][h+1], long[wd][h] + long[wd][h+1], meet[wd][h] + meet[wd][h+1]}
			if w.long > 0 {
				wins = append(wins, w)
			}
		}
	}
	sort.SliceStable(wins, func(i, j int) bool {
		si, sj := wins[i].long-wins[i].meets, wins[j].long-wins[j].meets
		if si != sj {
			return si > sj
		}
		return wins[i].work > wins[j].work
	})
	picked := map[int]bool{}
	n := 0
	for _, w := range wins {
		if n == 5 || picked[w.wd] {
			continue
		}
		picked[w.wd] = true
		rows = append(rows, []any{"windows", n, fmt.Sprintf("%s %02d:00–%02d:00", weekdayShort[w.wd], w.h, w.h+2), weekdayShort[w.wd], fmt.Sprintf("%02d", w.h),
			w.work / weeks, share(w.long, w.work), w.meets / weeks, nil, (w.long - w.meets) / weeks})
		n++
	}
	for wd := 0; wd < 7; wd++ {
		rows = append(rows, []any{"weekdays", wd, weekdayShort[wd], weekdayShort[wd], nil, dayWork[wd] / weeks, share(dayLong[wd], dayWork[wd]),
			dayMeet[wd] / weeks, dayTasks[wd] / weeks, nil})
	}
	return Write(ctx, conn, "an_focus_times", cols, rows)
}

func init() {
	Register(&Analysis{
		ID: "focus-times", Name: "Best focus times", Area: "9.4",
		Doc:      "When in the week you work, when your long stretches of work happen, and when meetings get in the way: the hours that suit focused work best.",
		Method:   "Each work session (Pocket Time and Invoicing, counted once) is spread over the hours it ran, from when it began to when it ended, in the server's local time; sessions of 90 minutes or more count as long. Meetings are the calendar's busy timed events over the same weeks. Numbers are per week on average, over the weeks from your first to your last session. Best windows: the two-hour stretches with the most time in long sessions less the time in meetings there, one per weekday. Tasks done: Pocket Tasks finished on each weekday, per week.",
		Optional: []string{"time", "invoicing", "calendar", "tasks"},
		MinRows:  map[string]int{"work_sessions": 1, "an_focus_times": 1},
		Steps: []model.Step{{
			Name: "an_focus_times", Doc: "Hours worked by weekday and hour, the share in long sessions, meetings by hour, tasks done by weekday, and the best two-hour windows (best focus times).",
			Reads: []string{"work_sessions", "invoicing_time", "time_entries", "calendar_events", "tasks_tasks"},
			Go:    buildFocus,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || title", Doc: "one row per hour, window and weekday"},
				{Kind: model.NonNeg, Col: "minutes", Doc: "time worked is never negative"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "When", Kind: Text},
			{Key: "minutes", Label: "Worked, per week", Kind: Minutes},
			{Key: "long_share", Label: "In long sessions", Kind: Pct},
			{Key: "meeting_minutes", Label: "Meetings, per week", Kind: Minutes},
			{Key: "tasks", Label: "Tasks done, per week", Kind: Num},
		},
		Sections: []Section{
			{Key: "windows", Title: "Best windows", Doc: "Two-hour stretches with the most long sessions and the fewest meetings."},
			{Key: "weekdays", Title: "By weekday"},
			{Key: "hours", Title: "By hour", Doc: "Every hour of the week you worked or had meetings in."},
		},
		Tiles: []Tile{
			{Label: "Worked, per week", Agg: "sum", Col: "minutes", Kind: Minutes, Section: "weekdays"},
			{Label: "Meetings, per week", Agg: "sum", Col: "meeting_minutes", Kind: Minutes, Section: "weekdays"},
			{Label: "Best window", Agg: "first", Col: "title", Kind: Text, Section: "windows"},
		},
		Charts: []Chart{{Kind: "heat", Title: "Hours worked, by weekday and hour", X: "hour", Y: "weekday", V: "minutes", YKind: Minutes, Section: "hours"}},
		Sort:   "section, pos",
	})
}
