package wide

import "github.com/abjelosevic88/pocket-homelab-insights/internal/model"

// 9.3 Process mining: how work actually moves across apps, from the steps
// each app records.

// a93Steps: one row per step of work in the year before the newest one:
// an activity (app and what happened), its day, and its time when the app
// sends one (calendar events, time logged, flow runs). Notes, Tasks,
// Projects issues, Reader and Clips send days only.
const a93Steps = `raw AS (
  SELECT 'Note written' AS act, TRY_CAST(date AS DATE) AS day, CAST(NULL AS TIMESTAMP) AS ts FROM notes_notes
  UNION ALL SELECT 'Task added', TRY_CAST(date AS DATE), NULL FROM tasks_tasks
  UNION ALL SELECT 'Task done', TRY_CAST(done AS DATE), NULL FROM tasks_tasks WHERE status = 'done'
  UNION ALL SELECT 'Issue opened', TRY_CAST(date AS DATE), NULL FROM projects_issues
  UNION ALL SELECT 'Issue done', TRY_CAST(completed AS DATE), NULL FROM projects_issues
  UNION ALL SELECT 'Article saved', TRY_CAST(coalesce(nullif(saved_on, ''), date) AS DATE), NULL FROM reader_articles
  UNION ALL SELECT DISTINCT 'Copied', TRY_CAST(date AS DATE), NULL FROM clips_clips
  UNION ALL SELECT 'Time logged', TRY_CAST(date AS DATE), TRY_CAST(replace(substr(started_at, 1, 19), 'T', ' ') AS TIMESTAMP) FROM time_entries
  UNION ALL SELECT 'Time logged', TRY_CAST(date AS DATE), TRY_CAST(replace(substr(began_at, 1, 19), 'T', ' ') AS TIMESTAMP) FROM projects_time_entries
  UNION ALL SELECT 'Flow ran', TRY_CAST(date AS DATE), TRY_CAST(replace(substr(started_at, 1, 19), 'T', ' ') AS TIMESTAMP) FROM flows_runs
), nw AS (SELECT max(day) AS d FROM raw),
ev AS (
  SELECT act, day, ts FROM raw WHERE day IS NOT NULL AND day <= (SELECT d FROM nw) AND day > (SELECT d FROM nw) - INTERVAL 365 DAY
  UNION ALL
  SELECT 'Calendar event', TRY_CAST(date AS DATE), TRY_CAST(replace(substr(started_at, 1, 19), 'T', ' ') AS TIMESTAMP) FROM calendar_events
  WHERE NOT coalesce(all_day, false) AND TRY_CAST(date AS DATE) <= (SELECT d FROM nw) AND TRY_CAST(date AS DATE) > (SELECT d FROM nw) - INTERVAL 365 DAY
), acts AS (SELECT DISTINCT day, act FROM ev)`

func a93WorkFlow() *Analysis {
	return &Analysis{
		ID: "work-flow", Name: "How work moves across apps", Area: "9.3",
		Doc:      "The way your work actually flows between apps: what usually comes next within two hours, what happens on the same day or the day after, and what your typical days look like.",
		Method:   "Steps of work in the year before your newest one (counted from it, not from today): notes written, tasks added and done, Projects issues opened and done, articles saved (Reader), days you copied something (Clips, one step a day), time logged (Time, Projects), flow runs (Flows) and calendar events with a time (all-day ones left out). Within two hours: only apps that send a time can be put in order (calendar events, time logged, flow runs); one row per step followed by a different one within two hours on the same day. Notes, Tasks, Projects issues, Reader and Clips send the day only, so for them: one row per pair of steps that happen on the same day (days with both), per step followed by another on the next day, and per typical day (the set of steps a day had). Titles are not read here at all; a flow of steps is a pattern, not a cause.",
		Optional: []string{"notes", "tasks", "projects", "calendar", "time", "reader", "clips", "flows"},
		Steps: []model.Step{{
			Name: "an_work_flow", Doc: "Steps of work across apps: what follows within two hours, on the same day and the next, and typical days (how work moves across apps).",
			Reads: []string{"notes_notes", "tasks_tasks", "projects_issues", "projects_time_entries", "reader_articles", "clips_clips", "time_entries", "flows_runs", "calendar_events"},
			SQL: `WITH ` + a93Steps + `,
seq AS (
  SELECT act, day, ts, lag(act) OVER (ORDER BY ts, act) AS pa, lag(ts) OVER (ORDER BY ts, act) AS pts, lag(day) OVER (ORDER BY ts, act) AS pday
  FROM ev WHERE ts IS NOT NULL
), hours AS (
  SELECT pa AS a, act AS b, count(*) AS n, CAST(median(date_diff('minute', pts, ts)) AS DOUBLE) AS gap
  FROM seq WHERE pa IS NOT NULL AND pa <> act AND pday = day AND date_diff('minute', pts, ts) BETWEEN 0 AND 120 GROUP BY 1, 2
), per AS (SELECT act, count(*) AS days FROM acts GROUP BY act),
same AS (
  SELECT x.act AS a, y.act AS b, count(*) AS n FROM acts x JOIN acts y ON y.day = x.day AND x.act < y.act GROUP BY 1, 2 HAVING count(*) >= 3
), nxt AS (
  SELECT x.act AS a, y.act AS b, count(*) AS n FROM acts x JOIN acts y ON y.day = x.day + 1 AND x.act <> y.act GROUP BY 1, 2 HAVING count(*) >= 3
), pat AS (
  SELECT day, string_agg(act, ' + ' ORDER BY act) AS p, count(*) AS k FROM acts GROUP BY day
)
SELECT 'hours' AS section, a || ' → ' || b AS title, a AS step_from, b AS step_to, n, n / (SELECT days FROM per WHERE per.act = a) AS share, gap
FROM hours
UNION ALL
SELECT 'same_day', a || ' + ' || b, a, b, n, n / least((SELECT days FROM per WHERE per.act = a), (SELECT days FROM per WHERE per.act = b)), NULL
FROM same
UNION ALL
SELECT 'next_day', a || ' → next day → ' || b, a, b, n, n / (SELECT days FROM per WHERE per.act = a), NULL
FROM nxt
UNION ALL
SELECT 'patterns', p, '', '', count(*), count(*) / (SELECT count(DISTINCT day) FROM acts), NULL
FROM pat WHERE k >= 2 GROUP BY p`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || title", Doc: "one row per pair of steps and per typical day"},
				{Kind: model.NonNeg, Col: "coalesce(gap, 0)", Doc: "the next step never comes before the one it follows"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Steps", Kind: Text},
			{Key: "n", Label: "Times (days)", Kind: Int},
			{Key: "share", Label: "Share", Kind: Pct},
			{Key: "gap", Label: "Minutes between, median", Kind: Num},
		},
		Sections: []Section{
			{Key: "hours", Title: "Within two hours", Doc: "A step followed by a different one within two hours (only apps that record a time). Share: of the days with the first step."},
			{Key: "same_day", Title: "Same day", Doc: "Two kinds of step on the same day (three days or more). Share: of the days with the rarer of the two."},
			{Key: "next_day", Title: "Next day", Doc: "A step one day, another the next (three days or more). Share: of the days with the first step."},
			{Key: "patterns", Title: "Typical days", Doc: "The mix of steps a day had (two or more), most common first. Share: of all days with a step."},
		},
		Tiles: []Tile{
			{Label: "Pairs on the same day", Agg: "count", Kind: Int, Section: "same_day"},
			{Label: "Most common pair, days", Agg: "max", Col: "n", Kind: Int, Section: "same_day"},
			{Label: "Typical days", Agg: "count", Kind: Int, Section: "patterns"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "Steps on the same day", X: "title", Y: "n", YKind: Int, Section: "same_day", Top: 10}},
		Sort:   "section, n DESC, title",
		Output: true,
	}
}
