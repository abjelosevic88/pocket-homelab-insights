package intake

// Pocket Podcasts: the shows the person follows, the episodes they played
// and how long they listened each day. The app never lists show notes,
// transcripts, feed or media addresses.
func init() {
	Declare(&Spec{
		App:    "podcasts",
		Name:   "Pocket Podcasts",
		AppID:  "pocket-podcasts",
		Reason: "Read the shows you follow, the episodes you played and how long you listened each day (never show notes, transcripts or feed addresses) each night, for your listening",
		Area:   "listening",
		Icon:   "headphones",
		Tables: []TableSpec{
			{Kind: "listen", Name: "listens", Doc: "Listening per episode and day: minutes listened, and whether the episode was finished that day",
				Path: "/episodes/{episode_id}", Date: "day",
				Cols: []Field{
					{Col: "episode_id", From: "episode_id", Type: "BIGINT"},
					{Col: "episode", From: "episode_title"},
					{Col: "show_id", From: "show_id", Type: "BIGINT"},
					{Col: "show_title", From: "show_title"},
					{Col: "source", From: "show_kind"},
					{Col: "minutes", From: "minutes", Type: "DOUBLE"},
					{Col: "seconds", From: "seconds", Type: "BIGINT"},
					{Col: "duration_seconds", From: "duration_seconds", Type: "BIGINT"},
					{Col: "finished", From: "finished", Type: "BOOLEAN"},
					{Col: "started_at", From: "first_at"},
					{Col: "ended_at", From: "last_at"},
				}},
			{Kind: "episode", Name: "episodes", Doc: "Episodes the person played: where they are, how long they listened in all, and when they finished",
				Path: "/episodes/{id}", Date: "last_played_at",
				Cols: []Field{
					{Col: "title", From: "title"},
					{Col: "show_id", From: "show_id", Type: "BIGINT"},
					{Col: "show_title", From: "show_title"},
					{Col: "source", From: "show_kind"},
					{Col: "published", From: "pub_date", Type: "DATE"},
					{Col: "duration_seconds", From: "duration_seconds", Type: "BIGINT"},
					{Col: "position_seconds", From: "position_seconds", Type: "BIGINT"},
					{Col: "listened_minutes", From: "listened_minutes", Type: "DOUBLE"},
					{Col: "plays", From: "play_count", Type: "BIGINT"},
					{Col: "video", From: "is_video", Type: "BOOLEAN"},
					{Col: "finished", From: "finished", Type: "BOOLEAN"},
					{Col: "finished_on", From: "finished_at", Type: "DATE"},
				}},
			{Kind: "show", Name: "shows", Doc: "The shows and YouTube channels the person follows",
				Path: "/podcasts/{id}",
				Cols: []Field{
					{Col: "title", From: "title"},
					{Col: "source", From: "kind"},
					{Col: "author", From: "author"},
					{Col: "language", From: "language"},
					{Col: "categories", From: "categories[]", Type: "LIST"},
					{Col: "favorite", From: "favorite", Type: "BOOLEAN"},
					{Col: "subscribed_on", From: "subscribed_at", Type: "DATE"},
					{Col: "episodes", From: "episode_count", Type: "BIGINT"},
					{Col: "unplayed", From: "unplayed_count", Type: "BIGINT"},
				}},
		},
		View: ViewSpec{Table: "listens", Title: "episode", Fallback: "An episode", Group: "show_title", Group2: "source", Group2Name: "Podcast or YouTube",
			Value: "minutes", Unit: "minutes", Measure: "Minutes listened", GroupTitle: "By show"},
	})
}
