package wide_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// byKey indexes a yearbook's rows by "year/key".
func yearByKey(rows []map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, r := range rows {
		out[wide.Str(r["section"])+"/"+wide.Str(r["key"])] = r
	}
	return out
}

// The apps' fixtures give a yearbook for their year, marked so far.
func TestYearbookFixture(t *testing.T) {
	_, conn := fixtureRun(t, map[string]string{"money.home_currency": "EUR"})
	got := yearByKey(rowsOf(t, conn, `SELECT * FROM an_yearbook`))
	for _, k := range []string{"2026/covers", "2026/books", "2026/notes", "2026/photos", "2026/places", "2026/artist"} {
		if got[k] == nil {
			t.Errorf("no %s in %v", k, got)
		}
	}
	if r := got["2026/books"]; r != nil && (wide.I(r["value"]) != 3 || r["shown"] != "3") {
		t.Errorf("books: %v", r)
	}
	// the Tokyo trip is planned for next year: no year after the newest record
	for k := range got {
		if k > "2027" {
			t.Errorf("a year after the newest record: %s", k)
		}
	}
	if _, ok := got["2027/trips"]; ok {
		t.Error("a planned trip counted")
	}
}

// A year with two books finished (one also in Library under the same
// title, one given up) says "Books finished 2"; money is summed in the home
// currency; a payment dated ahead of every other record makes no year.
func TestYearbookRules(t *testing.T) {
	_, conn := fixtureRun(t, map[string]string{"money.home_currency": "EUR"})
	exec(t, conn, `INSERT INTO bookshelf_books BY NAME SELECT * FROM (VALUES
  ('bookshelf', 'book:101', '2025-03-02', '/books/101', 'Book One', 'read', '2025-03-02'),
  ('bookshelf', 'book:102', '2025-07-01', '/books/102', 'Book Two', 'read', '2025-07-01'),
  ('bookshelf', 'book:103', '', '/books/103', 'Book Three', 'abandoned', NULL)
) v(app, record_id, date, path, title, status, finished_on)`)
	exec(t, conn, `INSERT INTO bookshelf_reads BY NAME SELECT * FROM (VALUES
  ('bookshelf', 'read:101', '2025-02-01', '/books/101', 101, '2025-02-01', '2025-03-02', false),
  ('bookshelf', 'read:102', '2025-06-01', '/books/102', 102, '2025-06-01', '2025-07-01', false),
  ('bookshelf', 'read:103', '2025-04-01', '/books/103', 103, '2025-04-01', '2025-05-01', true)
) v(app, record_id, date, path, book_id, started_on, finished_on, abandoned)`)
	exec(t, conn, `INSERT INTO library_reads BY NAME SELECT * FROM (VALUES
  ('library', 'read:900', '2025-08-01', '/book/900', 900, 'book two ', 'read', '2025-08-01')
) v(app, record_id, date, path, book_id, title, status, finished)`)
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE money_flow AS SELECT * FROM money_flow WHERE false`)
	exec(t, conn, `INSERT INTO money_flow BY NAME SELECT * FROM (VALUES
  ('tx:1', '2025-02-01', 'expense', '/transactions/1', 1000, 1000, 'EUR', 'Shop', ''),
  ('tx:2', '2025-03-01', 'expense', '/transactions/2', 2500, 2500, 'EUR', 'Rent', ''),
  ('tx:3', '2025-03-05', 'income', '/transactions/3', 5000, 5000, 'EUR', 'Work', ''),
  ('tx:4', '2025-03-06', 'transfer', '/transactions/4', 9900, 9900, 'EUR', 'Me', 'a transfer'),
  ('tx:5', '2031-01-01', 'expense', '/transactions/5', 700, 700, 'EUR', 'Later', '')
) v(record_id, date, kind, path, amount, amount_home, currency, payee, left_out)`)
	got := yearByKey(rerun(t, conn, "yearbook"))
	books := got["2025/books"]
	if books == nil || wide.I(books["value"]) != 2 || books["shown"] != "2" || books["title"] != "Books finished" || books["detail"] != "2 read" {
		t.Fatalf("books: %v", books)
	}
	if books["app"] != "bookshelf" || books["path"] != "/books/102" {
		t.Errorf("books open the last one finished: %v", books)
	}
	if spent := got["2025/spent"]; spent == nil || wide.I(spent["value"]) != 3500 || spent["shown"] != "35 EUR" || !strings.Contains(wide.Str(spent["detail"]), "as Money counts them") {
		t.Errorf("spent: %v", spent)
	}
	if earned := got["2025/earned"]; earned == nil || wide.I(earned["value"]) != 5000 {
		t.Errorf("earned: %v", earned)
	}
	for k := range got {
		if strings.HasPrefix(k, "2031/") {
			t.Errorf("a payment ahead of every other record made a year: %s", k)
		}
	}
	if got["2026/covers"] == nil || got["2025/covers"] != nil {
		t.Errorf("only the newest year is so far: %v", got["2026/covers"])
	}
	if r := got["2026/books"]; r == nil || r["latest"] != "books" {
		t.Errorf("the newest year's rows carry their key for the tiles: %v", r)
	}
}

// Health is Tier C: it has its own yearbook, and the yearbook never reads it.
func TestYearbookTiers(t *testing.T) {
	if slices.Contains(model.Apps("an_yearbook"), "health") {
		t.Error("the yearbook reads Health")
	}
	if !slices.Contains(model.Apps("an_yearbook_health"), "health") {
		t.Error("the workouts yearbook does not read Health")
	}
	_, conn := fixtureRun(t, nil)
	n := rowsOf(t, conn, `SELECT count(*) AS n FROM health_workouts WHERE coalesce(date, '') <> ''`)
	rows := yearByKey(rowsOf(t, conn, `SELECT * FROM an_yearbook_health`))
	if wide.I(n[0]["n"]) > 0 {
		found := false
		for k, r := range rows {
			if strings.HasSuffix(k, "/workouts") && wide.I(r["value"]) > 0 {
				found = true
			}
		}
		if !found {
			t.Errorf("Health has %v workouts but no year shows them: %v", n[0]["n"], rows)
		}
	}
}
