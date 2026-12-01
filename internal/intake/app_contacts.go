package intake

// Pocket Contacts, read through pocket:records: the person's own contacts
// (name, e-mail addresses, company, labels, Apple groups, the birthday's
// month and day) and their groups. The e-mail addresses are what tells the
// same person apart in Calendar, Mail and the other apps. Contacts never
// lists phones, addresses, notes, photos, messengers, interactions or the
// year of birth, so none of those can reach Insights.
func init() {
	Declare(&Spec{
		App:    "contacts",
		Name:   "Pocket Contacts",
		AppID:  "pocket-contacts",
		Reason: "Read your contacts' names, e-mail addresses, companies, labels, groups and birthdays' day and month (never phones, addresses, notes, photos or the year of birth) each night, to know the same person across your apps",
		Area:   "People",
		Tier:   "B",
		Icon:   "users",
		Tables: []TableSpec{
			{Kind: "contact", Name: "contacts", Doc: "One person or company in your own address books, dated by when it was added; e-mail addresses in lower case, birthday as MM-DD.",
				Path: "/contacts/{id}", Date: "created_at",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "kind", From: "kind"}, {Col: "emails", From: "emails[]", Type: "LIST"},
					{Col: "email_count", From: "emails[]", Type: "COUNT"}, {Col: "org", From: "org"}, {Col: "labels", From: "labels[]", Type: "LIST"},
					{Col: "groups", From: "groups[]", Type: "LIST"}, {Col: "birthday", From: "birthday"}, {Col: "address_book", From: "address_book"},
					{Col: "updated", From: "updated_at", Type: "DATE"}}},
			{Kind: "group", Name: "groups", Doc: "One Apple group (a group card) in your own address books, with how many people are in it.",
				Path: "/contacts/{id}",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "members", From: "members", Type: "BIGINT"}, {Col: "address_book", From: "address_book"},
					{Col: "created", From: "created_at", Type: "DATE"}, {Col: "updated", From: "updated_at", Type: "DATE"}}},
		},
		View: ViewSpec{Table: "contacts", Title: "name", Fallback: "(No name)", Group: "org", Group2: "labels", Group2Name: "By label",
			Unit: "count", Measure: "Contacts added", GroupTitle: "By company"},
	})
}
