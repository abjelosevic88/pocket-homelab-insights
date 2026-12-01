package intake

// Pocket Health, read through pocket:records: the daily number per
// measurement (not every raw sample), workouts, nights and goals. Health
// never lists notes, routes, series, medications, symptoms or cycle
// tracking, so none of those can reach Insights.
func init() {
	Declare(&Spec{
		App:    "health",
		Name:   "Pocket Health",
		AppID:  "pocket-health",
		Reason: "Read your daily numbers, workouts, nights and goals (never notes, routes, medicines, symptoms or cycle tracking) each night, for health and habits",
		Area:   "Health and habits",
		Tier:   "C",
		Icon:   "heart",
		Tables: []TableSpec{
			{Kind: "measurement", Name: "measurements", Doc: "One measurement's number for a day (the app's daily rollup: a sum, an average or the latest reading), in the app's canonical units.",
				Path: "/metrics/{metric}", Date: "date",
				Cols: []Field{{Col: "metric", From: "metric"}, {Col: "name", From: "name"}, {Col: "category", From: "category"},
					{Col: "value", From: "value", Type: "DOUBLE"}, {Col: "value2", From: "value2", Type: "DOUBLE"},
					{Col: "value_min", From: "min", Type: "DOUBLE"}, {Col: "value_max", From: "max", Type: "DOUBLE"},
					{Col: "readings", From: "n", Type: "BIGINT"}, {Col: "unit", From: "unit"}}},
			{Kind: "workout", Name: "workouts", Doc: "One workout: kind, times, duration, distance, energy, heart rate and the town it started in.",
				Path: "/workouts/{id}", Date: "date",
				Cols: []Field{{Col: "kind", From: "kind"}, {Col: "name", From: "name"}, {Col: "started_at", From: "start_at"}, {Col: "ended_at", From: "end_at"},
					{Col: "duration_s", From: "duration_s", Type: "BIGINT"}, {Col: "distance_m", From: "distance_m", Type: "DOUBLE"},
					{Col: "energy_kcal", From: "energy_kcal", Type: "DOUBLE"}, {Col: "total_kcal", From: "total_kcal", Type: "DOUBLE"},
					{Col: "avg_hr", From: "avg_hr", Type: "DOUBLE"}, {Col: "max_hr", From: "max_hr", Type: "DOUBLE"},
					{Col: "elevation_m", From: "elevation_m", Type: "DOUBLE"}, {Col: "steps", From: "steps", Type: "BIGINT"},
					{Col: "place", From: "place"}, {Col: "source", From: "source"}, {Col: "device", From: "device"},
					{Col: "effort", From: "effort", Type: "DOUBLE"}, {Col: "plan_name", From: "plan_name"}, {Col: "habit_id", From: "habit_id", Type: "BIGINT"}}},
			{Kind: "sleep", Name: "nights", Doc: "One night's sleep, dated by the morning, with its stages in seconds.",
				Path: "/sleep", Date: "date",
				Cols: []Field{{Col: "started_at", From: "start_at"}, {Col: "ended_at", From: "end_at"},
					{Col: "in_bed_s", From: "in_bed_s", Type: "BIGINT"}, {Col: "asleep_s", From: "asleep_s", Type: "BIGINT"},
					{Col: "core_s", From: "core_s", Type: "BIGINT"}, {Col: "deep_s", From: "deep_s", Type: "BIGINT"},
					{Col: "rem_s", From: "rem_s", Type: "BIGINT"}, {Col: "awake_s", From: "awake_s", Type: "BIGINT"},
					{Col: "source", From: "source"}}},
			{Kind: "goal", Name: "goals", Doc: "A goal on one measurement: at least or at most a target a day or a week.",
				Path: "/goals",
				Cols: []Field{{Col: "metric", From: "metric"}, {Col: "target", From: "target", Type: "DOUBLE"}, {Col: "direction", From: "direction"},
					{Col: "period", From: "period"}, {Col: "active", From: "active", Type: "BOOLEAN"}, {Col: "created", From: "created_at", Type: "DATE"}}},
		},
		View: ViewSpec{Table: "workouts", Title: "name", Fallback: "Workout", Group: "kind", Group2: "place", Group2Name: "By place",
			Value: "round(duration_s / 60.0)", Unit: "minutes", Measure: "Time working out", GroupTitle: "By kind"},
	})
}
