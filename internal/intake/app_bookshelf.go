package intake

// Pocket Bookshelf: the reading log. Each book with its authors, status,
// reading dates, rating and pages, and each time through a book (a read).
// Reviews, plan notes, descriptions, quotes, characters and chats are never
// listed by the app. The ISBNs and the Pocket Library book id let a book be
// matched with the same one in Library or Audiobooks.
func init() {
	Declare(&Spec{
		App:    "bookshelf",
		Name:   "Pocket Bookshelf",
		AppID:  "pocket-bookshelf",
		Reason: "Read your books' titles, authors, status, reading dates, ratings and pages (never your reviews, notes, quotes or chats) each night, for your reading over time",
		Area:   "reading",
		Icon:   "book",
		Tables: []TableSpec{
			{Kind: "book", Name: "books", Path: "/books/{id}", Date: "finished_on",
				Doc: "Each book on the shelf, dated by the day it was last read to the end (books not finished have no date).",
				Cols: []Field{
					{Col: "title", From: "title"}, {Col: "subtitle", From: "subtitle"}, {Col: "authors", From: "authors"},
					{Col: "isbn13", From: "isbn13"}, {Col: "isbn10", From: "isbn10"},
					{Col: "pages", From: "pages", Type: "BIGINT"}, {Col: "published", From: "published"}, {Col: "publisher", From: "publisher"},
					{Col: "language", From: "language"}, {Col: "format", From: "format"}, {Col: "tags", From: "tags[]", Type: "LIST"},
					{Col: "series", From: "series"}, {Col: "series_no", From: "series_no"},
					{Col: "status", From: "status"}, {Col: "rating", From: "rating", Type: "DOUBLE"}, {Col: "favorite", From: "favorite", Type: "BOOLEAN"},
					{Col: "current_page", From: "current_page", Type: "BIGINT"},
					{Col: "started_on", From: "started_on", Type: "DATE"}, {Col: "finished_on", From: "finished_on", Type: "DATE"},
					{Col: "read_count", From: "read_count", Type: "BIGINT"}, {Col: "quote_count", From: "quote_count", Type: "BIGINT"},
					{Col: "library_book_id", From: "library_book_id", Type: "BIGINT"},
					{Col: "added_on", From: "created_at", Type: "DATE"}, {Col: "updated_on", From: "updated_at", Type: "DATE"},
				}},
			{Kind: "read", Name: "reads", Path: "/books/{book_id}", Date: "started_on",
				Doc: "Each time through a book: when it was started, finished or given up.",
				Cols: []Field{
					{Col: "book_id", From: "book_id", Type: "BIGINT"},
					{Col: "started_on", From: "started_on", Type: "DATE"}, {Col: "finished_on", From: "finished_on", Type: "DATE"},
					{Col: "abandoned", From: "abandoned", Type: "BOOLEAN"},
				}},
		},
		View: ViewSpec{Table: "books", Title: "title", Fallback: "A book", Group: "authors", Group2: "format", Group2Name: "By format",
			Value: "pages", Unit: "count", Measure: "Pages of the books you finished", GroupTitle: "By author",
			Review: "Books not finished yet have no finish date and are not counted."},
	})
}
