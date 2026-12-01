package intake

// Pocket Tasks, read through pocket:records: each task's title, list and
// area, status, priority, dates, estimate, tags and subtask counts, and the
// types of the files kept on it. The app never sends a task's notes, its
// place or web link, its reminders' texts, nor its files' names or contents.
func init() {
	Declare(&Spec{
		App:    "tasks",
		Name:   "Pocket Tasks",
		AppID:  "pocket-tasks",
		Reason: "Read your tasks' titles, lists, status, priority and dates (never their notes, places, links or attachments) each night, for what gets done and what slips",
		Tier:   "A",
		Icon:   "check",
		Area:   "tasks and follow-through",
		Tables: []TableSpec{{
			Kind: "task", Name: "tasks", Path: "/list/{list_id}?task={id}", Date: "created_at",
			Doc: "Your tasks (not the trash): title, list and area, status, priority (1 highest … 9 lowest, 0 none), when added, started, due and done, the estimate, tags and subtasks (never their notes or files).",
			Cols: []Field{
				{Col: "title", From: "title"},
				{Col: "list_id", From: "list_id", Type: "BIGINT"},
				{Col: "list", From: "list"},
				{Col: "area", From: "area"},
				{Col: "parent_id", From: "parent_id", Type: "BIGINT"},
				{Col: "status", From: "status"},
				{Col: "priority", From: "priority", Type: "BIGINT"},
				{Col: "start", From: "start", Type: "DATE"},
				{Col: "due", From: "due", Type: "DATE"},
				{Col: "done", From: "completed_at", Type: "DATE"},
				{Col: "updated", From: "updated_at", Type: "DATE"},
				{Col: "estimate_minutes", From: "estimate_min", Type: "BIGINT"},
				{Col: "someday", From: "someday", Type: "BOOLEAN"},
				{Col: "repeating", From: "repeating", Type: "BOOLEAN"},
				{Col: "tags", From: "tags[]", Type: "LIST"},
				{Col: "subtasks", From: "subtask_count", Type: "BIGINT"},
				{Col: "subtasks_done", From: "subtask_done", Type: "BIGINT"},
				{Col: "attachments", From: "attachments[].type", Type: "COUNT"},
				{Col: "attachment_types", From: "attachments[].type", Type: "LIST"},
			},
		}},
		View: ViewSpec{
			Table: "tasks", Title: "title", Fallback: "Untitled task",
			Group: "list", Group2: "status", Group2Name: "By status",
			Unit: "count", Measure: "Tasks added", GroupTitle: "By list",
		},
	})
}
