package intake

// Pocket Notes, read through pocket:records: each note's title, folder,
// tags, dates, word and task counts and the types of the files it keeps. The
// app never sends a note's text, nor the names, places or contents of its
// files.
func init() {
	Declare(&Spec{
		App:    "notes",
		Name:   "Pocket Notes",
		AppID:  "pocket-notes",
		Reason: "Read your notes' titles, folders, tags, dates and word counts (never their text or attachments) each night, for notes, decisions and ideas",
		Tier:   "A",
		Icon:   "book",
		Area:   "notes, decisions and ideas",
		Tables: []TableSpec{{
			Kind: "note", Name: "notes", Path: "/note/{id}", Date: "created_at",
			Doc: "Your notes: title, folder, tags, when written and last changed, words and tasks, and how many files of which types they keep (never their text or the files).",
			Cols: []Field{
				{Col: "title", From: "title"},
				{Col: "folder", From: "folder"},
				{Col: "tags", From: "tags[]", Type: "LIST"},
				{Col: "updated", From: "updated_at", Type: "DATE"},
				{Col: "words", From: "words", Type: "BIGINT"},
				{Col: "tasks_open", From: "tasks_open", Type: "BIGINT"},
				{Col: "tasks_done", From: "tasks_done", Type: "BIGINT"},
				{Col: "pinned", From: "pinned", Type: "BOOLEAN"},
				{Col: "favorite", From: "favorite", Type: "BOOLEAN"},
				{Col: "attachments", From: "attachments[].mime", Type: "COUNT"},
				{Col: "attachment_types", From: "attachments[].mime", Type: "LIST"},
			},
		}},
		View: ViewSpec{
			Table: "notes", Title: "title", Fallback: "Untitled note",
			Group: "nullif(folder, '')", Group2: "split_part(tags, ', ', 1)", Group2Name: "By first tag",
			Unit: "count", Measure: "Notes written", GroupTitle: "By folder",
		},
	})
}
