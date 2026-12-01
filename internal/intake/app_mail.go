package intake

// Pocket Mail (stage 7): who wrote to whom and when, through the route that
// filters at the source (pocket:records). The app lists, for the messages
// it keeps from the last 24 months (at most 50,000), the date, the folder,
// the sender's name and address, the To and Cc addresses, a hashed thread
// id, the number of attachments, the size and whether it was read; never
// the subject, the text, a snippet, Bcc or an attachment's name or bytes.
func init() {
	Declare(&Spec{
		App:    "mail",
		Name:   "Pocket Mail",
		AppID:  "pocket-mail",
		Reason: "Read who your emails are from and to, when, in which folder, their size and number of attachments (never subjects, text or attachments) each night, for the people you deal with",
		Tier:   "B",
		Area:   "People and communication",
		Icon:   "mail",
		Tables: []TableSpec{{
			Kind: "message", Name: "messages", Path: "/message/{id}", Date: "date",
			Doc: "Your email kept in Pocket Mail (the last 24 months, at most 50,000): date, folder, sender, To and Cc addresses, conversation, attachments count, size and read flag (never subjects, text or attachments).",
			Cols: []Field{
				{Col: "sent_at", From: "date"},
				{Col: "account_id", From: "account_id", Type: "BIGINT"},
				{Col: "folder", From: "folder"},
				{Col: "folder_role", From: "folder_role"},
				{Col: "from_name", From: "from.name"},
				{Col: "from_addr", From: "from.addr"},
				{Col: "to_addrs", From: "to[]", Type: "LIST"},
				{Col: "cc_addrs", From: "cc[]", Type: "LIST"},
				{Col: "recipients", From: "to[]", Type: "COUNT"},
				{Col: "thread", From: "thread"},
				{Col: "attachments", From: "attachments", Type: "BIGINT"},
				{Col: "size_bytes", From: "size", Type: "BIGINT"},
				{Col: "seen", From: "seen", Type: "BOOLEAN"},
			},
		}},
		View: ViewSpec{Table: "messages", Title: "COALESCE(NULLIF(from_name, ''), from_addr)", Fallback: "Unknown sender", Group: "folder", Group2: "from_addr", Group2Name: "By sender",
			Unit: "count", Measure: "Emails", GroupTitle: "By folder"},
	})
}
