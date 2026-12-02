package wide

import "github.com/abjelosevic88/pocket-homelab-insights/internal/model"

// 9.3 Bottlenecks: work that was started or planned and stopped moving.

func a93StalledWork() *Analysis {
	const id = "stalled-work"
	return &Analysis{
		ID: id, Name: "Where work stalls", Area: "9.3",
		Doc:      "Projects, issues and tasks that were started or planned and have not moved for a while, the ones blocked by something else, and the lists and states where work piles up.",
		Method:   "One row per stalled item, per list or project, and per reason. An item is a Projects project or issue, or a task, that is not done or dropped (someday and repeating tasks left out). Not moving: the days since it was last touched (the newest of when it was added, last changed, done or dropped; for a project also its issues' changes), counted back from the newest date in your tasks, notes and projects, not from today. Stalled: blocked by another issue (or a project with blocked issues), whatever its age; started, half done (some subtasks done) or past due and not touched for the days you set; or simply open and not touched for four times that. Projects sends status, dates and counts, never descriptions or comments, so a change made only in a comment is not seen.",
		Optional: []string{"tasks", "projects"},
		Steps: []model.Step{{
			Name: "an_stalled_work", Doc: "Projects, issues and tasks that stopped moving or are blocked, and where they pile up (where work stalls).",
			Reads: []string{"a93_work", "state_meta"},
			SQL: `WITH nw AS (SELECT max(newest) AS d FROM a93_work),
lim AS (SELECT ` + a93Setting(id, "days", 14) + ` AS n),
s AS (
  SELECT w.*, date_diff('day', touched, (SELECT d FROM nw)) AS idle,
    CASE
      WHEN blocked > 0 AND kind = 'issue' THEN 'Blocked by another issue'
      WHEN blocked > 0 THEN 'Has blocked issues'
      WHEN state = 'in_progress' THEN 'Started, not moving'
      WHEN kind = 'project' THEN 'Planned, not moving'
      WHEN parts_done > 0 AND parts_done < parts THEN 'Half done, not moving'
      WHEN due IS NOT NULL AND due < (SELECT d FROM nw) THEN 'Past due, not moving'
      ELSE 'Open, not touched for long' END AS why
  FROM a93_work w
  WHERE kind IN ('task', 'issue', 'project') AND state IN ('open', 'in_progress') AND NOT someday AND NOT repeating AND touched IS NOT NULL
), st AS (
  SELECT * FROM s WHERE blocked > 0
    OR (why IN ('Started, not moving', 'Planned, not moving', 'Half done, not moving', 'Past due, not moving') AND idle >= (SELECT n FROM lim))
    OR idle >= 4 * (SELECT n FROM lim)
)
SELECT 'items' AS section, app, record_id, path, title, why AS what, CASE WHEN app = 'tasks' THEN 'Tasks: ' ELSE 'Projects: ' END || grp AS place,
  CAST(1 AS BIGINT) AS items, CASE WHEN blocked > 0 THEN 1 ELSE 0 END AS blocked, CAST(idle AS DOUBLE) AS idle_days,
  CAST(touched AS VARCHAR) AS touched, CAST(created AS VARCHAR) AS created
FROM st
UNION ALL
SELECT 'where', '', '', '', grp, CASE WHEN app = 'tasks' THEN 'Tasks list' ELSE 'Projects project' END, '',
  count(*), count(*) FILTER (WHERE blocked > 0), CAST(median(idle) AS DOUBLE), CAST(min(touched) AS VARCHAR), NULL
FROM st GROUP BY app, grp
UNION ALL
SELECT 'why', '', '', '', why, 'Reason', '', count(*), count(*) FILTER (WHERE blocked > 0), CAST(median(idle) AS DOUBLE), CAST(min(touched) AS VARCHAR), NULL
FROM st GROUP BY why`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || what || '/' || title || '/' || record_id", Doc: "one row per item, list and reason"},
				{Kind: model.NonNeg, Col: "idle_days", Doc: "days not moving are never negative"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Item, list or reason", Kind: Text},
			{Key: "what", Label: "Why", Kind: Text, Wide: true},
			{Key: "place", Label: "Where", Kind: Text, Wide: true},
			{Key: "items", Label: "Stalled", Kind: Int},
			{Key: "blocked", Label: "Blocked", Kind: Int},
			{Key: "idle_days", Label: "Not moving", Kind: Days},
			{Key: "touched", Label: "Last touched", Kind: Date},
		},
		Sections: []Section{
			{Key: "items", Title: "Stalled", Doc: "Each item that stopped moving or is blocked, longest still first."},
			{Key: "where", Title: "By list", Doc: "The lists and projects where stalled work piles up (median days not moving)."},
			{Key: "why", Title: "By reason", Doc: "How work stalls: blocked, started and left, half done, past due or simply forgotten."},
		},
		Tiles: []Tile{
			{Label: "Stalled", Agg: "count", Kind: Int, Section: "items"},
			{Label: "Blocked", Agg: "sum", Col: "blocked", Kind: Int, Section: "items"},
			{Label: "Longest not moving", Agg: "max", Col: "idle_days", Kind: Days, Section: "items"},
		},
		Charts:   []Chart{{Kind: "hbar", Title: "Stalled items by list", X: "title", Y: "items", YKind: Int, Section: "where", Top: 12}},
		Settings: []Setting{{Key: "days", Label: "Stalled after (days)", Kind: "int", Doc: "Started, half-done or past-due work not touched for this many days counts as stalled; open work after four times as many (14 unless you set it)."}},
		Sort:     "section, blocked DESC, items DESC, idle_days DESC, title",
		Output:   true,
	}
}
