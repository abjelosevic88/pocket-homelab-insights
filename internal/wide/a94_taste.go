package wide

import "github.com/abjelosevic88/pocket-homelab-insights/internal/model"

// 9.4 Behaviour: the taste model. Per domain, what you go back to most,
// and what is rising or fading: the last 90 days against the year before,
// counted back from the domain's newest record (never from today).

// tasteEvents: one row per thing you did with an item (a listen, a book
// finished, a meal logged, a wish, a piece of clothing, a stay).
const tasteEvents = `ev AS (
  SELECT 'music' AS domain, 'Artist' AS kind, 'music' AS app, artist AS item, date FROM music_listens
  UNION ALL SELECT 'music', 'Genre', 'music', genre, date FROM music_listens
  UNION ALL SELECT 'books', 'Author', 'bookshelf', unnest(string_split(authors, ', ')), finished_on FROM bookshelf_books WHERE coalesce(finished_on, '') <> ''
  UNION ALL SELECT 'books', 'Tag', 'bookshelf', unnest(string_split(tags, ', ')), finished_on FROM bookshelf_books WHERE coalesce(finished_on, '') <> ''
  UNION ALL SELECT 'books', 'Author', 'library', author, substr(finished, 1, 10) FROM library_reads WHERE coalesce(finished, '') <> ''
  UNION ALL SELECT 'audiobooks', 'Author', 'audiobooks', author, date FROM audiobooks_listens
  UNION ALL SELECT 'audiobooks', 'Genre', 'audiobooks', unnest(string_split(genres, ', ')), date FROM audiobooks_listens
  UNION ALL SELECT 'podcasts', 'Show', 'podcasts', show_title, date FROM podcasts_listens
  UNION ALL SELECT 'food', 'Food', 'nutrition', food, date FROM nutrition_entries
  UNION ALL SELECT 'wishes', 'Store', 'wishlist', store, date FROM wishlist_wishes
  UNION ALL SELECT 'wishes', 'Tag', 'wishlist', unnest(string_split(tags, ', ')), date FROM wishlist_wishes
  UNION ALL SELECT 'clothes', 'Colour', 'wardrobe', unnest(string_split(colors, ', ')), coalesce(nullif(bought_on, ''), date) FROM wardrobe_items
  UNION ALL SELECT 'clothes', 'Brand', 'wardrobe', brand, coalesce(nullif(bought_on, ''), date) FROM wardrobe_items
  UNION ALL SELECT 'clothes', 'Kind', 'wardrobe', coalesce(nullif(kind, ''), category), coalesce(nullif(bought_on, ''), date) FROM wardrobe_items
  UNION ALL SELECT 'places', 'Kind of place', 'places', kind, date FROM places_visits WHERE NOT coalesce(planned, false)
  UNION ALL SELECT 'places', 'Kind of place', 'movement', p.category, v.date FROM movement_visits v JOIN movement_places p ON p.record_id = 'place:' || CAST(v.place_id AS VARCHAR)
)`

func init() {
	Register(&Analysis{
		ID: "taste", Name: "Your taste", Area: "9.4",
		Doc:      "What you go back to most in music, books, audiobooks, podcasts, food, wishes, clothes and places, and what is rising or fading lately.",
		Method:   "Each listen, finished book, meal logged, wish, piece of clothing and stay counts once for its artist, genre, author, show, food, store, colour, brand or kind of place (an item with two authors or colours counts for each). Per domain the most frequent items are listed, with every item that is rising or fading: its share of the domain in the last 90 days against its share in the year before that, both counted back from the domain's newest record. Rising: at least 3 times lately and a share 5 points or more higher; fading: at least 3 times in the year before and a share 5 points or more lower. Domains with no records in either period show no trend.",
		Optional: []string{"music", "bookshelf", "library", "audiobooks", "podcasts", "nutrition", "wishlist", "wardrobe", "places", "movement"},
		Steps: []model.Step{{
			Name: "an_taste", Doc: "Per domain, the most frequent artists, genres, authors, shows, foods, stores, colours and kinds of place, and what is rising or fading (taste).",
			Reads: []string{"music_listens", "bookshelf_books", "library_reads", "audiobooks_listens", "podcasts_listens", "nutrition_entries",
				"wishlist_wishes", "wardrobe_items", "places_visits", "movement_visits", "movement_places"},
			SQL: `WITH ` + tasteEvents + `,
e AS (SELECT domain, kind, app, trim(item) AS item, TRY_CAST(substr(date, 1, 10) AS DATE) AS d FROM ev WHERE trim(coalesce(item, '')) <> ''),
anchor AS (SELECT domain, max(d) AS hi FROM e GROUP BY domain),
per AS (
  SELECT e.domain, e.kind, lower(e.item) AS k, mode(e.item) AS title, string_agg(DISTINCT e.app, ', ' ORDER BY e.app) AS apps, count(*) AS total,
    count(*) FILTER (WHERE e.d > a.hi - INTERVAL 90 DAY) AS recent,
    count(*) FILTER (WHERE e.d <= a.hi - INTERVAL 90 DAY AND e.d > a.hi - INTERVAL 455 DAY) AS before,
    strftime(max(e.d), '%Y-%m-%d') AS last
  FROM e JOIN anchor a ON a.domain = e.domain GROUP BY 1, 2, 3
), tot AS (SELECT domain, kind, sum(recent) AS tr, sum(before) AS tb FROM per GROUP BY 1, 2),
t AS (
  SELECT per.*, CASE WHEN tot.tr > 0 THEN per.recent / tot.tr END AS share_recent, CASE WHEN tot.tb > 0 THEN per.before / tot.tb END AS share_before,
    CASE WHEN tot.tr = 0 OR tot.tb = 0 THEN ''
         WHEN per.recent >= 3 AND per.recent / tot.tr - per.before / tot.tb >= 0.05 THEN 'rising'
         WHEN per.before >= 3 AND per.before / tot.tb - per.recent / tot.tr >= 0.05 THEN 'fading'
         ELSE '' END AS trend,
    row_number() OVER (PARTITION BY per.domain, per.kind ORDER BY per.total DESC, per.recent DESC, per.k) AS rank
  FROM per JOIN tot ON tot.domain = per.domain AND tot.kind = per.kind
)
SELECT domain AS section, kind, title, apps, total, recent, before, share_recent, share_before, trend, last, rank
FROM t WHERE rank <= 8 OR trend <> ''`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || kind || '/' || lower(title)", Doc: "one row per item"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "What", Kind: Text},
			{Key: "kind", Label: "Kind", Kind: Text, Wide: true},
			{Key: "total", Label: "All", Kind: Int},
			{Key: "recent", Label: "Last 90 days", Kind: Int},
			{Key: "before", Label: "Year before", Kind: Int},
			{Key: "trend", Label: "Trend", Kind: Text},
			{Key: "last", Label: "Last", Kind: Date},
		},
		Sections: []Section{
			{Key: "music", Title: "Music"},
			{Key: "books", Title: "Books", Doc: "Books finished in Bookshelf and Library."},
			{Key: "audiobooks", Title: "Audiobooks"},
			{Key: "podcasts", Title: "Podcasts"},
			{Key: "food", Title: "Food"},
			{Key: "wishes", Title: "Wishes"},
			{Key: "clothes", Title: "Clothes"},
			{Key: "places", Title: "Places", Doc: "Kinds of place you stay at (Places visits, Movement stays at places with a category)."},
		},
		Tiles: []Tile{
			{Label: "Rising", Agg: "count", Kind: Int, WhereCol: "trend", WhereVal: "rising"},
			{Label: "Fading", Agg: "count", Kind: Int, WhereCol: "trend", WhereVal: "fading"},
			{Label: "Domains", Agg: "distinct", Col: "section", Kind: Int},
		},
		Sort: "section, kind, rank",
	})
}
