package intake

// Pocket Nutrition: the food diary, one row per thing eaten (day, meal,
// food and brand, amount, calories and macros). For the taste model. Never
// the entries' notes. Tier left to the default (B): totals only for AI.
func init() {
	Declare(&Spec{
		App: "nutrition", Name: "Pocket Nutrition", AppID: "pocket-nutrition",
		Reason: "Read your food diary (each day's meals, foods, amounts, calories and macros; never your notes) each night, for your taste and habits",
		Area:   "Taste model",
		Icon:   "apple",
		Tables: []TableSpec{
			{Kind: "entry", Name: "entries", Doc: "Your food diary, one row per thing eaten",
				Path: "/?date={date}", Date: "date",
				Cols: []Field{
					{Col: "meal", From: "meal"},
					{Col: "food_id", From: "food_id", Type: "BIGINT"},
					{Col: "food", From: "name"},
					{Col: "brand", From: "brand"},
					{Col: "qty", From: "qty", Type: "DOUBLE"},
					{Col: "serving", From: "serving"},
					{Col: "amount", From: "amount", Type: "DOUBLE"},
					{Col: "unit", From: "unit"},
					{Col: "kcal", From: "kcal", Type: "DOUBLE"},
					{Col: "protein_g", From: "protein", Type: "DOUBLE"},
					{Col: "carbs_g", From: "carbs", Type: "DOUBLE"},
					{Col: "fat_g", From: "fat", Type: "DOUBLE"},
					{Col: "fiber_g", From: "fiber", Type: "DOUBLE"},
					{Col: "sugar_g", From: "sugar", Type: "DOUBLE"},
					{Col: "sat_fat_g", From: "sat_fat", Type: "DOUBLE"},
					{Col: "sodium_mg", From: "sodium", Type: "DOUBLE"},
					{Col: "source", From: "source"},
				}},
		},
		View: ViewSpec{Table: "entries", Title: "food", Fallback: "(unnamed food)", Group: "meal", Group2: "brand", Group2Name: "Brand",
			Value: "kcal", Unit: "count", Measure: "Calories eaten", GroupTitle: "Meal"},
	})
}
