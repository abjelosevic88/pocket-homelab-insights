package intake

// Pocket Clips: the clipboard history, snippets and quicklinks. The app
// lists metadata only: for a clip its kind, sizes, the app it was copied
// from, how often and when (and, for a copied link, its site); for a
// snippet or a quicklink its name, keyword, folder and use (and a
// quicklink's site). Never what was copied (the history holds passwords and
// codes), a clip's title, a snippet's text, a link itself, or an image or
// file.
func init() {
	Declare(&Spec{
		App:    "clips",
		Name:   "Pocket Clips",
		AppID:  "pocket-clips",
		Reason: "Read when and from which app you copied things, and your snippets' and quicklinks' names, folders and use (never what you copied, a snippet's text or a link itself, only its site) each night, for your reading and writing habits",
		Area:   "reading",
		Icon:   "copy",
		Tables: []TableSpec{
			{Kind: "clip", Name: "clips", Path: "/clipboard", Date: "first_copied_at",
				Doc: "Each entry of the clipboard history (metadata only), dated by the day it was first copied; copying it again counts in copy_count.",
				Cols: []Field{
					{Col: "kind", From: "kind"}, {Col: "domain", From: "domain"}, {Col: "source_app", From: "source_app"},
					{Col: "bytes", From: "bytes", Type: "BIGINT"}, {Col: "chars", From: "chars", Type: "BIGINT"},
					{Col: "words", From: "words", Type: "BIGINT"}, {Col: "lines", From: "lines", Type: "BIGINT"},
					{Col: "pinned", From: "pinned", Type: "BOOLEAN"}, {Col: "copy_count", From: "copy_count", Type: "BIGINT"},
					{Col: "last_copied_on", From: "last_copied_at", Type: "DATE"},
				}},
			{Kind: "snippet", Name: "snippets", Path: "/snippets?edit={id}", Date: "created_at",
				Doc: "Each of the person's own snippets (without its text), dated by the day it was made.",
				Cols: []Field{
					{Col: "name", From: "name"}, {Col: "keyword", From: "keyword"}, {Col: "folder", From: "folder"},
					{Col: "chars", From: "chars", Type: "BIGINT"}, {Col: "shared", From: "shared", Type: "BOOLEAN"},
					{Col: "pinned", From: "pinned", Type: "BOOLEAN"}, {Col: "use_count", From: "use_count", Type: "BIGINT"},
					{Col: "last_used_on", From: "last_used_at", Type: "DATE"}, {Col: "updated_on", From: "updated_at", Type: "DATE"},
				}},
			{Kind: "quicklink", Name: "quicklinks", Path: "/quicklinks?edit={id}", Date: "created_at",
				Doc: "Each of the person's own quicklinks with the link's site only, dated by the day it was made.",
				Cols: []Field{
					{Col: "name", From: "name"}, {Col: "keyword", From: "keyword"}, {Col: "domain", From: "domain"},
					{Col: "open_with", From: "open_with"}, {Col: "folder", From: "folder"},
					{Col: "shared", From: "shared", Type: "BOOLEAN"}, {Col: "pinned", From: "pinned", Type: "BOOLEAN"},
					{Col: "use_count", From: "use_count", Type: "BIGINT"},
					{Col: "last_used_on", From: "last_used_at", Type: "DATE"}, {Col: "updated_on", From: "updated_at", Type: "DATE"},
				}},
		},
		View: ViewSpec{Table: "clips", Title: "coalesce(nullif(domain, ''), kind || ' clip')", Fallback: "A clip",
			Group: "kind", Group2: "source_app", Group2Name: "By app copied from",
			Value: "copy_count", Unit: "count", Measure: "Times copied", GroupTitle: "By kind"},
	})
}
