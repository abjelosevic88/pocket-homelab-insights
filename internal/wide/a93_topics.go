package wide

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.3 Topics across notes, reading and listening: words that keep coming
// up together in titles and tags, grouped, with a trend.

const (
	a93TopicsMax    = 40 // topics kept, most documents first
	a93TopicMinDocs = 3  // a word (and a topic) needs this many documents
)

// a93Trend compares the last 90 days with the time before (per day); the
// time before must cover a month at least.
func a93Trend(recent, before int64, daysBefore float64) string {
	switch {
	case daysBefore < 30:
		return "too early to tell"
	case before == 0:
		return "new"
	case recent == 0:
		return "quiet lately"
	}
	r := (float64(recent) / 90) / (float64(before) / daysBefore)
	switch {
	case r >= 1.5:
		return "rising"
	case r <= 0.67:
		return "fading"
	}
	return "steady"
}

func a93Topics(ctx context.Context, conn *sql.Conn) error {
	docs, err := a93Docs(ctx, conn, `SELECT 'notes' AS app, record_id AS id, path, 'note' AS kind, coalesce(title, '') AS title,
  coalesce(title, '') || ' ' || coalesce(tags, '') AS terms, '' AS state, date AS day FROM notes_notes
UNION ALL SELECT 'reader', record_id, path, 'article', coalesce(title, ''), coalesce(title, '') || ' ' || coalesce(tags, ''), '', coalesce(nullif(saved_on, ''), date)
FROM reader_articles
UNION ALL SELECT 'bookshelf', record_id, path, 'book', coalesce(title, ''), coalesce(title, '') || ' ' || coalesce(tags, ''), '',
  coalesce(nullif(finished_on, ''), nullif(started_on, ''), nullif(added_on, ''), date) FROM bookshelf_books
UNION ALL SELECT 'library', record_id, path, 'book', coalesce(title, ''), coalesce(title, '') || ' ' || coalesce(tags, ''), '',
  coalesce(nullif(finished, ''), nullif(last_read, ''), nullif(started, ''), nullif(added, '')) FROM library_books
UNION ALL SELECT 'podcasts', e.record_id, e.path, 'episode', coalesce(e.title, ''), coalesce(e.title, '') || ' ' || coalesce(s.categories, ''), '',
  coalesce(nullif(e.finished_on, ''), e.date)
FROM podcasts_episodes e LEFT JOIN podcasts_shows s ON s.record_id = 'show:' || CAST(e.show_id AS VARCHAR)`)
	if err != nil {
		return err
	}
	cols := []Col{{"title", "VARCHAR"}, {"words", "VARCHAR"}, {"docs", "BIGINT"}, {"notes", "BIGINT"}, {"reader", "BIGINT"}, {"books", "BIGINT"},
		{"podcasts", "BIGINT"}, {"recent", "BIGINT"}, {"before", "BIGINT"}, {"trend", "VARCHAR"}, {"first", "VARCHAR"}, {"last", "VARCHAR"}, {"refs_s", "VARCHAR"}}
	var newest, oldest time.Time
	df := map[string]int{}
	for _, d := range docs {
		if newest.IsZero() || d.Date.After(newest) {
			newest = d.Date
		}
		if oldest.IsZero() || d.Date.Before(oldest) {
			oldest = d.Date
		}
		for _, w := range d.Terms {
			df[w]++
		}
	}
	// words worth a topic: in a few documents, but not in nearly all of them
	most := len(docs) * 3 / 10
	if most < a93TopicMinDocs {
		most = a93TopicMinDocs
	}
	cand := map[string]bool{}
	var order []string
	for w, n := range df {
		if n >= a93TopicMinDocs && n <= most {
			cand[w] = true
			order = append(order, w)
		}
	}
	sort.Slice(order, func(i, j int) bool {
		if df[order[i]] != df[order[j]] {
			return df[order[i]] > df[order[j]]
		}
		return order[i] < order[j]
	})
	// how often two such words share a document
	co := map[[2]string]int{}
	for _, d := range docs {
		var ws []string
		for _, w := range d.Terms {
			if cand[w] {
				ws = append(ws, w)
			}
		}
		for i := range ws {
			for j := i + 1; j < len(ws); j++ {
				a, b := ws[i], ws[j]
				if b < a {
					a, b = b, a
				}
				co[[2]string{a, b}]++
			}
		}
	}
	pair := func(a, b string) int {
		if b < a {
			a, b = b, a
		}
		return co[[2]string{a, b}]
	}
	// greedy: the most used free word seeds a topic and takes up to four
	// free words that share at least two documents and half of the rarer
	// one's documents with it
	used := map[string]bool{}
	type topic struct{ words []string }
	var topics []topic
	for _, seed := range order {
		if used[seed] {
			continue
		}
		used[seed] = true
		t := topic{words: []string{seed}}
		var mates []string
		for _, w := range order {
			if used[w] {
				continue
			}
			c := pair(seed, w)
			m := df[w]
			if df[seed] < m {
				m = df[seed]
			}
			if c >= 2 && float64(c) >= 0.5*float64(m) {
				mates = append(mates, w)
			}
		}
		sort.SliceStable(mates, func(i, j int) bool { return pair(seed, mates[i]) > pair(seed, mates[j]) })
		if len(mates) > 4 {
			mates = mates[:4]
		}
		for _, w := range mates {
			used[w] = true
		}
		t.words = append(t.words, mates...)
		topics = append(topics, t)
	}
	cut := newest.AddDate(0, 0, -90)
	daysBefore := cut.Sub(oldest).Hours() / 24
	type out struct {
		row  []any
		docs int64
	}
	var res []out
	for _, t := range topics {
		in := map[string]bool{}
		for _, w := range t.words {
			in[w] = true
		}
		var hit []a93Doc
		for _, d := range docs {
			for _, w := range d.Terms {
				if in[w] {
					hit = append(hit, d)
					break
				}
			}
		}
		if len(hit) < a93TopicMinDocs {
			continue
		}
		var notes, reader, books, pods, recent, before int64
		first, last := hit[0].Date, hit[0].Date
		for _, d := range hit {
			switch d.App {
			case "notes":
				notes++
			case "reader":
				reader++
			case "podcasts":
				pods++
			default:
				books++
			}
			if d.Date.After(cut) {
				recent++
			} else {
				before++
			}
			if d.Date.Before(first) {
				first = d.Date
			}
			if d.Date.After(last) {
				last = d.Date
			}
		}
		sort.SliceStable(hit, func(i, j int) bool { return hit[i].Date.After(hit[j].Date) })
		var refs []string
		for i, d := range hit {
			if i >= 6 {
				break
			}
			refs = append(refs, d.ref())
		}
		title := t.words
		if len(title) > 3 {
			title = title[:3]
		}
		res = append(res, out{docs: int64(len(hit)), row: []any{strings.Join(title, " · "), strings.Join(t.words, ", "), int64(len(hit)), notes, reader, books, pods,
			recent, before, a93Trend(recent, before, daysBefore), first.Format("2006-01-02"), last.Format("2006-01-02"), strings.Join(refs, "\n")}})
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].docs > res[j].docs })
	if len(res) > a93TopicsMax {
		res = res[:a93TopicsMax]
	}
	rows := make([][]any, len(res))
	for i, r := range res {
		rows[i] = r.row
	}
	return Write(ctx, conn, "a93_topics", cols, rows)
}

func a93TopicsAnalysis() *Analysis {
	return &Analysis{
		ID: "topics", Name: "Topics across notes and reading", Area: "9.3",
		Doc:      "The subjects that keep coming up in your notes, articles, books and podcasts, grouped, with whether each is rising or fading; and the sites you copy from and read most.",
		Method:   "One row per topic and per site. Every note, Reader article, Bookshelf and Library book and podcast episode is one document; its words are its title and tags (for an episode, its show's categories), normalised, with filler words in English and Bosnian/Serbian/Croatian, short words and numbers left out. Notes, Reader and the book apps send titles and tags only, never the text, so a topic is what your titles say. A word in at least three documents (and in under three in ten of them) can start a topic; the most used one takes up to four words that share at least two documents and half of the rarer word's documents with it. A topic's documents are those with any of its words. Dated by: a note's day, an article's day saved, a book's day finished (else started, else added), an episode's day finished (else listened). Rising or fading: documents per day in the last 90 days against the time before (needs a month before them), counted from the newest document, not from today. Sites: Clips sends only the site of a copied link (never what was copied), counted with Reader's sites. All of this stays on your server; an app you set to Tier C makes the whole result Tier C.",
		Optional: []string{"notes", "reader", "bookshelf", "library", "podcasts", "clips"},
		Steps: []model.Step{{
			Name: "a93_topics", Layer: "joined", Doc: "Words that keep coming up together in titles and tags of notes, articles, books and podcast episodes, grouped into topics (topics).",
			Reads: []string{"notes_notes", "reader_articles", "bookshelf_books", "library_books", "podcasts_episodes", "podcasts_shows"},
			Go:    a93Topics,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "words", Doc: "no topic twice"},
				{Kind: model.NonNeg, Col: "docs - notes - reader - books - podcasts", Doc: "each document counts for one app"},
			},
		}, {
			Name: "an_topics", Doc: "Topics across notes, reading and listening, and the sites copied from and read (topics).",
			Reads: []string{"a93_topics", "clips_clips", "reader_articles"},
			SQL: `WITH s AS (
  SELECT regexp_replace(lower(domain), '^www\.', '') AS site, 'clips' AS app, TRY_CAST(date AS DATE) AS d FROM clips_clips WHERE coalesce(domain, '') <> ''
  UNION ALL
  SELECT regexp_replace(lower(coalesce(nullif(domain, ''), site)), '^www\.', ''), 'reader', TRY_CAST(coalesce(nullif(saved_on, ''), date) AS DATE)
  FROM reader_articles WHERE coalesce(nullif(domain, ''), site, '') <> ''
), sn AS (SELECT max(d) AS d, min(d) AS o FROM s),
per AS (
  SELECT site, count(*) AS docs, count(*) FILTER (WHERE app = 'clips') AS clips, count(*) FILTER (WHERE app = 'reader') AS reader,
    count(*) FILTER (WHERE d > (SELECT d FROM sn) - INTERVAL 90 DAY) AS recent, count(*) FILTER (WHERE NOT (d > (SELECT d FROM sn) - INTERVAL 90 DAY) OR d IS NULL) AS before,
    CAST(min(d) AS VARCHAR) AS first, CAST(max(d) AS VARCHAR) AS last
  FROM s GROUP BY site ORDER BY docs DESC, site LIMIT 30
), days AS (SELECT date_diff('day', (SELECT o FROM sn), CAST((SELECT d FROM sn) - INTERVAL 90 DAY AS DATE)) AS b)
SELECT 'topics' AS section, title, words, docs, notes, reader, books, podcasts, CAST(0 AS BIGINT) AS clips, recent, before, trend, first, last, ` + a93RefsList + `
FROM a93_topics
UNION ALL
SELECT 'sites', site, '', docs, 0, reader, 0, 0, clips, recent, before,
  CASE WHEN (SELECT b FROM days) < 30 THEN 'too early to tell' WHEN before = 0 THEN 'new' WHEN recent = 0 THEN 'quiet lately'
       WHEN (recent / 90.0) / (before / (SELECT b FROM days)) >= 1.5 THEN 'rising'
       WHEN (recent / 90.0) / (before / (SELECT b FROM days)) <= 0.67 THEN 'fading' ELSE 'steady' END,
  first, last, CAST([] AS VARCHAR[])
FROM per`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || title || '/' || words", Doc: "one row per topic and site"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Topic or site", Kind: Text},
			{Key: "words", Label: "Words", Kind: Text, Wide: true},
			{Key: "docs", Label: "Items", Kind: Int},
			{Key: "notes", Label: "Notes", Kind: Int},
			{Key: "reader", Label: "Articles", Kind: Int},
			{Key: "books", Label: "Books", Kind: Int},
			{Key: "podcasts", Label: "Episodes", Kind: Int},
			{Key: "clips", Label: "Copied", Kind: Int},
			{Key: "recent", Label: "Last 90 days", Kind: Int},
			{Key: "trend", Label: "Trend", Kind: Text},
			{Key: "last", Label: "Last", Kind: Date},
		},
		Sections: []Section{
			{Key: "topics", Title: "Topics", Doc: "Words that keep coming up together in your titles and tags; the items are the ones using any of them."},
			{Key: "sites", Title: "Sites", Doc: "The sites you copy links from (Clips) and save articles from (Reader), most first."},
		},
		Tiles: []Tile{
			{Label: "Topics", Agg: "count", Kind: Int, Section: "topics"},
			{Label: "Rising", Agg: "count", Kind: Int, Section: "topics", WhereCol: "trend", WhereVal: "rising"},
			{Label: "Sites", Agg: "count", Kind: Int, Section: "sites"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "Biggest topics", X: "title", Y: "docs", YKind: Int, Section: "topics", Top: 12}},
		Sort:   "section DESC, docs DESC, title",
		Output: true,
	}
}
