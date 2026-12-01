package intake

// Pocket Parcels, read through pocket:records: every parcel with its shop,
// carrier, status, dates and price. Never tracking or order numbers, the
// carrier's status text or locations, addresses, notes or papers (the app
// does not list them).
func init() {
	Declare(&Spec{
		App: "parcels", Name: "Pocket Parcels", AppID: "pocket-parcels",
		Reason: "Read your parcels' names, shops, carriers, status, dates and prices (never tracking numbers, addresses, notes or papers) each night, for what you order and how long it takes to arrive",
		Area:   "Shopping and deliveries",
		Icon:   "package",
		Tables: []TableSpec{
			{Kind: "parcel", Name: "parcels", Doc: "Every parcel: shop, carrier, status, when it was ordered, shipped and delivered, and its price (minor units).",
				Path: "/parcels/{id}", Date: "ordered_on",
				Cols: []Field{{Col: "title", From: "title"}, {Col: "shop", From: "shop"}, {Col: "carrier", From: "carrier"}, {Col: "direction", From: "direction"},
					{Col: "status", From: "status"}, {Col: "status_on", From: "status_at", Type: "DATE"}, {Col: "ordered_on", From: "ordered_on", Type: "DATE"},
					{Col: "shipped_on", From: "shipped_at", Type: "DATE"}, {Col: "expected_on", From: "expected_on", Type: "DATE"},
					{Col: "delivered_on", From: "delivered_at", Type: "DATE"}, {Col: "created_on", From: "created_at", Type: "DATE"},
					{Col: "price", From: "price", Type: "BIGINT"}, {Col: "extra_cost", From: "extra_cost", Type: "BIGINT"}, {Col: "currency", From: "currency"},
					{Col: "return_by", From: "return_by", Type: "DATE"}, {Col: "return_state", From: "return_state"}, {Col: "archived", From: "archived", Type: "BOOLEAN"},
					{Col: "steps", From: "event_count", Type: "BIGINT"}, {Col: "money_tx_id", From: "money_tx_id", Type: "BIGINT"},
					{Col: "extra_tx_id", From: "extra_tx_id", Type: "BIGINT"}, {Col: "wish_id", From: "wish_id", Type: "BIGINT"},
					{Col: "inventory_item_id", From: "inventory_item_id", Type: "BIGINT"}, {Col: "contact_id", From: "contact_id", Type: "BIGINT"},
					{Col: "contact_name", From: "contact_name"}, {Col: "task_id", From: "task_id", Type: "BIGINT"}}},
		},
		View: ViewSpec{Table: "parcels", Title: "title", Fallback: "A parcel", Group: "shop", Group2: "carrier", Group2Name: "By carrier",
			Value: "price", Unit: "money", Currency: "currency", Measure: "Spent on parcels", GroupTitle: "By shop",
			LeftOut: "direction = 'out'", LeftOutWhy: "sent, not bought"},
	})
}
