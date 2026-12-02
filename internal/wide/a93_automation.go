package wide

import "github.com/abjelosevic88/pocket-homelab-insights/internal/model"

// 9.3 Automation candidates: steps done again and again by hand that
// Flows (or a repeating task) could take over, next to what already runs
// by itself.

// a93Key normalises a title in SQL for grouping: lower case, accents
// folded, everything but letters and digits a space.
func a93Key(col string) string {
	return `trim(regexp_replace(lower(strip_accents(replace(replace(coalesce(` + col + `, ''), 'đ', 'dj'), 'Đ', 'dj'))), '[^a-z0-9]+', ' ', 'g'))`
}

// a93Cadence names a median gap in days.
const a93Cadence = `CASE WHEN g IS NULL THEN 'irregular' WHEN g <= 1.5 THEN 'daily' WHEN g BETWEEN 5 AND 9 THEN 'weekly'
  WHEN g BETWEEN 12 AND 16 THEN 'every two weeks' WHEN g BETWEEN 25 AND 35 THEN 'monthly' ELSE 'irregular' END`

func a93AutomationCandidates() *Analysis {
	return &Analysis{
		ID: "automation-candidates", Name: "Steps worth automating", Area: "9.3",
		Doc:      "Things you do by hand again and again: tasks you keep adding with the same title, payments you type in every month, notes you start from the same title each week. Next to them, the flows and repeating tasks that already do it for you.",
		Method:   "One row per repeated step and per thing already automated. Tasks: tasks not set to repeat whose titles are the same once normalised (lower case, accents and punctuation folded), added three times or more; marked when a repeating task with that title already exists. Money: transactions you entered yourself (source manual or a receipt, not imported, from a subscription or another app) with the same payee and an amount within 15 % of that payee's usual one, in three or more months. Notes: notes in one folder whose titles follow one pattern once digits and day and month names are set aside (\"Weekly 12\", \"Weekly 13\"), three or more. How often: the median days between them (daily, weekly, every two weeks, monthly, else irregular). Already automated: your flows (Flows sends name, trigger and run counts, never what a step does) and repeating tasks. Only titles, payees and amounts are compared, never notes' text.",
		Optional: []string{"tasks", "money", "notes", "flows"},
		Steps: []model.Step{{
			Name: "an_automation_candidates", Doc: "Tasks, payments and notes repeated by hand, and what Flows and repeating tasks already do (steps worth automating).",
			Reads: []string{"tasks_tasks", "money_transactions", "notes_notes", "flows_flows"},
			SQL: `WITH tn AS (
  SELECT record_id, path, title, coalesce(nullif(list, ''), 'No list') AS list, TRY_CAST(date AS DATE) AS d, coalesce(repeating, false) AS rep, ` + a93Key("title") + ` AS k
  FROM tasks_tasks
), tg AS (
  SELECT k, d, date_diff('day', lag(d) OVER (PARTITION BY k ORDER BY d), d) AS gap FROM tn WHERE NOT rep AND k <> ''
), tc AS (
  SELECT tn.k, count(*) AS n, arg_max(title, d) AS title, string_agg(DISTINCT list, ', ') AS lists, min(d) AS first, max(d) AS last,
    list('tasks|' || path || '|' || replace(title, '|', '/') ORDER BY d DESC)[1:5] AS refs,
    (SELECT CAST(median(gap) AS DOUBLE) FROM tg WHERE tg.k = tn.k) AS g
  FROM tn WHERE NOT rep AND k <> '' GROUP BY tn.k HAVING count(*) >= 3
), m AS (
  SELECT record_id, path, payee, abs(amount) AS amt, upper(coalesce(currency, '')) AS currency, TRY_CAST(date AS DATE) AS d, ` + a93Key("payee") + ` AS k
  FROM money_transactions WHERE coalesce(source, '') IN ('', 'manual', 'receipt') AND amount IS NOT NULL AND amount <> 0 AND date IS NOT NULL
), mk AS (SELECT * FROM m WHERE k <> ''),
mm AS (SELECT k, currency, median(amt) AS md FROM mk GROUP BY k, currency),
near AS (SELECT mk.* FROM mk JOIN mm ON mm.k = mk.k AND mm.currency = mk.currency WHERE abs(mk.amt - mm.md) <= 0.15 * mm.md),
ng AS (SELECT k, currency, date_diff('day', lag(d) OVER (PARTITION BY k, currency ORDER BY d), d) AS gap FROM near),
mc AS (
  SELECT k, currency, count(*) AS n, count(DISTINCT strftime(d, '%Y-%m')) AS months, arg_max(payee, d) AS title, CAST(median(amt) AS BIGINT) AS typical,
    min(d) AS first, max(d) AS last, list('money|' || path || '|' || replace(payee, '|', '/') || ' ' || strftime(d, '%Y-%m-%d') ORDER BY d DESC)[1:5] AS refs,
    (SELECT CAST(median(gap) AS DOUBLE) FROM ng WHERE ng.k = near.k AND ng.currency = near.currency) AS g
  FROM near GROUP BY k, currency HAVING count(DISTINCT strftime(d, '%Y-%m')) >= 3
), np AS (
  SELECT record_id, path, title, coalesce(folder, '') AS folder, TRY_CAST(date AS DATE) AS d,
    trim(regexp_replace(regexp_replace(regexp_replace(lower(strip_accents(coalesce(title, ''))), ` + a93CalendarRe + `, '\1@\3', 'g'), '[0-9]+', '#', 'g'), '[^a-z#@]+', ' ', 'g')) AS pat
  FROM notes_notes
), npg AS (SELECT folder, pat, date_diff('day', lag(d) OVER (PARTITION BY folder, pat ORDER BY d), d) AS gap FROM np WHERE pat <> ''),
nc AS (
  SELECT folder, pat, count(*) AS n, arg_max(title, d) AS title, min(d) AS first, max(d) AS last,
    list('notes|' || path || '|' || replace(title, '|', '/') ORDER BY d DESC)[1:5] AS refs,
    (SELECT CAST(median(gap) AS DOUBLE) FROM npg WHERE npg.folder = np.folder AND npg.pat = np.pat) AS g
  FROM np WHERE pat <> '' GROUP BY folder, pat HAVING count(*) >= 3
)
SELECT 'tasks' AS section, '' AS app, '' AS path, title, 'Tasks: ' || lists AS what, n, ` + a93Cadence + ` AS cadence, g AS gap,
  CAST(NULL AS BIGINT) AS typical, CAST(NULL AS VARCHAR) AS currency, CAST(first AS VARCHAR) AS first, CAST(last AS VARCHAR) AS last,
  CASE WHEN k IN (SELECT k FROM tn WHERE rep) THEN 'a repeating task exists' ELSE '' END AS status, refs
FROM tc
UNION ALL
SELECT 'money', '', '', title, 'Money: typed in ' || CAST(months AS VARCHAR) || ' months', n, ` + a93Cadence + `, g, typical, currency,
  CAST(first AS VARCHAR), CAST(last AS VARCHAR), '', refs
FROM mc
UNION ALL
SELECT 'notes', '', '', title, 'Notes: ' || coalesce(nullif(folder, ''), 'no folder') || ' (' || pat || ')', n, ` + a93Cadence + `, g, NULL, NULL,
  CAST(first AS VARCHAR), CAST(last AS VARCHAR), '', refs
FROM nc
UNION ALL
SELECT 'automated', 'flows', path, coalesce(nullif(name, ''), 'Flow'),
  'Flow: ' || CASE WHEN trigger_kind = 'schedule' THEN 'on a schedule' || coalesce(' (' || nullif(schedule, '') || ')', '')
    WHEN coalesce(trigger_app, '') <> '' THEN 'when ' || trigger_app || coalesce(' ' || nullif(trigger_topic, ''), '')
    ELSE coalesce(nullif(trigger_kind, ''), 'by hand') END,
  coalesce(runs, 0), NULL, NULL, NULL, NULL, NULL, last_run, CASE WHEN coalesce(enabled, false) THEN 'on' ELSE 'off' END, CAST([] AS VARCHAR[])
FROM flows_flows
UNION ALL
SELECT 'automated', 'tasks', path, coalesce(nullif(title, ''), 'Untitled task'), 'Repeating task: ' || coalesce(nullif(list, ''), 'No list'),
  NULL, NULL, NULL, NULL, NULL, date, NULL, CASE WHEN status IN ('done', 'cancelled', 'canceled') THEN 'off' ELSE 'on' END, CAST([] AS VARCHAR[])
FROM tasks_tasks WHERE coalesce(repeating, false)`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || what || '/' || title || '/' || coalesce(currency, '') || '/' || path", Doc: "one row per repeated step and per automation"},
				{Kind: model.Minor, Col: "typical", Where: "section = 'money'", Doc: "amounts are whole minor units"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Step", Kind: Text},
			{Key: "what", Label: "Where", Kind: Text, Wide: true},
			{Key: "n", Label: "Times", Kind: Int},
			{Key: "cadence", Label: "How often", Kind: Text},
			{Key: "typical", Label: "Usual amount", Kind: Money},
			{Key: "last", Label: "Last", Kind: Date},
			{Key: "status", Label: "Note", Kind: Text},
		},
		Sections: []Section{
			{Key: "tasks", Title: "Tasks added again", Doc: "The same task added three times or more, not set to repeat: a repeating task or a flow could add it."},
			{Key: "money", Title: "Payments typed in", Doc: "The same payee and about the same amount, entered by hand in three or more months."},
			{Key: "notes", Title: "Notes started again", Doc: "Notes in one folder that follow one title pattern: a template or a flow could start them."},
			{Key: "automated", Title: "Already automated", Doc: "Your flows (with how often they ran) and repeating tasks."},
		},
		Tiles: []Tile{
			{Label: "Tasks added again", Agg: "count", Kind: Int, Section: "tasks"},
			{Label: "Payments typed in", Agg: "count", Kind: Int, Section: "money"},
			{Label: "Note patterns", Agg: "count", Kind: Int, Section: "notes"},
			{Label: "Automations on", Agg: "count", Kind: Int, Section: "automated", WhereCol: "status", WhereVal: "on"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "Tasks added again", X: "title", Y: "n", YKind: Int, Section: "tasks", Top: 12}},
		Sort:   "section, n DESC NULLS LAST, title",
		Output: true,
	}
}
