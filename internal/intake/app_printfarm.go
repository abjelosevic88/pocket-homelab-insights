package intake

// Pocket Print Farm, read through pocket:records: printers, spools, the queue
// and every print with its cost. Never notes, file names, slicer settings,
// photos or printer addresses and keys (the app does not list them).
func init() {
	Declare(&Spec{
		App: "printfarm", Name: "Pocket Print Farm", AppID: "pocket-printfarm",
		Reason: "Read your printers, spools, print queue and prints (names, materials, status, dates, time, grams and costs; never notes, files, settings or photos) each night, for what your 3D printing costs",
		Area:   "Hobbies and making",
		Icon:   "printer",
		Tables: []TableSpec{
			{Kind: "print", Name: "prints", Doc: "Every print: when, on which printer, how it went, filament used and what it cost (minor units).",
				Path: "/prints/{id}", Date: "started_at",
				Cols: []Field{{Col: "title", From: "title"}, {Col: "printer", From: "printer"}, {Col: "printer_id", From: "printer_id", Type: "BIGINT"},
					{Col: "job_id", From: "job_id", Type: "BIGINT"}, {Col: "model_id", From: "model_id", Type: "BIGINT"}, {Col: "spool_id", From: "spool_id", Type: "BIGINT"},
					{Col: "material", From: "material"}, {Col: "color", From: "color"}, {Col: "status", From: "status"}, {Col: "fail_reason", From: "fail_reason"},
					{Col: "started_at", From: "started_at"}, {Col: "ended_at", From: "ended_at"}, {Col: "seconds", From: "seconds", Type: "BIGINT"},
					{Col: "grams", From: "grams", Type: "DOUBLE"}, {Col: "copies", From: "copies", Type: "BIGINT"}, {Col: "rating", From: "rating", Type: "BIGINT"},
					{Col: "filament_cost", From: "filament_cost", Type: "BIGINT"}, {Col: "power_cost", From: "power_cost", Type: "BIGINT"},
					{Col: "wear_cost", From: "wear_cost", Type: "BIGINT"}, {Col: "cost", From: "cost", Type: "BIGINT"}, {Col: "currency", From: "currency"}}},
			{Kind: "job", Name: "jobs", Doc: "The print queue: what to print, how many, for whom, by when and its price (minor units).",
				Path: "/queue", Date: "created_at",
				Cols: []Field{{Col: "title", From: "title"}, {Col: "model", From: "model_name"}, {Col: "printer", From: "printer"}, {Col: "material", From: "material"},
					{Col: "quantity", From: "quantity", Type: "BIGINT"}, {Col: "done_count", From: "done_count", Type: "BIGINT"}, {Col: "status", From: "status"},
					{Col: "due_on", From: "due_on", Type: "DATE"}, {Col: "for_whom", From: "for_whom"}, {Col: "contact_ref", From: "contact_ref"},
					{Col: "price", From: "price", Type: "BIGINT"}, {Col: "currency", From: "currency"}, {Col: "invoice_ref", From: "invoice_ref"},
					{Col: "task_ref", From: "task_ref"}, {Col: "finished_on", From: "finished_at", Type: "DATE"}}},
			{Kind: "spool", Name: "spools", Doc: "Filament spools: brand, material, colour, grams used and left, price paid (minor units).",
				Path: "/filament", Date: "bought_on",
				Cols: []Field{{Col: "brand", From: "brand"}, {Col: "material", From: "material"}, {Col: "name", From: "name"}, {Col: "color", From: "color"},
					{Col: "initial_g", From: "initial_g", Type: "DOUBLE"}, {Col: "used_g", From: "used_g", Type: "DOUBLE"}, {Col: "left_g", From: "left_g", Type: "DOUBLE"},
					{Col: "price", From: "price", Type: "BIGINT"}, {Col: "currency", From: "currency"}, {Col: "opened_on", From: "opened_on", Type: "DATE"},
					{Col: "archived", From: "archived", Type: "BOOLEAN"}, {Col: "money_ref", From: "money_ref"}, {Col: "inventory_ref", From: "inventory_ref"}}},
			{Kind: "printer", Name: "printers", Doc: "Printers: name, model, purchase price (minor units) and date.",
				Path: "/printers/{id}", Date: "bought_on",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "model", From: "model"}, {Col: "kind", From: "kind"}, {Col: "price", From: "price", Type: "BIGINT"},
					{Col: "currency", From: "currency"}, {Col: "archived", From: "archived", Type: "BOOLEAN"}, {Col: "home_ref", From: "home_ref"}}},
		},
		View: ViewSpec{Table: "prints", Title: "title", Fallback: "A print", Group: "printer", Group2: "material", Group2Name: "By material",
			Value: "cost", Unit: "money", Currency: "currency", Measure: "Print costs", GroupTitle: "By printer",
			LeftOut: "status IN ('printing', 'paused')", LeftOutWhy: "still printing"},
	})
}
