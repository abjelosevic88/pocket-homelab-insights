package intake

// Pocket Files: the metadata of the person's own files in My files (name,
// type, size, the folder inside My files, dates and whether others reach
// it), read through pocket:records. The app lists the 50,000 most recently
// changed files and never sends what is inside a file, where it sits on the
// server's disk or a share link. The id is the file's own address in Files
// (pocket://files/file/<id>), the one other apps attach.
func init() {
	Declare(&Spec{
		App:    "files",
		Name:   "Pocket Files",
		AppID:  "pocket-files",
		Reason: "Read your files' names, types, sizes, folders and dates (never what is in them or your share links) each night, for documents and storage",
		Area:   "Documents and storage",
		Icon:   "folder",
		Tables: []TableSpec{{Kind: "file", Name: "files", Path: "/file/{id}", Date: "modified_at",
			Doc: "Files in My files (the most recently changed 50,000): name, type, size, folder and dates; never their contents",
			Cols: []Field{
				{Col: "name", From: "name"},
				{Col: "mime", From: "mime"},
				{Col: "size_bytes", From: "size", Type: "BIGINT"},
				{Col: "folder", From: "folder"},
				{Col: "created", From: "created_at", Type: "DATE"},
				{Col: "modified_at", From: "modified_at"},
				{Col: "shared", From: "shared", Type: "BOOLEAN"},
			}}},
		View: ViewSpec{Table: "files", Title: "name", Fallback: "(unnamed file)", Group: "folder",
			Group2: "coalesce(nullif(split_part(mime, '/', 1), ''), 'other')", Group2Name: "By type",
			Unit: "count", Measure: "Files changed", GroupTitle: "By folder"},
	})
}
