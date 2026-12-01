package intake

// Pocket Day, read through pocket:records: only what Day keeps of its own
// (each written day's mood, tags, pin and word and moment counts; each
// moment's time and kind; what was pinned to a day, by source and id). The
// app never sends the words (highlight, text, a moment's line, a pin's title
// or picture), nor what the other apps knew about a day: Insights reads
// those apps themselves.
func init() {
	Declare(&Spec{
		App:    "day",
		Name:   "Pocket Day",
		AppID:  "pocket-day",
		Reason: "Read your days' mood and tags, how much you wrote and your moments' times and kinds (never your words) each night, to set your mood beside what happened",
		Icon:   "sun",
		Area:   "mood and days",
		Tables: []TableSpec{
			{
				Kind: "day", Name: "days", Path: "/day/{date}", Date: "date",
				Doc: "The days you wrote in your journal: mood (1 rough … 5 great, 0 not set), tags, pinned, where the words came from (user, or habits), how many words and moments (never the words).",
				Cols: []Field{
					{Col: "mood", From: "mood", Type: "BIGINT"},
					{Col: "tags", From: "tags[]", Type: "LIST"},
					{Col: "pinned", From: "pinned", Type: "BOOLEAN"},
					{Col: "origin", From: "origin"},
					{Col: "words", From: "words", Type: "BIGINT"},
					{Col: "moments", From: "moments", Type: "BIGINT"},
					{Col: "updated", From: "updated_at", Type: "DATE"},
				},
			},
			{
				Kind: "moment", Name: "moments", Path: "/day/{date}", Date: "date",
				Doc: "Your moments: the day, the time (HH:MM, '' when unknown) and the kind (note, win, thanks, idea, event); never the line itself.",
				Cols: []Field{
					{Col: "time", From: "time"},
					{Col: "kind", From: "kind"},
				},
			},
			{
				Kind: "pin", Name: "pins", Path: "/day/{date}", Date: "date",
				Doc: "What you pinned to a day: the source (photos, music, places…) and its id there (ref); never its title or picture.",
				Cols: []Field{
					{Col: "source", From: "source"},
					{Col: "ref", From: "ref"},
				},
			},
		},
		View: ViewSpec{
			Table: "days", Title: "date", Fallback: "A day",
			Group:  "CASE mood WHEN 5 THEN 'great' WHEN 4 THEN 'good' WHEN 3 THEN 'okay' WHEN 2 THEN 'meh' WHEN 1 THEN 'rough' ELSE 'no mood' END",
			Group2: "split_part(tags, ', ', 1)", Group2Name: "By first tag",
			Unit: "count", Measure: "Days written", GroupTitle: "By mood",
		},
	})
}
