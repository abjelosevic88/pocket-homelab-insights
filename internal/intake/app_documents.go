package intake

// Pocket Documents (stage 7): each document's metadata only, through the
// route that filters at the source (pocket:records). The app lists the
// title, type, correspondent, dates, tags, page count, mime type, size and
// the amount of its money field; never the text read from it (OCR), its
// notes or the file.
func init() {
	Declare(&Spec{
		App:    "documents",
		Name:   "Pocket Documents",
		AppID:  "pocket-documents",
		Reason: "Read your documents' titles, types, correspondents, dates, tags, page counts, sizes and amounts (never their text, notes or files) each night, for your paperwork and what it says you paid",
		Area:   "Documents and storage",
		Icon:   "file-text",
		Tables: []TableSpec{{
			Kind: "document", Name: "documents", Path: "/documents/{id}", Date: "created",
			Doc: "Your documents in Pocket Documents: title, type, correspondent, tags, pages, file type and size, and the amount of a money field (never their text, notes or files).",
			Cols: []Field{
				{Col: "title", From: "title"},
				{Col: "document_type", From: "document_type"},
				{Col: "correspondent", From: "correspondent"},
				{Col: "tags", From: "tags[]", Type: "LIST"},
				{Col: "page_count", From: "page_count", Type: "BIGINT"},
				{Col: "mime", From: "mime"},
				{Col: "size_bytes", From: "size", Type: "BIGINT"},
				{Col: "amount", From: "amount", Type: "MINOR"},
				{Col: "currency", From: "currency"},
				{Col: "added", From: "added_at", Type: "DATE"},
				{Col: "modified", From: "modified_at", Type: "DATE"},
			},
		}},
		View: ViewSpec{Table: "documents", Title: "title", Fallback: "Untitled document", Group: "document_type", Group2: "correspondent", Group2Name: "By correspondent",
			Value: "amount", Unit: "money", Currency: "currency", Measure: "Amounts on your documents", GroupTitle: "By type",
			Review: "Documents without a money field are listed but not counted in the total."},
	})
}
