package wide_test

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/measure"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// Today Notes sends no showings: the test is empty, says why, and the
// analysis is not ready.
func TestResurfacingWaits(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	rows := rowsOf(t, conn, `SELECT * FROM an_resurfacing WHERE section = 'test'`)
	if len(rows) != 2 {
		t.Fatalf("%v", rows)
	}
	for _, r := range rows {
		if wide.I(r["n"]) != 0 || !strings.Contains(wide.Str(r["detail"]), "does not send") {
			t.Errorf("%v", r)
		}
	}
	a, _ := wide.ByID("resurfacing")
	rd := measure.Evaluate(a.Need(), measure.Facts{
		Apps: map[string]measure.AppFact{"notes": {App: "notes", Name: "Pocket Notes", Readable: true}},
		Rows: map[string]int64{"an_resurfacing": 3, "notes_notes": 100},
	})
	if rd.State != "not_ready" || !strings.Contains(rd.Missing, "does not yet send which notes it showed") {
		t.Fatalf("%+v", rd)
	}
}

// resurface builds the test step again over the test's own notes and
// showings (the showings step itself would empty them).
func resurface(t *testing.T, conn *sql.Conn) map[string]map[string]any {
	t.Helper()
	a, _ := wide.ByID("resurfacing")
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE an_resurfacing AS `+a.Steps[len(a.Steps)-1].SQL)
	out := map[string]map[string]any{}
	for _, r := range rowsOf(t, conn, `SELECT * FROM an_resurfacing`) {
		out[wide.Str(r["section"])+"/"+wide.Str(r["key"])] = r
	}
	return out
}

func inventNotes(t *testing.T, conn *sql.Conn) {
	// 50 short notes in one folder from January; 15 of the first 25 and 5
	// of the next 25 changed on 10 June; a newer note sets "now".
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE notes_notes AS SELECT * FROM notes_notes WHERE false`)
	exec(t, conn, `INSERT INTO notes_notes BY NAME
SELECT 'notes' AS app, 'note:' || i AS record_id, '2025-01-05' AS date, '/note/' || i AS path, 'Note ' || i AS title, 'A' AS folder,
  CASE WHEN i <= 15 OR i BETWEEN 26 AND 30 THEN '2025-06-10' ELSE '2025-01-05' END AS updated, 50 AS words
FROM range(1, 51) t(i)
UNION ALL SELECT 'notes', 'note:99', '2025-12-01', '/note/99', 'Newest', 'Z', '2025-12-01', 10`)
}

// Shown against held back at random: 15 of 25 against 5 of 25 came back
// within 30 days, a difference unlikely to be chance.
func TestResurfacingHeldBack(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	inventNotes(t, conn)
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE notes_shown_again AS
SELECT 'note:' || i AS record_id, '2025-06-01' AS shown_on, CASE WHEN i <= 25 THEN 'shown' ELSE 'held_back' END AS arm, 'year-1' AS slot FROM range(1, 51) t(i)`)
	got := resurface(t, conn)
	s, h, d := got["test/shown"], got["test/held_back"], got["test/difference"]
	if s == nil || wide.I(s["n"]) != 25 || wide.I(s["back"]) != 15 || wide.F(s["rate"]) != 0.6 {
		t.Fatalf("shown: %v", s)
	}
	if h == nil || h["title"] != "Held back at random" || wide.I(h["n"]) != 25 || wide.I(h["back"]) != 5 {
		t.Fatalf("held back: %v", h)
	}
	if d == nil || wide.F(d["rate"]) < 0.39 || wide.F(d["rate"]) > 0.41 || !strings.Contains(wide.Str(d["detail"]), "Unlikely to be chance") {
		t.Fatalf("difference: %v", d)
	}
	// on their own: 20 of the 50 notes older than 30 days changed after their first month
	if b := got["baseline/all"]; b == nil || wide.I(b["n"]) != 50 || wide.I(b["back"]) != 20 {
		t.Fatalf("baseline: %v", b)
	}
}

// Without a held-back group, each showing is compared with one similar
// note not shown; too few showings say so.
func TestResurfacingMatched(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	inventNotes(t, conn)
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE notes_shown_again AS
SELECT 'note:' || i AS record_id, '2025-06-01' AS shown_on, 'shown' AS arm, 'year-1' AS slot FROM range(1, 4) t(i)`)
	got := resurface(t, conn)
	h, d := got["test/held_back"], got["test/difference"]
	if h == nil || h["title"] != "Similar notes not shown" || wide.I(h["n"]) != 3 {
		t.Fatalf("matched: %v", h)
	}
	if d == nil || !strings.Contains(wide.Str(d["detail"]), "Too few") {
		t.Fatalf("difference: %v", d)
	}
}
