package intake

// Pocket Flows, read through pocket:records: the person's automations (name,
// what starts them, whether they are on, which kinds of step they take) and
// their runs (when, how each ended, steps done, how long it took), for "did
// my automations save time". The app never sends step settings, conditions,
// webhook addresses, nor a run's input, outputs, log, summary or error.
func init() {
	Declare(&Spec{
		App:    "flows",
		Name:   "Pocket Flows",
		AppID:  "pocket-flows",
		Reason: "Read your flows' names, triggers and whether they are on, and when each run ran, how it ended and how long it took (never step settings, webhook addresses, inputs or logs) each night, to see whether your automations save time",
		Icon:   "zap",
		Area:   "automations: did they save time",
		Tables: []TableSpec{
			{
				Kind: "flow", Name: "flows", Path: "/flows/{id}", Date: "created_at",
				Doc: "Your flows: name, whether it is on, what starts it (event and its app and topic, schedule and how often, webhook or by hand), how many steps of which kinds, how often it ran and failed, and its last run.",
				Cols: []Field{
					{Col: "name", From: "name"},
					{Col: "enabled", From: "enabled", Type: "BOOLEAN"},
					{Col: "trigger_kind", From: "trigger_kind"},
					{Col: "trigger_app", From: "trigger_app"},
					{Col: "trigger_topic", From: "trigger_topic"},
					{Col: "schedule", From: "schedule"},
					{Col: "steps", From: "steps", Type: "BIGINT"},
					{Col: "step_kinds", From: "step_kinds[]", Type: "LIST"},
					{Col: "runs", From: "run_count", Type: "BIGINT"},
					{Col: "failures", From: "fail_count", Type: "BIGINT"},
					{Col: "last_run", From: "last_run_at", Type: "DATE"},
					{Col: "last_status", From: "last_status"},
					{Col: "recipe", From: "recipe"},
					{Col: "source", From: "source"},
					{Col: "updated", From: "updated_at", Type: "DATE"},
				},
			},
			{
				Kind: "run", Name: "runs", Path: "/runs/{id}", Date: "created_at",
				Doc: "Each run of your flows the app still keeps: the flow, what started it, how it ended (ok is true for done or stopped by its own condition), steps done, attempts, and when it started and finished with the time it took in milliseconds.",
				Cols: []Field{
					{Col: "flow_id", From: "flow_id", Type: "BIGINT"},
					{Col: "flow", From: "flow_name"},
					{Col: "trigger_kind", From: "trigger_kind"},
					{Col: "status", From: "status"},
					{Col: "ok", From: "ok", Type: "BOOLEAN"},
					{Col: "steps_done", From: "steps_done", Type: "BIGINT"},
					{Col: "attempt", From: "attempt", Type: "BIGINT"},
					{Col: "started_at", From: "started_at"},
					{Col: "finished_at", From: "finished_at"},
					{Col: "duration_ms", From: "duration_ms", Type: "BIGINT"},
				},
			},
		},
		View: ViewSpec{
			Table: "runs", Title: "flow", Fallback: "A flow",
			Group: "flow", Group2: "status", Group2Name: "By how it ended",
			Unit: "count", Measure: "Automation runs", GroupTitle: "By flow",
		},
	})
}
