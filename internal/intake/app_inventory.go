package intake

// Pocket Inventory: the things the person owns (name, category, place,
// brand and model, purchase price and date) and how their quantities
// changed. For cost per use and for matching things with Money payments.
// Never notes, photos, serial numbers, links or movement notes.
func init() {
	Declare(&Spec{
		App: "inventory", Name: "Pocket Inventory", AppID: "pocket-inventory",
		Reason: "Read your items' names, categories, places, brands, prices and purchase dates and how many you have (never notes, photos or serial numbers) each night, for cost per use and the things you own",
		Area:   "Things owned",
		Icon:   "box",
		Tables: []TableSpec{
			{Kind: "item", Name: "items", Doc: "Items you own, one row per item (a stack of the same thing is one item)",
				Path: "/items/{id}", Date: "created_at",
				Cols: []Field{
					{Col: "name", From: "name"},
					{Col: "category", From: "category"},
					{Col: "location", From: "location"},
					{Col: "brand", From: "brand"},
					{Col: "model", From: "model"},
					{Col: "barcode", From: "barcode"},
					{Col: "quantity", From: "quantity", Type: "DOUBLE"},
					{Col: "unit", From: "unit"},
					{Col: "price_minor", From: "price", Type: "MINOR"},
					{Col: "currency", From: "currency"},
					{Col: "purchase_date", From: "purchase_date", Type: "DATE"},
					{Col: "expiry_date", From: "expiry_date", Type: "DATE"},
					{Col: "tags", From: "tags[]", Type: "LIST"},
					{Col: "archived", From: "archived", Type: "BOOLEAN"},
					{Col: "updated", From: "updated_at", Type: "DATE"},
				}},
			{Kind: "movement", Name: "movements", Doc: "Quantity changes of your items (added, used, topped up)",
				Path: "/items/{item_id}", Date: "created_at",
				Cols: []Field{
					{Col: "item_id", From: "item_id", Type: "BIGINT"},
					{Col: "delta", From: "delta", Type: "DOUBLE"},
					{Col: "quantity_after", From: "quantity_after", Type: "DOUBLE"},
				}},
		},
		View: ViewSpec{Table: "items", Title: "name", Fallback: "(unnamed item)", Group: "category", Group2: "location", Group2Name: "Place",
			Value: "price_minor", Unit: "money", Currency: "currency", Measure: "Paid for the things you own", GroupTitle: "Category",
			LeftOut: "price_minor IS NULL OR price_minor = 0", LeftOutWhy: "no purchase price"},
	})
}
