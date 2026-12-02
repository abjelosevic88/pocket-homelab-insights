package wide

import (
	"context"
	"database/sql"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/match"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.3 From idea to task: notes followed by a task, issue or project with
// the same words, and the weeks a weekly review was skipped.

// a93NoteFollow: every note, whether it reads as an idea or a decision (its
// title, folder or tags say so), and the tasks, issues and projects added
// that day or in the 90 days after whose titles share words with it.
func a93NoteFollow(ctx context.Context, conn *sql.Conn) error {
	notes, err := a93Docs(ctx, conn, `SELECT app, record_id AS id, path, 'note' AS kind, title, title || ' ' || tags AS terms,
  title || ' ' || grp || ' ' || tags AS state, CAST(created AS VARCHAR) AS day
FROM a93_work WHERE kind = 'note'`)
	if err != nil {
		return err
	}
	work, err := a93Docs(ctx, conn, `SELECT app, record_id AS id, path, kind, title, title || ' ' || tags AS terms, state, CAST(created AS VARCHAR) AS day
FROM a93_work WHERE kind IN ('task', 'issue', 'project')`)
	if err != nil {
		return err
	}
	pool := a93NewPool(notes, work)
	rows := [][]any{}
	for _, n := range notes {
		label := " " + match.Normalize(n.State) + " "
		idea := a93Has(label, "idea", "ideas", "ideja", "ideje", "brainstorm")
		decision := a93Has(label, "decision", "decisions", "decided", "decide") || strings.Contains(label, " odluk") || strings.Contains(label, " odluc")
		hits := pool.later(n, n.Date, n.Date.AddDate(0, 0, 90))
		var first any
		var firstTitle string
		var done, open, dropped int64
		if len(hits) > 0 {
			first, firstTitle = a93Days(n.Date, hits[0].Doc.Date), hits[0].Doc.Title
		}
		for _, h := range hits {
			switch h.Doc.State {
			case "done":
				done++
			case "dropped":
				dropped++
			default:
				open++
			}
		}
		rows = append(rows, []any{n.ID, n.Path, n.Title, n.Date.Format("2006-01-02"), idea, decision, int64(len(hits)), first, firstTitle, done, open, dropped, a93Refs(hits, 6)})
	}
	return Write(ctx, conn, "a93_note_follow", []Col{{"record_id", "VARCHAR"}, {"path", "VARCHAR"}, {"title", "VARCHAR"}, {"date", "VARCHAR"},
		{"idea", "BOOLEAN"}, {"decision", "BOOLEAN"}, {"followers", "BIGINT"}, {"first_days", "BIGINT"}, {"first_title", "VARCHAR"},
		{"f_done", "BIGINT"}, {"f_open", "BIGINT"}, {"f_dropped", "BIGINT"}, {"refs_s", "VARCHAR"}}, rows)
}

// a93Has: one of the words is a whole word of s (s is normalised and
// padded with spaces).
func a93Has(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, " "+w+" ") {
			return true
		}
	}
	return false
}

// a93ReviewRe: a note whose title, folder or tags name a weekly review.
const a93ReviewRe = `'(^|[^a-z])(week|weekly|review|reviews|nedeljn[a-z]*|sedmicn[a-z]*|tjedn[a-z]*|pregled[a-z]*)([^a-z]|$)'`

func a93IdeaToTask() *Analysis {
	return &Analysis{
		ID: "idea-to-task", Name: "From idea to task", Area: "9.3",
		Doc:      "How long your ideas take to become tasks: notes followed by a task, issue or project about the same thing, ideas still waiting, and the weeks your weekly review was skipped.",
		Method:   "One row per note followed by work, per idea note still waiting, and per week. Followed: a task, Projects issue or project was added the same day as the note or in the 90 days after, and their titles (and tags) share significant words (normalised, filler words left out); the days count to the first such one. Notes sends titles, folders, tags and dates only, never the text, so an idea written inside a note under another title is not seen, and shared words are a possible link, not proof. Waiting: notes whose title, folder or tags say idea (idea, ideja) with no such follow-up. Weekly reviews: notes whose title, folder or tags say week, weekly, review (or nedeljni, sedmični, tjedni, pregled); every week (ISO weeks, Monday first) from the first one to the week of your newest record is listed, and a week with none counts as missed (the current week is still open). All days count back from the newest date in your tasks, notes and projects.",
		Apps:     []string{"notes"},
		Optional: []string{"tasks", "projects"},
		Steps: []model.Step{{
			Name: "a93_note_follow", Layer: "joined", Doc: "Every note, whether it reads as an idea or a decision, and the tasks, issues and projects added within 90 days that share words with it (from idea to task).",
			Reads: []string{"a93_work"}, Go: a93NoteFollow,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "record_id", Doc: "one row per note"},
				{Kind: model.NonNeg, Col: "coalesce(first_days, 0)", Doc: "work follows a note, never comes before it"},
			},
		}, {
			Name: "an_idea_to_task", Doc: "Notes followed by tasks, ideas waiting, weekly reviews by week (from idea to task).",
			Reads: []string{"a93_note_follow", "a93_work"},
			SQL: `WITH nw AS (SELECT max(newest) AS d FROM a93_work),
med AS (SELECT CAST(median(first_days) AS DOUBLE) AS m FROM a93_note_follow WHERE followers > 0),
rv AS (
  SELECT app, record_id, path, title, created, CAST(date_trunc('week', created) AS DATE) AS wk FROM a93_work
  WHERE kind = 'note' AND created IS NOT NULL AND regexp_matches(lower(strip_accents(title || ' ' || grp || ' ' || tags)), ` + a93ReviewRe + `)
), weeks AS (
  SELECT CAST(unnest(generate_series(CAST((SELECT min(wk) FROM rv) AS TIMESTAMP), CAST(date_trunc('week', (SELECT d FROM nw)) AS TIMESTAMP), INTERVAL 7 DAY)) AS DATE) AS wk
  WHERE (SELECT count(*) FROM rv) > 0 AND (SELECT d FROM nw) IS NOT NULL
)
SELECT 'followed' AS section, 'notes' AS app, record_id, path, title, date, first_title AS what, followers, CAST(first_days AS DOUBLE) AS days,
  (SELECT m FROM med) AS median_days, CASE WHEN idea THEN 'idea' WHEN decision THEN 'decision' ELSE '' END AS status, ` + a93RefsList + `
FROM a93_note_follow WHERE followers > 0
UNION ALL
SELECT 'waiting', 'notes', record_id, path, title, date, 'Idea, no task yet', 0, CAST(date_diff('day', CAST(date AS DATE), (SELECT d FROM nw)) AS DOUBLE),
  NULL, 'idea', CAST([] AS VARCHAR[])
FROM a93_note_follow WHERE idea AND followers = 0
UNION ALL
SELECT 'weeks', '', strftime(w.wk, '%G-W%V'), '', 'Week ' || strftime(w.wk, '%G-W%V'), CAST(w.wk AS VARCHAR),
  CASE WHEN count(rv.record_id) > 0 THEN 'Reviewed' WHEN w.wk = CAST(date_trunc('week', (SELECT d FROM nw)) AS DATE) THEN 'This week, not yet' ELSE 'Missed' END,
  count(rv.record_id), NULL, NULL,
  CASE WHEN count(rv.record_id) > 0 THEN 'done' WHEN w.wk = CAST(date_trunc('week', (SELECT d FROM nw)) AS DATE) THEN 'open' ELSE 'missed' END,
  coalesce(list(rv.app || '|' || rv.path || '|' || replace(rv.title, '|', '/') ORDER BY rv.created) FILTER (WHERE rv.record_id IS NOT NULL), CAST([] AS VARCHAR[]))
FROM weeks w LEFT JOIN rv ON rv.wk = w.wk GROUP BY w.wk`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || record_id", Doc: "one row per note and per week"},
				{Kind: model.NonNeg, Col: "coalesce(days, 0)", Doc: "days are never negative"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Note or week", Kind: Text},
			{Key: "what", Label: "First follow-up", Kind: Text, Wide: true},
			{Key: "date", Label: "Written", Kind: Date},
			{Key: "days", Label: "Days", Kind: Days},
			{Key: "followers", Label: "Follow-ups", Kind: Int},
		},
		Sections: []Section{
			{Key: "followed", Title: "Became work", Doc: "Notes followed by a task, issue or project that shares words with them; days to the first one."},
			{Key: "waiting", Title: "Ideas waiting", Doc: "Notes marked as ideas with no task yet, and how long they have waited."},
			{Key: "weeks", Title: "Weekly reviews", Doc: "Each week since your first weekly review: reviewed, or missed."},
		},
		Tiles: []Tile{
			{Label: "Notes that became work", Agg: "count", Kind: Int, Section: "followed"},
			{Label: "Days to a task, median", Agg: "first", Col: "median_days", Kind: Days, Section: "followed"},
			{Label: "Ideas waiting", Agg: "count", Kind: Int, Section: "waiting"},
			{Label: "Weeks without a review", Agg: "count", Kind: Int, Section: "weeks", WhereCol: "status", WhereVal: "missed"},
		},
		Charts: []Chart{{Kind: "bars", Title: "Reviews per week", X: "record_id", Y: "followers", YKind: Int, Section: "weeks", Top: 26}},
		Sort:   "section, CASE WHEN section = 'weeks' THEN record_id END, days DESC NULLS LAST, title",
		Output: true,
	}
}
