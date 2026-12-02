package wide

import "github.com/abjelosevic88/pocket-homelab-insights/internal/model"

// 9.7 Measuring other apps' features: does showing old notes again lead to
// using them more, tested fairly.
//
// Pocket Notes shows old notes again on its Today page ("On this day": the
// daily note from a week, a month and one to five years before). It works
// that list out each time the page opens and keeps no record of it, and its
// records route (pocket:records, kind "note") sends only titles, folders,
// tags, dates, word and task counts, pinned and favourite. So Insights
// cannot know which notes were shown, or when.
//
// The test is built here over what exists, so it runs the day Notes sends
// it: notes_shown_again is where Notes' showings land (one row per note
// shown or held back, per day). Until then it is empty and the analysis is
// not ready, saying so; the baseline (how often notes come back on their
// own) is worked out already.
//
// What Notes would need (records schema 2): a record kind "shown" with
// fields id, note_id, shown_on (the day), slot ("week", "month", "year-1"…)
// and held_back (true when Notes picked the note but, at random, did not
// show it: about one in three, chosen per note and day), written when Today
// is worked out; and opened_at on "note" for an "opened" outcome. Insights
// would then read it as notes_shown (record_id = "note:" || note_id).

const resurfacingSQL = `WITH newest AS (SELECT max(greatest(coalesce(date, ''), coalesce(updated, ''))) AS d FROM notes_notes),
nt AS (
  SELECT record_id, path, coalesce(nullif(title, ''), 'Untitled note') AS title, coalesce(folder, '') AS folder, date AS created,
    coalesce(nullif(updated, ''), date) AS updated,
    CASE WHEN coalesce(words, 0) < 100 THEN 0 WHEN words < 500 THEN 1 ELSE 2 END AS size
  FROM notes_notes WHERE coalesce(date, '') <> ''
),
ev AS (
  SELECT s.record_id, s.shown_on, s.arm FROM notes_shown_again s, newest
  WHERE coalesce(s.shown_on, '') <> '' AND CAST(s.shown_on AS DATE) <= CAST(newest.d AS DATE) - INTERVAL 30 DAY
),
held AS (SELECT count(*) AS k FROM ev WHERE arm = 'held_back'),
shown AS (SELECT ev.record_id, ev.shown_on, nt.folder, nt.size, substr(nt.created, 1, 4) AS cy FROM ev JOIN nt USING (record_id) WHERE ev.arm = 'shown'),
matched AS (
  SELECT m.record_id, s.shown_on FROM shown s
  JOIN nt m ON m.folder = s.folder AND m.size = s.size AND substr(m.created, 1, 4) = s.cy AND m.record_id <> s.record_id AND m.created < s.shown_on
  WHERE (SELECT k FROM held) = 0
    AND NOT EXISTS (SELECT 1 FROM notes_shown_again x WHERE x.record_id = m.record_id AND coalesce(x.shown_on, '') <> ''
      AND abs(date_diff('day', CAST(x.shown_on AS DATE), CAST(s.shown_on AS DATE))) <= 30)
  QUALIFY row_number() OVER (PARTITION BY s.record_id, s.shown_on ORDER BY hash(m.record_id || s.shown_on), m.record_id) = 1
),
arms AS (
  SELECT 'shown' AS arm, record_id, shown_on FROM ev WHERE arm = 'shown'
  UNION ALL SELECT 'held_back', record_id, shown_on FROM ev WHERE arm = 'held_back'
  UNION ALL SELECT 'held_back', record_id, shown_on FROM matched
),
per AS (
  SELECT a.arm, count(*) AS n,
    count(*) FILTER (WHERE nt.updated > a.shown_on AND CAST(nt.updated AS DATE) <= CAST(a.shown_on AS DATE) + INTERVAL 30 DAY) AS back,
    count(*) FILTER (WHERE nt.updated > a.shown_on) AS back_any,
    (list(` + "'notes|' || nt.path || '|' || replace(nt.title, '|', '/')" + ` ORDER BY a.shown_on DESC)
      FILTER (WHERE nt.updated > a.shown_on AND CAST(nt.updated AS DATE) <= CAST(a.shown_on AS DATE) + INTERVAL 30 DAY))[1:5] AS refs
  FROM arms a JOIN nt ON nt.record_id = a.record_id GROUP BY a.arm
),
cmp AS (
  SELECT s.n AS n1, s.back AS b1, h.n AS n2, h.back AS b2, s.back / s.n AS r1, h.back / h.n AS r2,
    (s.back + h.back) / (s.n + h.n) AS pp
  FROM per s, per h WHERE s.arm = 'shown' AND h.arm = 'held_back'
),
old AS (
  SELECT nt.*, nt.updated > strftime(CAST(nt.created AS DATE) + INTERVAL 30 DAY, '%Y-%m-%d') AS back
  FROM nt, newest WHERE CAST(nt.created AS DATE) <= CAST(newest.d AS DATE) - INTERVAL 30 DAY
),
bf AS (
  SELECT folder, count(*) AS n, count(*) FILTER (WHERE back) AS back,
    (list(` + "'notes|' || path || '|' || replace(title, '|', '/')" + ` ORDER BY updated DESC) FILTER (WHERE back))[1:3] AS refs
  FROM old GROUP BY folder
)
SELECT 'test' AS section, t.ord, t.arm AS key,
  CASE WHEN t.arm = 'shown' THEN 'Shown again' WHEN (SELECT k FROM held) > 0 THEN 'Held back at random' ELSE 'Similar notes not shown' END AS title,
  coalesce(p.n, 0) AS n, coalesce(p.back, 0) AS back, p.back / nullif(p.n, 0) AS rate, p.back_any / nullif(p.n, 0) AS rate_any,
  CASE WHEN (SELECT count(*) FROM notes_shown_again) = 0 THEN 'Waiting: Pocket Notes does not send which notes it showed you yet.'
       WHEN coalesce(p.n, 0) = 0 THEN 'No showings 30 days old yet.'
       ELSE format('{:,} of {:,} changed within 30 days; {:,} at some point since.', p.back, p.n, p.back_any) END AS detail,
  coalesce(p.refs, CAST([] AS VARCHAR[])) AS refs, '' AS app, '' AS path
FROM (VALUES ('shown', 1), ('held_back', 2)) t(arm, ord) LEFT JOIN per p ON p.arm = t.arm
UNION ALL BY NAME
SELECT 'test' AS section, 3 AS ord, 'difference' AS key, 'Difference' AS title, r1 - r2 AS rate,
  CASE WHEN n1 < 20 OR n2 < 20 THEN 'Too few to tell: at least 20 showings in each group are needed.'
       WHEN pp IN (0, 1) THEN 'No difference: both groups came back alike.'
       WHEN abs(r1 - r2) / sqrt(pp * (1 - pp) * (1.0 / n1 + 1.0 / n2)) >= 1.96 THEN 'Unlikely to be chance (95 %).'
       ELSE 'Could well be chance.' END AS detail,
  CAST([] AS VARCHAR[]) AS refs, '' AS app, '' AS path
FROM cmp
UNION ALL BY NAME
SELECT 'baseline' AS section, 10 AS ord, 'all' AS key, 'All notes' AS title, count(*) AS n, count(*) FILTER (WHERE back) AS back,
  count(*) FILTER (WHERE back) / count(*) AS rate, 'Notes older than 30 days changed again after their first month.' AS detail,
  CAST([] AS VARCHAR[]) AS refs, '' AS app, '' AS path
FROM old HAVING count(*) > 0
UNION ALL BY NAME
SELECT * FROM (
  SELECT 'baseline' AS section, 11 AS ord, 'folder:' || folder AS key, coalesce(nullif(folder, ''), 'Top of Notes') AS title, n, back, back / n AS rate,
    '' AS detail, refs, '' AS app, '' AS path
  FROM bf ORDER BY n DESC, folder LIMIT 12
)`

func init() {
	Register(&Analysis{
		ID: "resurfacing", Name: "Do old notes shown again get used", Area: "9.7",
		Doc:     "A fair test of whether Pocket Notes showing you old notes again (On this day) makes you go back to them: notes shown against similar notes held back. Not possible yet: Pocket Notes does not send which notes it showed you, or when.",
		Method:  "Each showing is a note Notes put in front of you on a day. The comparison group is the notes Notes held back at random on the same day when it sends them; until then, one similar note per showing (same folder, made the same year, about as long, not shown within 30 days). Came back: the note was changed within 30 days of the day it was shown, by its last-changed date (Notes sends only the last change, so a note changed again later counts only as changed since; both groups are measured the same way). Only showings at least 30 days before your newest note count. The difference is tested with a plain two-group test once each group has 20 showings. Meanwhile: how often notes older than 30 days are changed again after their first month, overall and by folder.",
		Caveat:  "Notes does not send which notes it showed you yet, so the test is empty; the baseline below is how often notes come back on their own.",
		Apps:    []string{"notes"},
		MinRows: map[string]int{"notes_shown_again": 1, "an_resurfacing": 1},
		Steps: []model.Step{
			{
				Name: "notes_shown_again", Layer: "joined",
				Doc:   "The notes Pocket Notes showed again (On this day) or held back at random, by day. Empty: Notes does not send these yet.",
				Reads: []string{"notes_notes"},
				SQL: `SELECT CAST(NULL AS VARCHAR) AS record_id, CAST(NULL AS VARCHAR) AS shown_on, CAST(NULL AS VARCHAR) AS arm, CAST(NULL AS VARCHAR) AS slot
FROM notes_notes WHERE false`,
			},
			{
				Name: "an_resurfacing", Doc: "Notes shown again against similar notes held back: how many came back within 30 days, and the baseline by folder (do old notes shown again get used).",
				Reads: []string{"notes_notes", "notes_shown_again"},
				SQL:   resurfacingSQL,
				Checks: []model.Check{
					{Kind: model.Unique, Col: "section || '/' || key", Doc: "one row per group"},
					{Kind: model.NonNeg, Col: "back", Doc: "counts are never negative"},
				},
			},
		},
		Columns: []Column{
			{Key: "title", Label: "Group", Kind: Text},
			{Key: "detail", Label: "More", Kind: Text, Wide: true},
			{Key: "n", Label: "Notes", Kind: Int},
			{Key: "back", Label: "Came back", Kind: Int},
			{Key: "rate", Label: "Share", Kind: Pct},
		},
		Sections: []Section{
			{Key: "test", Title: "Shown again vs not", Doc: "Came back: changed within 30 days of the day it was shown (or held back)."},
			{Key: "baseline", Title: "On their own", Doc: "How often notes older than 30 days are changed again after their first month."},
		},
		Tiles: []Tile{
			{Label: "Shown again, came back", Agg: "max", Col: "rate", Kind: Pct, WhereCol: "key", WhereVal: "shown"},
			{Label: "Not shown, came back", Agg: "max", Col: "rate", Kind: Pct, WhereCol: "key", WhereVal: "held_back"},
			{Label: "On their own", Agg: "max", Col: "rate", Kind: Pct, WhereCol: "key", WhereVal: "all"},
		},
		Sort: "section DESC, ord, n DESC, title",
	})
}
