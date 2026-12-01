package intake

// Pocket Renewals, read through pocket:records: everything that runs out
// (subscriptions, contracts, insurance, documents' end dates) and each time
// one was renewed. Never numbers (passport, policy, account), renewal links,
// notes or documents (the app does not list them).
func init() {
	Declare(&Spec{
		App: "renewals", Name: "Pocket Renewals", AppID: "pocket-renewals",
		Reason: "Read your renewals' names, kinds, providers, costs and dates and each time one was renewed (never numbers, links, notes or documents) each night, for regular payments",
		Area:   "Regular payments",
		Icon:   "repeat",
		Tables: []TableSpec{
			{Kind: "renewal", Name: "renewals", Doc: "Subscriptions, contracts, insurance and whatever else runs out: what, whose, from whom, how often, what it costs (minor units) and when it is next due (date).",
				Path: "/r/{id}", Date: "expires_on",
				Cols: []Field{{Col: "title", From: "title"}, {Col: "kind", From: "kind"}, {Col: "category", From: "group"}, {Col: "holder", From: "holder"},
					{Col: "provider", From: "provider"}, {Col: "started_on", From: "issued_on", Type: "DATE"}, {Col: "renew_every", From: "renew_n", Type: "BIGINT"},
					{Col: "renew_unit", From: "renew_unit"}, {Col: "auto_renews", From: "auto_renews", Type: "BOOLEAN"}, {Col: "cost", From: "cost", Type: "BIGINT"},
					{Col: "currency", From: "currency"}, {Col: "status", From: "status"}, {Col: "days_left", From: "days_left", Type: "BIGINT"},
					{Col: "act_by", From: "act_by", Type: "DATE"}, {Col: "times_renewed", From: "renewals", Type: "BIGINT"}, {Col: "archived", From: "archived", Type: "BOOLEAN"},
					{Col: "needs_check", From: "needs_check", Type: "BOOLEAN"}, {Col: "source", From: "source"}, {Col: "source_ref", From: "source_ref"},
					{Col: "contact_id", From: "contact_id", Type: "BIGINT"}, {Col: "contact_name", From: "contact_name"}, {Col: "document_id", From: "document_id", Type: "BIGINT"}}},
			{Kind: "history", Name: "history", Doc: "Each time a renewal was renewed: when, the old and new end dates, what it cost (minor units) and the Money transaction it matched.",
				Path: "/r/{renewal_id}", Date: "renewed_on",
				Cols: []Field{{Col: "renewal_id", From: "renewal_id", Type: "BIGINT"}, {Col: "title", From: "title"}, {Col: "old_expires", From: "old_expires", Type: "DATE"},
					{Col: "new_expires", From: "new_expires", Type: "DATE"}, {Col: "cost", From: "cost", Type: "BIGINT"}, {Col: "currency", From: "currency"},
					{Col: "money_tx_id", From: "money_tx_id", Type: "BIGINT"}, {Col: "source", From: "source"}}},
		},
		View: ViewSpec{Table: "renewals", Title: "title", Fallback: "A renewal", Group: "category", GroupTitle: "By kind", Group2: "provider", Group2Name: "By provider",
			Value: "cost", Unit: "money", Currency: "currency", Measure: "Renewal costs",
			LeftOut: "archived", LeftOutWhy: "archived"},
	})
}
