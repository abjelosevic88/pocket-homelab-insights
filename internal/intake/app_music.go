package intake

// Pocket Music: what the person listened to (song, artist, album, genre,
// when, how long), the songs they loved and their smart playlists. For the
// taste model and life chapters. Never devices, file paths, lyrics or
// playlist descriptions.
func init() {
	Declare(&Spec{
		App: "music", Name: "Pocket Music", AppID: "pocket-music",
		Reason: "Read what you listened to (song, artist, album, genre, when and how long), the songs you loved and your smart playlists' names (never devices, files or lyrics) each night, for your taste and life chapters",
		Area:   "Taste model",
		Tier:   "A",
		Icon:   "music",
		Tables: []TableSpec{
			{Kind: "listen", Name: "listens", Doc: "Every play, one row per listen",
				Path: "/history", Date: "played_at",
				Cols: []Field{
					{Col: "song_id", From: "song_id"},
					{Col: "title", From: "title"},
					{Col: "artist", From: "artist"},
					{Col: "artist_id", From: "artist_id"},
					{Col: "album", From: "album"},
					{Col: "album_id", From: "album_id"},
					{Col: "genre", From: "genre"},
					{Col: "duration_s", From: "duration", Type: "BIGINT"},
					{Col: "played_at", From: "played_at"},
					{Col: "ms_played", From: "ms_played", Type: "BIGINT"},
					{Col: "source", From: "source"},
				}},
			{Kind: "favourite", Name: "favourites", Doc: "Songs you loved", Prefix: "song:",
				Path: "/albums/{album_id}", Date: "starred_at",
				Cols: []Field{
					{Col: "title", From: "title"},
					{Col: "artist", From: "artist"},
					{Col: "artist_id", From: "artist_id"},
					{Col: "album", From: "album"},
					{Col: "album_id", From: "album_id"},
					{Col: "genre", From: "genre"},
					{Col: "year", From: "year", Type: "BIGINT"},
					{Col: "duration_s", From: "duration", Type: "BIGINT"},
					{Col: "rating", From: "rating", Type: "BIGINT"},
				}},
			{Kind: "playlist", Name: "playlists", Doc: "Your smart playlists", Prefix: "smart:",
				Path: "/smart/{id}", Date: "created_at",
				Cols: []Field{
					{Col: "name", From: "name"},
					{Col: "song_count", From: "song_count", Type: "BIGINT"},
					{Col: "duration_s", From: "duration", Type: "BIGINT"},
					{Col: "refreshed", From: "refreshed_at", Type: "DATE"},
				}},
		},
		View: ViewSpec{Table: "listens", Title: "title", Fallback: "(unknown song)", Group: "artist", Group2: "genre", Group2Name: "Genre",
			Unit: "count", Measure: "Plays", GroupTitle: "Artist"},
	})
}
