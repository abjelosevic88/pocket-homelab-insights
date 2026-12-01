package intake

// Pocket Audiobooks: the books the person listened to, finished or lined up,
// each listening session (book, day, minutes) and each finished book. The
// app never lists descriptions, bookmarks or their notes, media files or
// paths, devices or Audiobookshelf ids.
func init() {
	Declare(&Spec{
		App:    "audiobooks",
		Name:   "Pocket Audiobooks",
		AppID:  "pocket-audiobooks",
		Reason: "Read the audiobooks you listened to, for how long each day and the ones you finished (never descriptions, bookmarks or files) each night, for your listening",
		Area:   "listening",
		Icon:   "headphones",
		Tables: []TableSpec{
			{Kind: "listen", Name: "listens", Doc: "Listening sessions: which book, the day, when it started and the minutes listened",
				Path: "/book/{book_id}", Date: "day",
				Cols: []Field{
					{Col: "book_id", From: "book_id"},
					{Col: "title", From: "title"},
					{Col: "author", From: "author"},
					{Col: "narrator", From: "narrator"},
					{Col: "series", From: "series"},
					{Col: "genres", From: "genres[]", Type: "LIST"},
					{Col: "started_at", From: "started_at"},
					{Col: "ended_at", From: "updated_at"},
					{Col: "minutes", From: "minutes", Type: "DOUBLE"},
					{Col: "source", From: "source"},
				}},
			{Kind: "finish", Name: "finishes", Doc: "Books the person finished, and when",
				Path: "/book/{book_id}", Date: "day",
				Cols: []Field{
					{Col: "book_id", From: "book_id"},
					{Col: "title", From: "title"},
					{Col: "author", From: "author"},
					{Col: "finished_at", From: "finished_at"},
					{Col: "duration_minutes", From: "duration_minutes", Type: "DOUBLE"},
				}},
			{Kind: "book", Name: "books", Doc: "Books the person listened to, finished or lined up next: length, minutes listened in all, sessions and when they finished",
				Path: "/book/{id}",
				Cols: []Field{
					{Col: "title", From: "title"},
					{Col: "author", From: "author"},
					{Col: "narrator", From: "narrator"},
					{Col: "series", From: "series"},
					{Col: "genres", From: "genres[]", Type: "LIST"},
					{Col: "duration_minutes", From: "duration_minutes", Type: "DOUBLE"},
					{Col: "listened_minutes", From: "listened_minutes", Type: "DOUBLE"},
					{Col: "sessions", From: "sessions", Type: "BIGINT"},
					{Col: "first_listened", From: "first_listened_at", Type: "DATE"},
					{Col: "last_listened", From: "last_listened_at", Type: "DATE"},
					{Col: "finished", From: "finished", Type: "BOOLEAN"},
					{Col: "finished_on", From: "finished_at", Type: "DATE"},
					{Col: "times_finished", From: "times_finished", Type: "BIGINT"},
					{Col: "up_next", From: "up_next", Type: "BOOLEAN"},
				}},
		},
		View: ViewSpec{Table: "listens", Title: "title", Fallback: "An audiobook", Group: "author", Group2: "series", Group2Name: "Series",
			Value: "minutes", Unit: "minutes", Measure: "Minutes listened", GroupTitle: "By author"},
	})
}
