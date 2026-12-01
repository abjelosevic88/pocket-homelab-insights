package intake

// Pocket Wishlist: what the person wants and what they bought (title, list,
// shop, prices in minor units, status, bought date and price, the Inventory
// item and Money payment it became). For "make, buy or wait" and the taste
// model. Never notes, links, pictures, who a gift is for or who reserved it.
func init() {
	Declare(&Spec{
		App: "wishlist", Name: "Pocket Wishlist", AppID: "pocket-wishlist",
		Reason: "Read your wishes' titles, lists, shops, prices and status and what you paid when you bought them (never notes, links, pictures or who a gift is for) each night, for make, buy or wait",
		Area:   "Things owned",
		Icon:   "gift",
		Tables: []TableSpec{
			{Kind: "wish", Name: "wishes", Doc: "Your wishes on your own lists and gift lists, wanted, bought or archived",
				Path: "/wishes/{id}", Date: "created_at",
				Cols: []Field{
					{Col: "title", From: "title"},
					{Col: "list_id", From: "list_id", Type: "BIGINT"},
					{Col: "list_name", From: "list_name"},
					{Col: "list_kind", From: "list_kind"},
					{Col: "store", From: "store"},
					{Col: "tags", From: "tags[]", Type: "LIST"},
					{Col: "status", From: "status"},
					{Col: "price_minor", From: "price", Type: "BIGINT"},
					{Col: "currency", From: "currency"},
					{Col: "target_price_minor", From: "target_price", Type: "BIGINT"},
					{Col: "lowest_price_minor", From: "lowest_price", Type: "BIGINT"},
					{Col: "priority", From: "priority", Type: "BIGINT"},
					{Col: "quantity", From: "quantity", Type: "BIGINT"},
					{Col: "bought_date", From: "bought_at", Type: "DATE"},
					{Col: "bought_price_minor", From: "bought_price", Type: "BIGINT"},
					{Col: "bought_currency", From: "bought_currency"},
					{Col: "bought_store", From: "bought_store"},
					{Col: "inventory_item_id", From: "inventory_item_id", Type: "BIGINT"},
					{Col: "money_tx_id", From: "money_tx_id", Type: "BIGINT"},
					{Col: "updated", From: "updated_at", Type: "DATE"},
				}},
		},
		View: ViewSpec{Table: "wishes", Title: "title", Fallback: "(untitled wish)", Group: "status", Group2: "list_name", Group2Name: "List",
			Value: "price_minor", Unit: "money", Currency: "currency", Measure: "Price of what you wish for", GroupTitle: "Status",
			LeftOut: "price_minor IS NULL OR price_minor = 0", LeftOutWhy: "no price"},
	})
}
