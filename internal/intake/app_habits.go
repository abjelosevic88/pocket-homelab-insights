package intake

// Pocket Habits, read through pocket:records: the habits and trackers (names,
// plans, ranges and dates) and every day marked (done or missed, or a
// tracker's value). Habits never lists the journal, the colours, the
// reminder address or the weather, so none of those can reach Insights.
func init() {
	Declare(&Spec{
		App:    "habits",
		Name:   "Pocket Habits",
		AppID:  "pocket-habits",
		Reason: "Read your habits' and trackers' names and plans and the days you marked them (never your journal) each night, for health and habits",
		Area:   "Health and habits",
		Icon:   "check",
		Tables: []TableSpec{
			{Kind: "habit", Name: "habits", Doc: "A habit (done or missed on the days it is planned) or a tracker (a daily number: a 1-5 score or a measurement), with its plan and dates. The id is h<id> for a habit, t<id> for a tracker.",
				Path: "/manage",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "type", From: "type"}, {Col: "kind", From: "kind"}, {Col: "unit", From: "unit"},
					{Col: "weekdays", From: "days[]", Type: "LIST"}, {Col: "target_per_week", From: "target", Type: "BIGINT"},
					{Col: "min_value", From: "min_value", Type: "DOUBLE"}, {Col: "max_value", From: "max_value", Type: "DOUBLE"},
					{Col: "higher_is_better", From: "higher_best", Type: "BOOLEAN"},
					{Col: "start_date", From: "start_date", Type: "DATE"}, {Col: "end_date", From: "end_date", Type: "DATE"},
					{Col: "ended", From: "ended", Type: "BOOLEAN"}, {Col: "created", From: "created_at", Type: "DATE"}}},
			{Kind: "checkin", Name: "checkins", Doc: "One marked day: a habit done or missed, or a tracker's value. Days nobody marked are not listed.",
				Path: "/today/{date}", Date: "date",
				Cols: []Field{{Col: "habit_id", From: "habit_id"}, {Col: "habit", From: "habit"}, {Col: "type", From: "type"},
					{Col: "status", From: "status"}, {Col: "done", From: "done", Type: "BOOLEAN"},
					{Col: "value", From: "value", Type: "DOUBLE"}, {Col: "unit", From: "unit"}}},
		},
		View: ViewSpec{Table: "checkins", Title: "habit", Fallback: "Habit", Group: "habit", Group2: "status", Group2Name: "Done or missed",
			Unit: "count", LeftOut: "type <> 'habit'", LeftOutWhy: "a tracker's value, not a habit done or missed",
			Measure: "Habit days marked", GroupTitle: "By habit"},
	})
}
