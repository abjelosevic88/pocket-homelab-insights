package intake

// Pocket Reader (feeds and read-later): the articles the person saved, read,
// starred or highlighted (unread feed posts are not sent), their highlights'
// places and the feeds they follow. Reader lists titles, the site and its
// domain, dates, read progress, tags and word counts; never an article's
// text or excerpt, the person's notes, highlights' words or full web
// addresses.
func init() {
	Declare(&Spec{
		App:    "reader",
		Name:   "Pocket Reader",
		AppID:  "pocket-reader",
		Reason: "Read your articles' titles, sites, tags, word counts and when you saved, read and finished them (never their text, your notes or what you highlighted) each night, for your reading habits",
		Area:   "reading",
		Icon:   "rss",
		Tables: []TableSpec{
			{Kind: "article", Name: "articles", Doc: "Articles saved, read, starred or highlighted in Pocket Reader (date: read, else saved, else added).",
				Path: "/a/{id}", Date: "date",
				Cols: []Field{
					{Col: "title", From: "title"},
					{Col: "site", From: "site"},
					{Col: "domain", From: "domain"},
					{Col: "feed_id", From: "feed_id", Type: "BIGINT"},
					{Col: "feed", From: "feed"},
					{Col: "kind", From: "kind"},
					{Col: "status", From: "status"},
					{Col: "saved", From: "saved", Type: "BOOLEAN"},
					{Col: "is_read", From: "read", Type: "BOOLEAN"},
					{Col: "starred", From: "starred", Type: "BOOLEAN"},
					{Col: "archived", From: "archived", Type: "BOOLEAN"},
					{Col: "published_on", From: "published_at", Type: "DATE"},
					{Col: "saved_on", From: "saved_at", Type: "DATE"},
					{Col: "read_on", From: "read_at", Type: "DATE"},
					{Col: "archived_on", From: "archived_at", Type: "DATE"},
					{Col: "progress", From: "progress", Type: "DOUBLE"},
					{Col: "words", From: "words", Type: "BIGINT"},
					{Col: "minutes", From: "minutes", Type: "BIGINT"},
					{Col: "tags", From: "tags[]", Type: "LIST"},
					{Col: "highlights", From: "highlights", Type: "BIGINT"},
					{Col: "lang", From: "lang"},
				}},
			{Kind: "highlight", Name: "highlights", Doc: "Passages highlighted in Pocket Reader (where and when; never the words).",
				Path: "/a/{article_id}", Date: "created_at",
				Cols: []Field{
					{Col: "article_id", From: "article_id", Type: "BIGINT"},
					{Col: "color", From: "color"},
					{Col: "position", From: "position", Type: "DOUBLE"},
				}},
			{Kind: "feed", Name: "feeds", Doc: "Feeds followed in Pocket Reader.",
				Path: "/feed/{id}",
				Cols: []Field{
					{Col: "title", From: "title"},
					{Col: "domain", From: "domain"},
					{Col: "folder", From: "folder"},
					{Col: "kind", From: "kind"},
					{Col: "paused", From: "paused", Type: "BOOLEAN"},
					{Col: "posts", From: "posts", Type: "BIGINT"},
					{Col: "unread", From: "unread", Type: "BIGINT"},
					{Col: "subscribed_on", From: "created_at", Type: "DATE"},
				}},
		},
		View: ViewSpec{Table: "articles", Title: "title", Fallback: "An article", Group: "site", Group2: "status",
			Value: "minutes", Unit: "minutes", LeftOut: "NOT (coalesce(is_read, false) OR coalesce(archived, false))", LeftOutWhy: "not read yet",
			Measure: "Reading time (estimated from word counts)", GroupTitle: "By site", Group2Name: "By status"},
	})
}
