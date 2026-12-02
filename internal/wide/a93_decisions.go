package wide

import "github.com/abjelosevic88/pocket-homelab-insights/internal/model"

// 9.3 Decision scorecard: plans (target and due dates, decisions written
// down) and how they turned out.

func a93DecisionScorecard() *Analysis {
	return &Analysis{
		ID: "decision-scorecard", Name: "Plans and how they turned out", Area: "9.3",
		Doc:      "The plans you wrote down and what came of them: projects against their target dates, tasks and issues against their due dates, and decisions noted in Notes and whether any work followed.",
		Method:   "One row per kind and outcome, per project with a target date, and per decision note. Projects with a target date: done on or before it (on time), after it (late), cancelled (dropped), still open after it (open past target) or not due yet; the same for tasks and issues with a due date (tasks set to repeat left out). Open past target counts back from the newest date in your tasks, notes and projects, not from today. Decisions: notes whose title, folder or tags say decision (decision, decided, odluka, odlučeno); followed by work when a task, issue or project with a title sharing significant words was added that day or in the 90 days after, and how those turned out (done, open, dropped). Notes sends titles, folders, tags and dates only, never the text, so whether a decision was right cannot be read; this shows whether it was acted on. Shared words are a possible link, not proof.",
		Optional: []string{"projects", "tasks", "notes"},
		Steps: []model.Step{{
			Name: "an_decision_scorecard", Doc: "Projects, tasks and issues against their dates, and decision notes with the work that followed (plans and how they turned out).",
			Reads: []string{"a93_work", "a93_note_follow"},
			SQL: `WITH ` + a93Outcomes("'task', 'issue', 'project'") + `,
k AS (SELECT *, CASE kind WHEN 'task' THEN 'Tasks' WHEN 'issue' THEN 'Issues' ELSE 'Projects' END AS what FROM o WHERE outcome <> '')
SELECT 'outcomes' AS section, '' AS app, '' AS record_id, '' AS path, what || ': ' || outcome AS title, what, outcome,
  count(*) AS n, count(*) / sum(count(*)) OVER (PARTITION BY what) AS share,
  CAST(NULL AS VARCHAR) AS due, CAST(NULL AS VARCHAR) AS finished, CAST(NULL AS BIGINT) AS days_late, CAST([] AS VARCHAR[]) AS refs
FROM k GROUP BY what, outcome
UNION ALL
SELECT 'projects', app, record_id, path, title, 'Project', outcome, 1, NULL, CAST(due AS VARCHAR), CAST(coalesce(done, dropped) AS VARCHAR),
  CASE WHEN outcome = 'late' THEN date_diff('day', due, done) WHEN outcome = 'open past due' THEN date_diff('day', due, (SELECT d FROM nw)) END,
  CAST([] AS VARCHAR[])
FROM k WHERE kind = 'project'
UNION ALL
SELECT 'decisions', 'notes', record_id, path, title, coalesce(nullif(first_title, ''), 'No work followed'),
  CASE WHEN followers = 0 THEN 'not acted on' WHEN f_open = 0 AND f_dropped = 0 THEN 'acted on, done'
       WHEN f_done > 0 THEN 'acted on, partly done' WHEN f_open > 0 THEN 'acted on, open' ELSE 'acted on, dropped' END,
  followers, NULL, date, NULL, NULL, ` + a93RefsList + `
FROM a93_note_follow WHERE decision`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || title || '/' || record_id", Doc: "one row per outcome, project and decision"},
				{Kind: model.NonNeg, Col: "coalesce(days_late, 0)", Doc: "days late are never negative"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Plan", Kind: Text},
			{Key: "what", Label: "What", Kind: Text, Wide: true},
			{Key: "outcome", Label: "Turned out", Kind: Text},
			{Key: "n", Label: "Count", Kind: Int},
			{Key: "share", Label: "Share", Kind: Pct},
			{Key: "due", Label: "Target or written", Kind: Date},
			{Key: "finished", Label: "Finished", Kind: Date},
			{Key: "days_late", Label: "Late by", Kind: Days},
		},
		Sections: []Section{
			{Key: "outcomes", Title: "Outcomes", Doc: "Projects, issues and tasks with a date, by how they turned out (share of each kind)."},
			{Key: "projects", Title: "Projects", Doc: "Each project with a target date and how it went."},
			{Key: "decisions", Title: "Decisions", Doc: "Decisions written in Notes and whether work followed (Count: the tasks, issues or projects that share words with it)."},
		},
		Tiles: []Tile{
			{Label: "Projects on time", Agg: "sum", Col: "n", Kind: Int, Section: "outcomes", WhereCol: "title", WhereVal: "Projects: on time"},
			{Label: "Projects late", Agg: "count", Kind: Int, Section: "projects", WhereCol: "outcome", WhereVal: "late"},
			{Label: "Decisions noted", Agg: "count", Kind: Int, Section: "decisions"},
			{Label: "Not acted on", Agg: "count", Kind: Int, Section: "decisions", WhereCol: "outcome", WhereVal: "not acted on"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "How plans turned out", X: "title", Y: "n", YKind: Int, Section: "outcomes", Top: 15}},
		Sort:   "section, what, n DESC, due DESC NULLS LAST, title",
		Output: true,
	}
}
