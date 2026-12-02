package wide

import (
	"context"
	"database/sql"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.3 Commitments and follow-through: tasks and issues with a due date and
// how they turned out, commitments that slipped away, and whether a
// meeting was followed by a task or a note.

// a93Meetings: each meeting (a calendar event with people on it) in the
// year before the newest record, and the notes, tasks and issues added
// that day or the two days after whose titles share words with it.
func a93Meetings(ctx context.Context, conn *sql.Conn) error {
	meets, err := a93Docs(ctx, conn, `WITH nw AS (SELECT max(newest) AS d FROM a93_work),
ppl AS (SELECT DISTINCT series, event, date FROM calendar_people)
SELECT 'calendar' AS app, e.record_id AS id, e.path, 'meeting' AS kind, coalesce(nullif(trim(e.title), ''), 'Meeting') AS title,
  e.title AS terms, '' AS state, e.date AS day
FROM calendar_events e
WHERE NOT coalesce(e.all_day, false) AND coalesce(e.date, '') <> ''
  AND TRY_CAST(e.date AS DATE) <= (SELECT d FROM nw) AND TRY_CAST(e.date AS DATE) > (SELECT d FROM nw) - INTERVAL 365 DAY
  AND (EXISTS (SELECT 1 FROM ppl WHERE coalesce(ppl.series, '') <> '' AND ppl.series = e.series)
    OR EXISTS (SELECT 1 FROM ppl WHERE ppl.event = e.title AND ppl.date = e.date))`)
	if err != nil {
		return err
	}
	work, err := a93Docs(ctx, conn, `SELECT app, record_id AS id, path, kind, title, title || ' ' || tags AS terms, state, CAST(created AS VARCHAR) AS day
FROM a93_work WHERE kind IN ('note', 'task', 'issue')`)
	if err != nil {
		return err
	}
	pool := a93NewPool(meets, work)
	rows := [][]any{}
	for _, m := range meets {
		hits := pool.later(m, m.Date, m.Date.AddDate(0, 0, 2))
		followed := "no"
		if len(hits) > 0 {
			followed = "yes"
		}
		rows = append(rows, []any{m.ID, m.Path, m.Title, m.Date.Format("2006-01-02"), followed, int64(len(hits)), a93Refs(hits, 6)})
	}
	return Write(ctx, conn, "a93_meetings", []Col{{"record_id", "VARCHAR"}, {"path", "VARCHAR"}, {"title", "VARCHAR"}, {"date", "VARCHAR"},
		{"followed", "VARCHAR"}, {"follow_ups", "BIGINT"}, {"refs_s", "VARCHAR"}}, rows)
}

// a93Outcomes: every non-repeating record of these kinds, with how its due
// (or target) date turned out (an empty outcome when it has none), judged on the
// newest date of a93_work.
func a93Outcomes(kinds string) string {
	return `nw AS (SELECT max(newest) AS d FROM a93_work),
o AS (
  SELECT w.*, CASE
    WHEN due IS NULL THEN ''
    WHEN state = 'done' AND done <= due THEN 'on time'
    WHEN state = 'done' THEN 'late'
    WHEN state = 'dropped' THEN 'dropped'
    WHEN due < (SELECT d FROM nw) THEN 'open past due'
    ELSE 'not due yet' END AS outcome
  FROM a93_work w WHERE kind IN (` + kinds + `) AND NOT repeating
)`
}

func a93FollowThrough() *Analysis {
	const id = "follow-through"
	agg := `count(*) AS items, count(due) AS with_due,
    count(*) FILTER (WHERE outcome = 'on time') AS on_time, count(*) FILTER (WHERE outcome = 'late') AS late,
    count(*) FILTER (WHERE outcome = 'open past due') AS open_past_due, count(*) FILTER (WHERE state = 'dropped') AS dropped,
    CAST(median(date_diff('day', due, done)) FILTER (WHERE outcome = 'late') AS DOUBLE) AS median_late,
    CAST(median(date_diff('day', created, done)) FILTER (WHERE state = 'done' AND done >= created) AS DOUBLE) AS median_to_done`
	return &Analysis{
		ID: id, Name: "Commitments and follow-through", Area: "9.3",
		Doc:      "What you set a due date for and how it turned out: done on time, late, dropped, or still open past the date. Promises that quietly slipped away, and whether your meetings were followed by a task or a note.",
		Method:   "One row per list (Tasks) or project (Projects), per month a due date fell in, per commitment still open well past its due date, and per meeting. A commitment is a task or issue with a due date; tasks set to repeat are left out (their due date moves with each round). On time: done on or before the due day; late: done after it; dropped: cancelled; open past due: not done and the due day is before the newest date in your tasks, notes and projects (the analysis counts from that day, not from today, so a late pull changes nothing). Days to done: from the day a task was added to the day it was done, over all its done tasks. Slipped away: still open at least the days you set past the due day. Meetings: calendar events in the last year that list people, and whether a note, task or issue was added that day or the two days after with a title that shares significant words with the meeting's (titles and tags only: Notes never sends a note's text, so a follow-up written inside an older note is not seen). A shared word is a possible follow-up, not proof.",
		Optional: []string{"tasks", "projects", "calendar", "notes"},
		Steps: []model.Step{a93WorkStep, {
			Name: "a93_meetings", Layer: "joined", Doc: "Meetings (calendar events with people) in the last year, and notes, tasks or issues added within two days whose titles share words with them (commitments and follow-through).",
			Reads: []string{"calendar_events", "calendar_people", "a93_work"}, Go: a93Meetings,
			Checks: []model.Check{{Kind: model.Unique, Col: "record_id", Doc: "one row per meeting"}},
		}, {
			Name: "an_follow_through", Doc: "Due dates and how they turned out, by list and month; commitments open long past due; meeting follow-up (commitments and follow-through).",
			Reads: []string{"a93_work", "a93_meetings", "state_meta"},
			SQL: `WITH ` + a93Outcomes("'task', 'issue'") + `,
lists AS (
  SELECT 'lists' AS section, app, '' AS record_id, '' AS path, grp AS title, CASE WHEN app = 'tasks' THEN 'Tasks list' ELSE 'Projects project' END AS what, ` + agg + `
  FROM o GROUP BY app, grp
), months AS (
  SELECT 'months' AS section, '' AS app, '' AS record_id, '' AS path, strftime(due, '%Y-%m') AS title, 'Due that month' AS what, ` + agg + `
  FROM o WHERE due IS NOT NULL AND due <= (SELECT d FROM nw) GROUP BY strftime(due, '%Y-%m')
), counts AS (SELECT * FROM lists UNION ALL SELECT * FROM months)
SELECT section, app, record_id, path, title, what, items, with_due, on_time, late, open_past_due, dropped,
  on_time / nullif(on_time + late, 0) AS on_time_rate, median_late, median_to_done,
  CAST(NULL AS VARCHAR) AS due, CAST(NULL AS BIGINT) AS days_overdue, CAST(NULL AS VARCHAR) AS date, CAST(NULL AS VARCHAR) AS followed,
  CAST([] AS VARCHAR[]) AS refs
FROM counts
UNION ALL
SELECT 'leakage', app, record_id, path, title, CASE WHEN app = 'tasks' THEN 'Tasks: ' ELSE 'Projects: ' END || grp, 1, 1, 0, 0, 1, 0,
  NULL, NULL, NULL, CAST(due AS VARCHAR), date_diff('day', due, (SELECT d FROM nw)), CAST(created AS VARCHAR), NULL, CAST([] AS VARCHAR[])
FROM o WHERE outcome = 'open past due' AND date_diff('day', due, (SELECT d FROM nw)) >= ` + a93Setting(id, "leak_days", 14) + `
UNION ALL
SELECT 'meetings', 'calendar', record_id, path, title, 'Meeting', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL,
  NULL, NULL, date, followed, ` + a93RefsList + `
FROM a93_meetings`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || app || '/' || title || '/' || record_id", Doc: "one row per list, month, commitment and meeting"},
				{Kind: model.NonNeg, Col: "coalesce(median_to_done, 0)", Doc: "days from added to done are never negative"},
				{Kind: model.NonNeg, Col: "coalesce(days_overdue, 0)", Doc: "days past due are never negative"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "List, month or item", Kind: Text},
			{Key: "what", Label: "What", Kind: Text, Wide: true},
			{Key: "with_due", Label: "With a due date", Kind: Int},
			{Key: "on_time", Label: "On time", Kind: Int},
			{Key: "late", Label: "Late", Kind: Int},
			{Key: "open_past_due", Label: "Open past due", Kind: Int},
			{Key: "dropped", Label: "Dropped", Kind: Int},
			{Key: "on_time_rate", Label: "On time, share", Kind: Pct},
			{Key: "median_late", Label: "Late by, median", Kind: Days},
			{Key: "median_to_done", Label: "Added to done, median", Kind: Days},
			{Key: "due", Label: "Due", Kind: Date},
			{Key: "days_overdue", Label: "Past due", Kind: Days},
			{Key: "date", Label: "Day", Kind: Date},
			{Key: "followed", Label: "Followed up", Kind: Text},
		},
		Sections: []Section{
			{Key: "lists", Title: "By list", Doc: "Each Tasks list and Projects project: commitments with a due date and how they turned out, and the median days from adding a task to doing it."},
			{Key: "months", Title: "By month", Doc: "Commitments by the month they were due (months up to your newest record)."},
			{Key: "leakage", Title: "Slipped away", Doc: "Still open long past the due date: promises that may have quietly disappeared."},
			{Key: "meetings", Title: "Meetings", Doc: "Calendar events with people in the last year, and the notes, tasks or issues added within two days that share words with them (possible follow-ups)."},
		},
		Tiles: []Tile{
			{Label: "Done on time", Agg: "sum", Col: "on_time", Kind: Int, Section: "lists"},
			{Label: "Done late", Agg: "sum", Col: "late", Kind: Int, Section: "lists"},
			{Label: "Open past due", Agg: "sum", Col: "open_past_due", Kind: Int, Section: "lists"},
			{Label: "Meetings followed up", Agg: "count", Kind: Int, Section: "meetings", WhereCol: "followed", WhereVal: "yes"},
		},
		Charts:   []Chart{{Kind: "bars", Title: "Done on time, by month due", X: "title", Y: "on_time_rate", YKind: Pct, Section: "months", Top: 24}},
		Settings: []Setting{{Key: "leak_days", Label: "Slipped away after (days past due)", Kind: "int", Doc: "A commitment still open this many days past its due date is listed as slipped away (14 unless you set it)."}},
		Sort:     "section, CASE WHEN section = 'months' THEN title END, days_overdue DESC NULLS LAST, with_due DESC NULLS LAST, date DESC NULLS LAST, title",
		Output:   true,
	}
}
