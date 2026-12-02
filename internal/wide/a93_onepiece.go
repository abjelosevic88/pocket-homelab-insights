package wide

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.3 Projects one piece away from moving again: a stalled or blocked
// item matched with something that arrived after it stopped moving.

var a93ArrivalKinds = map[string]string{
	"done": "done", "parcel": "parcel delivered", "article": "article saved", "book": "book finished",
	"audiobook": "audiobook finished", "snippet": "snippet saved", "quicklink": "quicklink saved",
}

func a93OnePiece(ctx context.Context, conn *sql.Conn) error {
	stalled, err := a93Docs(ctx, conn, `SELECT s.app, s.record_id AS id, s.path, s.what AS kind, s.title, s.title || ' ' || coalesce(w.tags, '') AS terms,
  CAST(s.idle_days AS VARCHAR) AS state, s.touched AS day
FROM an_stalled_work s LEFT JOIN a93_work w ON w.app = s.app AND w.record_id = s.record_id
WHERE s.section = 'items'`)
	if err != nil {
		return err
	}
	arrived, err := a93Docs(ctx, conn, `SELECT app, record_id AS id, path, 'done' AS kind, title, title || ' ' || tags AS terms, '' AS state, CAST(done AS VARCHAR) AS day
FROM a93_work WHERE kind IN ('task', 'issue') AND state = 'done'
UNION ALL SELECT 'parcels', record_id, path, 'parcel', coalesce(title, ''), coalesce(title, ''), '', delivered_on
FROM parcels_parcels WHERE coalesce(delivered_on, '') <> '' AND coalesce(direction, '') <> 'out'
UNION ALL SELECT 'reader', record_id, path, 'article', coalesce(title, ''), coalesce(title, '') || ' ' || coalesce(tags, ''), '', coalesce(nullif(saved_on, ''), date)
FROM reader_articles
UNION ALL SELECT 'bookshelf', record_id, path, 'book', coalesce(title, ''), coalesce(title, '') || ' ' || coalesce(tags, ''), '', finished_on
FROM bookshelf_books WHERE coalesce(finished_on, '') <> ''
UNION ALL SELECT 'library', record_id, path, 'book', coalesce(title, ''), coalesce(title, '') || ' ' || coalesce(tags, ''), '', finished
FROM library_books WHERE coalesce(finished, '') <> ''
UNION ALL SELECT 'audiobooks', record_id, path, 'audiobook', coalesce(title, ''), coalesce(title, ''), '', coalesce(nullif(date, ''), finished_at)
FROM audiobooks_finishes
UNION ALL SELECT 'clips', record_id, path, 'snippet', coalesce(name, ''), coalesce(name, ''), '', date FROM clips_snippets
UNION ALL SELECT 'clips', record_id, path, 'quicklink', coalesce(name, ''), coalesce(name, ''), '', date FROM clips_quicklinks`)
	if err != nil {
		return err
	}
	pool := a93NewPool(stalled, arrived)
	end := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := [][]any{}
	for _, s := range stalled {
		hits := pool.later(s, s.Date.AddDate(0, 0, 1), end)
		if len(hits) == 0 {
			continue
		}
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
		b := hits[0]
		label := a93ArrivalKinds[b.Doc.Kind] + ": " + a93Label(b.Doc.Title)
		rows = append(rows, []any{s.App, s.ID, s.Path, s.Title, s.Kind, label, b.Doc.Date.Format("2006-01-02"), b.Score,
			strings.Join(b.Shared, ", "), int64(len(hits)), s.State, a93Refs(hits, 4)})
	}
	return Write(ctx, conn, "a93_one_piece", []Col{{"app", "VARCHAR"}, {"record_id", "VARCHAR"}, {"path", "VARCHAR"}, {"title", "VARCHAR"},
		{"what", "VARCHAR"}, {"best", "VARCHAR"}, {"arrived", "VARCHAR"}, {"score", "DOUBLE"}, {"shared", "VARCHAR"}, {"matches", "BIGINT"},
		{"idle_s", "VARCHAR"}, {"refs_s", "VARCHAR"}}, rows)
}

func a93OnePieceAway() *Analysis {
	return &Analysis{
		ID: "one-piece-away", Name: "One piece away", Area: "9.3",
		Doc:      "Stalled or blocked work that may be ready to move again: something arrived after it stopped that looks like the missing piece, such as a parcel delivered, a task finished, an article saved or a book read.",
		Method:   "One row per stalled item (as Where work stalls finds them) with at least one possible match. A match arrived after the item was last touched: a task or issue done, a parcel delivered (Parcels), an article saved (Reader), a book finished (Bookshelf, Library, Audiobooks), or a snippet or quicklink saved (Clips; the clipboard history itself sends no titles, so copied text cannot be matched). They match when their titles (and tags) share significant words: names are normalised (lower case, accents folded) and compared with the same similarity used for places, people and things, common and filler words left out. Only titles and tags are read, never notes' or articles' text, so this is a list of leads worth a look, not a finding.",
		Optional: []string{"tasks", "projects", "parcels", "reader", "bookshelf", "library", "audiobooks", "clips"},
		Steps: []model.Step{{
			Name: "a93_one_piece", Layer: "joined", Doc: "Stalled items and what arrived later with a title that shares words with them (one piece away).",
			Reads: []string{"an_stalled_work", "a93_work", "parcels_parcels", "reader_articles", "bookshelf_books", "library_books", "audiobooks_finishes", "clips_snippets", "clips_quicklinks"},
			Go:    a93OnePiece,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "app || '/' || record_id", Doc: "one row per stalled item"},
			},
		}, {
			Name: "an_one_piece_away", Doc: "Stalled items with a possible missing piece that arrived later (one piece away).",
			Reads: []string{"a93_one_piece"},
			SQL: `SELECT 'leads' AS section, app, record_id, path, title, what, best, arrived, score, shared, matches,
  TRY_CAST(idle_s AS DOUBLE) AS idle_days, ` + a93RefsList + ` FROM a93_one_piece`,
			Checks: []model.Check{{Kind: model.SameRows, Of: "a93_one_piece", Doc: "one row per stalled item with a lead"}},
		}},
		Columns: []Column{
			{Key: "title", Label: "Stalled item", Kind: Text},
			{Key: "what", Label: "Why it stalled", Kind: Text, Wide: true},
			{Key: "best", Label: "Closest match", Kind: Text, Wide: true},
			{Key: "arrived", Label: "Arrived", Kind: Date},
			{Key: "score", Label: "How alike", Kind: Pct},
			{Key: "matches", Label: "Matches", Kind: Int},
			{Key: "idle_days", Label: "Not moving", Kind: Days},
		},
		Sections: []Section{{Key: "leads", Title: "Possible missing pieces", Doc: "Shared words are a lead, not proof: open both and judge."}},
		Tiles: []Tile{
			{Label: "Stalled items with a lead", Agg: "count", Kind: Int},
			{Label: "Possible matches", Agg: "sum", Col: "matches", Kind: Int},
		},
		Sort:   "score DESC, arrived DESC, title",
		Output: true,
	}
}
