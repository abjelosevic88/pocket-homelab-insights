package intake

// Pocket Home, read through pocket:records: homes, appliances and parts, the
// pros, upkeep and the log of work done with its cost, for which fixes last.
// Never addresses, notes, serial numbers, manuals, documents or photos, nor
// a pro's phone, e-mail or website (the app does not list them).
func init() {
	Declare(&Spec{
		App: "home", Name: "Pocket Home", AppID: "pocket-home",
		Reason: "Read your homes' appliances, upkeep and the log of repairs and work done (titles, rooms, kinds, dates, status and costs; never addresses, notes, documents or photos) each night, for which fixes last",
		Area:   "Home upkeep",
		Icon:   "home",
		Tables: []TableSpec{
			{Kind: "record", Name: "log", Doc: "The log of work done: repairs, upkeep, checks, improvements and plant care, with the thing, room, pro and cost (minor units).",
				Path: "/log/{id}", Date: "date",
				Cols: []Field{{Col: "title", From: "title"}, {Col: "kind", From: "kind"}, {Col: "home_id", From: "home_id", Type: "BIGINT"}, {Col: "home", From: "home_name"},
					{Col: "thing_id", From: "thing_id", Type: "BIGINT"}, {Col: "thing", From: "thing_name"}, {Col: "room", From: "room"}, {Col: "category", From: "category"},
					{Col: "plant_id", From: "plant_id", Type: "BIGINT"}, {Col: "job_id", From: "job_id", Type: "BIGINT"}, {Col: "job", From: "job_title"},
					{Col: "pro_id", From: "pro_id", Type: "BIGINT"}, {Col: "pro", From: "pro_name"}, {Col: "cost", From: "cost", Type: "BIGINT"},
					{Col: "currency", From: "currency"}, {Col: "money_tx_id", From: "money_tx_id", Type: "BIGINT"}}},
			{Kind: "job", Name: "upkeep", Doc: "Upkeep and one-off tasks: how often, when due and last done, status and the estimated cost (minor units).",
				Path: "/upkeep/{id}", Date: "created_at",
				Cols: []Field{{Col: "title", From: "title"}, {Col: "home_id", From: "home_id", Type: "BIGINT"}, {Col: "home", From: "home_name"},
					{Col: "thing_id", From: "thing_id", Type: "BIGINT"}, {Col: "thing", From: "thing_name"}, {Col: "room", From: "room"}, {Col: "category", From: "category"},
					{Col: "plant_id", From: "plant_id", Type: "BIGINT"}, {Col: "care", From: "care"}, {Col: "pro", From: "pro_name"},
					{Col: "every_n", From: "every_n", Type: "BIGINT"}, {Col: "every_unit", From: "every_unit"}, {Col: "due_on", From: "due_on", Type: "DATE"},
					{Col: "last_done", From: "last_done", Type: "DATE"}, {Col: "done_count", From: "done_count", Type: "BIGINT"}, {Col: "paused", From: "paused", Type: "BOOLEAN"},
					{Col: "finished_on", From: "finished_at", Type: "DATE"}, {Col: "status", From: "status"}, {Col: "est_cost", From: "est_cost", Type: "BIGINT"},
					{Col: "currency", From: "currency"}, {Col: "task_id", From: "task_id", Type: "BIGINT"}}},
			{Kind: "thing", Name: "things", Doc: "Appliances and parts of the house: brand, model, room, when installed or bought, price (minor units) and warranty.",
				Path: "/things/{id}", Date: "installed_on",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "category", From: "category"}, {Col: "room", From: "room"}, {Col: "home_id", From: "home_id", Type: "BIGINT"},
					{Col: "home", From: "home_name"}, {Col: "brand", From: "brand"}, {Col: "model", From: "model"}, {Col: "purchased_on", From: "purchased_on", Type: "DATE"},
					{Col: "price", From: "price", Type: "BIGINT"}, {Col: "currency", From: "currency"}, {Col: "vendor", From: "vendor"},
					{Col: "warranty_until", From: "warranty_until", Type: "DATE"}, {Col: "inventory_id", From: "inventory_id", Type: "BIGINT"},
					{Col: "archived", From: "archived", Type: "BOOLEAN"}}},
			{Kind: "home", Name: "homes", Doc: "Homes: name, kind, year built, size and currency (never the address).",
				Path: "/homes/{id}",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "kind", From: "kind"}, {Col: "year_built", From: "year_built", Type: "BIGINT"},
					{Col: "area_m2", From: "area_m2", Type: "DOUBLE"}, {Col: "currency", From: "currency"}, {Col: "archived", From: "archived", Type: "BOOLEAN"}}},
			{Kind: "pro", Name: "pros", Doc: "The pros who work on the house: name, trade, company, stars (never their phone or e-mail).",
				Path: "/pros/{id}",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "trade", From: "trade"}, {Col: "company", From: "company"}, {Col: "rating", From: "rating", Type: "BIGINT"},
					{Col: "contact_id", From: "contact_id", Type: "BIGINT"}}},
		},
		View: ViewSpec{Table: "log", Title: "title", Fallback: "Work done", Group: "thing", Group2: "kind", Group2Name: "By kind of work",
			Value: "cost", Unit: "money", Currency: "currency", Measure: "Spent on the house", GroupTitle: "By thing",
			LeftOut: "kind = 'plant'", LeftOutWhy: "plant care"},
	})
}
