package wide

import (
	"context"
	"database/sql"
	"sort"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.3 Which reading and listening changes your work: books, articles and
// episodes finished, and the notes, tasks and projects that followed with
// the same words.

var a93FinishedKinds = map[string]string{"book": "Book finished", "audiobook": "Audiobook finished", "article": "Article read", "episode": "Episode finished"}

var a93SourceNames = map[string]string{"bookshelf": "Bookshelf", "library": "Library", "audiobooks": "Audiobooks", "reader": "Reader", "podcasts": "Podcasts"}

func a93ReadingToWork(ctx context.Context, conn *sql.Conn) error {
	fin, err := a93Docs(ctx, conn, `SELECT 'bookshelf' AS app, record_id AS id, path, 'book' AS kind, coalesce(title, '') AS title,
  coalesce(title, '') || ' ' || coalesce(tags, '') AS terms, '' AS state, finished_on AS day FROM bookshelf_books WHERE coalesce(finished_on, '') <> ''
UNION ALL SELECT 'library', record_id, path, 'book', coalesce(title, ''), coalesce(title, '') || ' ' || coalesce(tags, ''), '', finished
FROM library_books WHERE coalesce(finished, '') <> ''
UNION ALL SELECT 'audiobooks', record_id, path, 'audiobook', coalesce(title, ''), coalesce(title, ''), '', coalesce(nullif(date, ''), finished_at)
FROM audiobooks_finishes
UNION ALL SELECT 'reader', record_id, path, 'article', coalesce(title, ''), coalesce(title, '') || ' ' || coalesce(tags, ''), '', read_on
FROM reader_articles WHERE coalesce(read_on, '') <> ''
UNION ALL SELECT 'podcasts', record_id, path, 'episode', coalesce(title, ''), coalesce(title, ''), '', finished_on
FROM podcasts_episodes WHERE coalesce(finished_on, '') <> ''`)
	if err != nil {
		return err
	}
	work, err := a93Docs(ctx, conn, `SELECT app, record_id AS id, path, kind, title, title || ' ' || tags AS terms, state, CAST(created AS VARCHAR) AS day
FROM a93_work WHERE kind IN ('note', 'task', 'issue', 'project')`)
	if err != nil {
		return err
	}
	pool := a93NewPool(fin, work)
	rows := [][]any{}
	type tally struct{ finished, matched int64 }
	per := map[string]*tally{}
	for _, f := range fin {
		t := per[f.App]
		if t == nil {
			t = &tally{}
			per[f.App] = t
		}
		t.finished++
		hits := pool.later(f, f.Date, f.Date.AddDate(0, 0, 60))
		if len(hits) == 0 {
			continue
		}
		t.matched++
		rows = append(rows, []any{"matched", f.App, f.Path, f.Title, a93FinishedKinds[f.Kind], f.Date.Format("2006-01-02"), int64(1), int64(len(hits)),
			a93Days(f.Date, hits[0].Doc.Date), a93Label(hits[0].Doc.Title), a93Refs(hits, 6)})
	}
	apps := make([]string, 0, len(per))
	for a := range per {
		apps = append(apps, a)
	}
	sort.Strings(apps)
	for _, a := range apps {
		t := per[a]
		rows = append(rows, []any{"apps", "", "", a93SourceNames[a], "Finished, and followed by work", nil, t.finished, t.matched, nil, "", ""})
	}
	return Write(ctx, conn, "a93_reading", []Col{{"section", "VARCHAR"}, {"app", "VARCHAR"}, {"path", "VARCHAR"}, {"title", "VARCHAR"}, {"what", "VARCHAR"},
		{"date", "VARCHAR"}, {"finished", "BIGINT"}, {"matches", "BIGINT"}, {"days", "BIGINT"}, {"best", "VARCHAR"}, {"refs_s", "VARCHAR"}}, rows)
}

func a93ReadingToWorkAnalysis() *Analysis {
	return &Analysis{
		ID: "reading-to-work", Name: "Reading that turned into work", Area: "9.3",
		Doc:      "Books, articles and podcast episodes you finished that were followed by a note, task or project about the same thing within two months: the reading and listening that changes what you do.",
		Method:   "One row per finished item followed by work, and per app. Finished: a Bookshelf or Library book's day finished, an Audiobooks finish, a Reader article's day read, a podcast episode's day finished. Followed by work: a note, task, Projects issue or project added that day or in the 60 days after whose title (and tags) shares significant words with the item's title (and tags), normalised, filler words left out; days count to the first one. Only titles and tags are read (Notes and Reader never send text; Clips sends no titles, so copied text cannot be matched). Shared words are a possible link, not proof that the reading led to the work.",
		Optional: []string{"bookshelf", "library", "audiobooks", "reader", "podcasts", "notes", "tasks", "projects"},
		Steps: []model.Step{{
			Name: "a93_reading", Layer: "joined", Doc: "Finished books, articles and episodes, and the notes, tasks and projects added within 60 days that share words with them (reading that turned into work).",
			Reads: []string{"bookshelf_books", "library_books", "audiobooks_finishes", "reader_articles", "podcasts_episodes", "a93_work"},
			Go:    a93ReadingToWork,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || app || '/' || path || '/' || title", Doc: "one row per finished item and per app"},
				{Kind: model.NonNeg, Col: "coalesce(days, 0)", Doc: "work comes after the reading"},
			},
		}, {
			Name: "an_reading_to_work", Doc: "Reading and listening followed by work about the same thing (reading that turned into work).",
			Reads: []string{"a93_reading"},
			SQL: `SELECT section, app, path, title, what, date, finished, matches, CAST(days AS DOUBLE) AS days, best,
  CASE WHEN section = 'apps' THEN matches / nullif(finished, 0) END AS share, ` + a93RefsList + ` FROM a93_reading`,
			Checks: []model.Check{{Kind: model.SameRows, Of: "a93_reading", Doc: "one row per finished item and per app"}},
		}},
		Columns: []Column{
			{Key: "title", Label: "Finished", Kind: Text},
			{Key: "what", Label: "What", Kind: Text, Wide: true},
			{Key: "best", Label: "First work after it", Kind: Text, Wide: true},
			{Key: "date", Label: "Finished on", Kind: Date},
			{Key: "finished", Label: "Finished", Kind: Int},
			{Key: "matches", Label: "Followed by", Kind: Int},
			{Key: "share", Label: "Share", Kind: Pct},
			{Key: "days", Label: "Days to work", Kind: Days},
		},
		Sections: []Section{
			{Key: "matched", Title: "Turned into work", Doc: "Each finished item followed within 60 days by a note, task or project that shares words with it."},
			{Key: "apps", Title: "By app", Doc: "How many finished items each app had, and how many were followed by work."},
		},
		Tiles: []Tile{
			{Label: "Finished", Agg: "sum", Col: "finished", Kind: Int, Section: "apps"},
			{Label: "Followed by work", Agg: "count", Kind: Int, Section: "matched"},
			{Label: "Days to work, average", Agg: "avg", Col: "days", Kind: Days, Section: "matched"},
		},
		Charts: []Chart{},
		Sort:   "section DESC, date DESC NULLS LAST, finished DESC, title",
		Output: true,
	}
}
