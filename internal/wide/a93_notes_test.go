package wide_test

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// 9.3 Notes, decisions and ideas: the rules, over rows of the tests' own
// (invented). Every source table these analyses read is emptied first, so
// the apps' fixtures do not move "newest".

var a93Sources = []string{"tasks_tasks", "notes_notes", "projects_issues", "projects_projects", "calendar_events", "calendar_people",
	"parcels_parcels", "reader_articles", "bookshelf_books", "library_books", "audiobooks_finishes", "clips_snippets", "clips_quicklinks",
	"clips_clips", "podcasts_episodes", "podcasts_shows", "money_transactions", "flows_flows", "flows_runs", "time_entries", "projects_time_entries"}

func a93Blank(t *testing.T, conn *sql.Conn) {
	t.Helper()
	for _, tb := range a93Sources {
		exec(t, conn, `CREATE OR REPLACE TEMP TABLE `+tb+` AS SELECT * FROM `+tb+` WHERE false`)
	}
}

func a93Put(t *testing.T, conn *sql.Conn, table, cols, values string) {
	t.Helper()
	exec(t, conn, `INSERT INTO `+table+` (`+cols+`) VALUES `+values)
}

// a93Run rebuilds the analyses in order (later ones read earlier steps).
func a93Run(t *testing.T, conn *sql.Conn, ids ...string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, id := range ids {
		out = rerun(t, conn, id)
	}
	return out
}

func a93Section(rows []map[string]any, sec string) []map[string]any {
	var out []map[string]any
	for _, r := range rows {
		if r["section"] == sec {
			out = append(out, r)
		}
	}
	return out
}

func a93Find(rows []map[string]any, sec, title string) map[string]any {
	for _, r := range rows {
		if r["section"] == sec && r["title"] == title {
			return r
		}
	}
	return nil
}

const a93TaskCols = `app, record_id, date, path, title, list_id, list, status, due, done, updated, someday, repeating, tags, subtasks, subtasks_done`

// A task due 1 May done 3 May is late by two days; one done before its day
// is on time; one still open two months past due slipped away; a cancelled
// one is dropped; a repeating one is left out; one due after the newest
// record is not judged. A meeting followed next day by a note sharing its
// words is followed up; one with nothing after is not; an event with no
// people is no meeting.
func TestA93FollowThrough(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	a93Blank(t, conn)
	a93Put(t, conn, "tasks_tasks", a93TaskCols, `
  ('tasks','task:1','2026-04-20','/list/1?task=1','Paint the fence',1,'Home','done','2026-05-01','2026-05-03','2026-05-03',false,false,'',0,0),
  ('tasks','task:2','2026-05-01','/list/1?task=2','Fix the gate',1,'Home','done','2026-05-10','2026-05-09','2026-05-09',false,false,'',0,0),
  ('tasks','task:3','2026-03-01','/list/1?task=3','Clean the gutters',1,'Home','open','2026-04-01',NULL,'2026-03-01',false,false,'',0,0),
  ('tasks','task:4','2026-05-01','/list/1?task=4','Sell the old bike',1,'Home','cancelled','2026-05-20',NULL,'2026-05-15',false,false,'',0,0),
  ('tasks','task:5','2026-01-01','/list/1?task=5','Water the plants',1,'Home','open','2026-02-01',NULL,'2026-01-01',false,true,'',0,0),
  ('tasks','task:6','2026-05-01','/list/1?task=6','Book the holiday',1,'Home','open','2026-07-01',NULL,'2026-05-01',false,false,'',0,0)`)
	a93Put(t, conn, "notes_notes", `app, record_id, date, path, title, folder, tags, updated`, `
  ('notes','note:1','2026-05-21','/note/1','Garden planning follow-up','Work','','2026-05-21'),
  ('notes','note:2','2026-06-01','/note/2','Holiday packing list','','','2026-06-01')`)
	a93Put(t, conn, "calendar_events", `app, record_id, date, path, title, all_day, started_at, series`, `
  ('calendar','event:a','2026-05-20','/day/2026-05-20','Garden planning',false,'2026-05-20T09:00:00Z','s1'),
  ('calendar','event:b','2026-05-25','/day/2026-05-25','Budget review',false,'2026-05-25T09:00:00Z','s2'),
  ('calendar','event:c','2026-05-26','/day/2026-05-26','Garden planning alone',false,'2026-05-26T09:00:00Z','s3')`)
	a93Put(t, conn, "calendar_people", `app, record_id, date, path, series, event, name, email, role`, `
  ('calendar','p:1','2026-05-20','','s1','Garden planning','Ana','ana@example.com','attendee'),
  ('calendar','p:2','2026-05-25','','s2','Budget review','Ben','ben@example.com','attendee')`)
	rows := a93Run(t, conn, "follow-through")
	home := a93Find(rows, "lists", "Home")
	if home == nil || wide.I(home["with_due"]) != 5 || wide.I(home["on_time"]) != 1 || wide.I(home["late"]) != 1 ||
		wide.I(home["open_past_due"]) != 1 || wide.I(home["dropped"]) != 1 || wide.F(home["on_time_rate"]) != 0.5 || wide.F(home["median_late"]) != 2 {
		t.Fatalf("lists: %v", home)
	}
	may := a93Find(rows, "months", "2026-05")
	if may == nil || wide.I(may["late"]) != 1 || wide.I(may["on_time"]) != 1 || wide.I(may["dropped"]) != 1 {
		t.Fatalf("May: %v", may)
	}
	if a93Find(rows, "months", "2026-07") != nil {
		t.Fatal("a month after the newest record is judged")
	}
	leak := a93Section(rows, "leakage")
	if len(leak) != 1 || leak[0]["title"] != "Clean the gutters" || wide.I(leak[0]["days_overdue"]) != 61 {
		t.Fatalf("leakage: %v", leak)
	}
	meets := a93Section(rows, "meetings")
	if len(meets) != 2 {
		t.Fatalf("meetings: %v", meets)
	}
	for _, m := range meets {
		want := map[string]string{"Garden planning": "yes", "Budget review": "no"}[wide.Str(m["title"])]
		if m["followed"] != want {
			t.Errorf("%v: followed %v, want %s", m["title"], m["followed"], want)
		}
	}
	// a longer grace period: the gutters have not slipped away yet
	exec(t, conn, `INSERT INTO state_meta VALUES ('wide.follow-through.leak_days', '90')`)
	if leak := a93Section(a93Run(t, conn, "follow-through"), "leakage"); len(leak) != 0 {
		t.Fatalf("leakage with 90 days: %v", leak)
	}
}

const a93IssueCols = `app, record_id, date, path, identifier, title, team, project_id, state_type, status, due, started, completed, canceled, updated, blocked_by`

func a93StalledRows(t *testing.T, conn *sql.Conn) {
	a93Blank(t, conn)
	a93Put(t, conn, "projects_issues", a93IssueCols, `
  ('projects','issue:1','2026-04-01','/issue/H-1','H-1','Mount the garden shed door','H',0,'started','In Progress',NULL,'2026-04-02',NULL,NULL,'2026-05-01',0),
  ('projects','issue:2','2026-05-01','/issue/H-2','H-2','Paint the shed','H',0,'unstarted','Todo',NULL,NULL,NULL,NULL,'2026-05-30',1),
  ('projects','issue:3','2026-05-01','/issue/H-3','H-3','Lay the floor','H',0,'started','In Progress',NULL,'2026-05-02',NULL,NULL,'2026-05-25',0)`)
	a93Put(t, conn, "tasks_tasks", a93TaskCols, `
  ('tasks','task:1','2026-01-01','/list/1?task=1','Call the roofer',1,'Home','open',NULL,NULL,'2026-01-01',false,false,'',0,0),
  ('tasks','task:2','2026-01-01','/list/1?task=2','Learn the banjo',1,'Home','open',NULL,NULL,'2026-01-01',true,false,'',0,0)`)
	a93Put(t, conn, "notes_notes", `app, record_id, date, path, title, folder, tags, updated`, `('notes','note:9','2026-06-01','/note/9','Holiday packing list','','','2026-06-01')`)
}

// An issue started and untouched for a month is stalled; a blocked one is
// stalled whatever its age; one touched a week ago is not (until the
// person sets five days); an open task untouched for five months is;
// someday tasks never are.
func TestA93StalledWork(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	a93StalledRows(t, conn)
	rows := a93Run(t, conn, "follow-through", "stalled-work")
	items := map[string]string{}
	for _, r := range a93Section(rows, "items") {
		items[wide.Str(r["title"])] = wide.Str(r["what"])
	}
	if len(items) != 3 || items["Mount the garden shed door"] != "Started, not moving" || items["Paint the shed"] != "Blocked by another issue" ||
		items["Call the roofer"] != "Open, not touched for long" {
		t.Fatalf("%v", items)
	}
	exec(t, conn, `INSERT INTO state_meta VALUES ('wide.stalled-work.days', '5')`)
	rows = a93Run(t, conn, "stalled-work")
	if r := a93Find(rows, "items", "Lay the floor"); r == nil || wide.F(r["idle_days"]) != 7 {
		t.Fatalf("with 5 days: %v", a93Section(rows, "items"))
	}
}

// A stalled issue is matched with a parcel delivered after it stopped
// moving that shares its words, never with one delivered before.
func TestA93OnePieceAway(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	a93StalledRows(t, conn)
	a93Put(t, conn, "parcels_parcels", `app, record_id, date, path, title, direction, status, delivered_on`, `
  ('parcels','parcel:1','2026-05-05','/parcel/1','Garden shed door hinges','in','delivered','2026-05-10'),
  ('parcels','parcel:2','2026-03-01','/parcel/2','Garden shed door handle','in','delivered','2026-03-05')`)
	rows := a93Run(t, conn, "follow-through", "stalled-work", "one-piece-away")
	if len(rows) != 1 || rows[0]["title"] != "Mount the garden shed door" || !strings.HasPrefix(wide.Str(rows[0]["best"]), "parcel delivered: Garden shed door hinges") ||
		wide.I(rows[0]["matches"]) != 1 || rows[0]["arrived"] != "2026-05-10" {
		t.Fatalf("%v", rows)
	}
}

// A note "Garden shed plan" then a task "Build garden shed" ten days later:
// ten days. An idea note with nothing after it waits. Weekly reviews in
// weeks 18 and 20, the newest record in week 23: weeks 19, 21 and 22 are
// missed, week 23 is still open.
func TestA93IdeaToTask(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	a93Blank(t, conn)
	a93Put(t, conn, "notes_notes", `app, record_id, date, path, title, folder, tags, updated`, `
  ('notes','note:1','2026-05-01','/note/1','Garden shed plan','Ideas','','2026-05-01'),
  ('notes','note:2','2026-05-02','/note/2','Solar lamp for the porch','','idea','2026-05-02'),
  ('notes','note:3','2026-04-28','/note/3','Weekly review','Reviews','','2026-04-28'),
  ('notes','note:4','2026-05-12','/note/4','Weekly review','Reviews','','2026-05-12'),
  ('notes','note:5','2026-06-01','/note/5','Holiday packing list','','','2026-06-01')`)
	a93Put(t, conn, "tasks_tasks", a93TaskCols, `
  ('tasks','task:1','2026-05-11','/list/1?task=1','Build garden shed',1,'Home','open',NULL,NULL,'2026-05-11',false,false,'',0,0),
  ('tasks','task:2','2026-04-01','/list/1?task=2','Buy a porch lamp',1,'Home','done',NULL,'2026-04-02','2026-04-02',false,false,'',0,0)`)
	rows := a93Run(t, conn, "follow-through", "idea-to-task")
	f := a93Section(rows, "followed")
	if len(f) != 1 || f[0]["title"] != "Garden shed plan" || wide.F(f[0]["days"]) != 10 || wide.F(f[0]["median_days"]) != 10 {
		t.Fatalf("followed: %v", f)
	}
	w := a93Section(rows, "waiting")
	if len(w) != 1 || w[0]["title"] != "Solar lamp for the porch" || wide.F(w[0]["days"]) != 30 {
		t.Fatalf("waiting: %v", w)
	}
	status := map[string]string{}
	for _, r := range a93Section(rows, "weeks") {
		status[wide.Str(r["record_id"])] = wide.Str(r["status"])
	}
	want := map[string]string{"2026-W18": "done", "2026-W19": "missed", "2026-W20": "done", "2026-W21": "missed", "2026-W22": "missed", "2026-W23": "open"}
	if len(status) != len(want) {
		t.Fatalf("weeks: %v", status)
	}
	for k, v := range want {
		if status[k] != v {
			t.Errorf("%s: %s, want %s", k, status[k], v)
		}
	}
}

// A project done two days after its target is late; one done before it on
// time; one still open past it open past due. A decision note followed by
// a task that was done was acted on.
func TestA93DecisionScorecard(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	a93Blank(t, conn)
	a93Put(t, conn, "projects_projects", `app, record_id, date, path, name, status, target_date, completed, updated`, `
  ('projects','project:1','2026-03-01','/project/1','Kitchen','completed','2026-05-01','2026-05-03','2026-05-03'),
  ('projects','project:2','2026-03-01','/project/2','Garage','completed','2026-05-10','2026-05-08','2026-05-08'),
  ('projects','project:3','2026-03-01','/project/3','Attic','started','2026-04-01',NULL,'2026-03-15')`)
	a93Put(t, conn, "notes_notes", `app, record_id, date, path, title, folder, tags, updated`, `
  ('notes','note:1','2026-05-01','/note/1','Switch to solar heating','Decisions','','2026-05-01'),
  ('notes','note:2','2026-06-01','/note/2','Holiday packing list','','','2026-06-01')`)
	a93Put(t, conn, "tasks_tasks", a93TaskCols, `('tasks','task:1','2026-05-05','/list/1?task=1','Order solar heating panels',1,'Home','done',NULL,'2026-05-20','2026-05-20',false,false,'',0,0)`)
	rows := a93Run(t, conn, "follow-through", "idea-to-task", "decision-scorecard")
	got := map[string]map[string]any{}
	for _, r := range a93Section(rows, "projects") {
		got[wide.Str(r["title"])] = r
	}
	if got["Kitchen"]["outcome"] != "late" || wide.I(got["Kitchen"]["days_late"]) != 2 || got["Garage"]["outcome"] != "on time" ||
		got["Attic"]["outcome"] != "open past due" {
		t.Fatalf("projects: %v", got)
	}
	if r := a93Find(rows, "outcomes", "Projects: late"); r == nil || wide.I(r["n"]) != 1 || wide.F(r["share"]) < 0.33 || wide.F(r["share"]) > 0.34 {
		t.Fatalf("outcomes: %v", a93Section(rows, "outcomes"))
	}
	d := a93Section(rows, "decisions")
	if len(d) != 1 || d[0]["outcome"] != "acted on, done" || wide.I(d[0]["n"]) != 1 {
		t.Fatalf("decisions: %v", d)
	}
}

// Three notes and an article about sourdough bread make one topic of four
// items; three copied links from one site make a site.
func TestA93Topics(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	a93Blank(t, conn)
	vals := []string{
		`('notes','note:1','2026-05-01','/note/1','Sourdough bread recipe','','baking')`,
		`('notes','note:2','2026-05-08','/note/2','Sourdough bread timings','','')`,
		`('notes','note:3','2026-05-15','/note/3','Why my sourdough bread failed','','baking')`,
	}
	for i, w := range strings.Fields("alpine zebra copper violin harbor meadow quartz tundra lantern pepper orchid falcon") {
		vals = append(vals, `('notes','note:x`+wide.Str(i)+`','2026-04-01','/note/x','`+w+` thoughts','','')`)
	}
	a93Put(t, conn, "notes_notes", `app, record_id, date, path, title, folder, tags`, strings.Join(vals, ","))
	a93Put(t, conn, "reader_articles", `app, record_id, date, path, title, site, domain, saved_on, tags`,
		`('reader','article:1','2026-05-20','/a/1','A sourdough bread starter guide','Example','www.example.com','2026-05-20','')`)
	a93Put(t, conn, "clips_clips", `app, record_id, date, path, kind, domain`, `
  ('clips','clip:1','2026-05-01','/clipboard','link','www.example.com'),('clips','clip:2','2026-05-02','/clipboard','link','example.com'),
  ('clips','clip:3','2026-05-03','/clipboard','link','example.com')`)
	rows := a93Run(t, conn, "topics")
	var bread map[string]any
	for _, r := range a93Section(rows, "topics") {
		if strings.Contains(wide.Str(r["words"]), "sourdough") {
			bread = r
		}
	}
	if bread == nil || !strings.Contains(wide.Str(bread["words"]), "bread") || wide.I(bread["docs"]) != 4 || wide.I(bread["notes"]) != 3 || wide.I(bread["reader"]) != 1 {
		t.Fatalf("topics: %v", a93Section(rows, "topics"))
	}
	site := a93Find(rows, "sites", "example.com")
	if site == nil || wide.I(site["clips"]) != 3 || wide.I(site["reader"]) != 1 {
		t.Fatalf("sites: %v", a93Section(rows, "sites"))
	}
}

// A book finished, then a task with its words nine days later: followed
// by work after nine days; one 90 days later does not count.
func TestA93ReadingToWork(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	a93Blank(t, conn)
	a93Put(t, conn, "bookshelf_books", `app, record_id, date, path, title, tags, status, finished_on`, `
  ('bookshelf','book:1','2026-02-01','/books/1','The Sourdough Bread Book','baking','read','2026-03-01'),
  ('bookshelf','book:2','2026-02-01','/books/2','Knitting for Beginners','','read','2026-03-01')`)
	a93Put(t, conn, "tasks_tasks", a93TaskCols, `
  ('tasks','task:1','2026-03-10','/list/1?task=1','Bake sourdough bread',1,'Home','open',NULL,NULL,'2026-03-10',false,false,'',0,0),
  ('tasks','task:2','2026-06-01','/list/1?task=2','Knitting a scarf for beginners',1,'Home','open',NULL,NULL,'2026-06-01',false,false,'',0,0)`)
	rows := a93Run(t, conn, "follow-through", "reading-to-work")
	m := a93Section(rows, "matched")
	if len(m) != 1 || m[0]["title"] != "The Sourdough Bread Book" || wide.F(m[0]["days"]) != 9 {
		t.Fatalf("matched: %v", m)
	}
	if r := a93Find(rows, "apps", "Bookshelf"); r == nil || wide.I(r["finished"]) != 2 || wide.I(r["matches"]) != 1 {
		t.Fatalf("apps: %v", a93Section(rows, "apps"))
	}
}

// A calendar event at nine and time logged at ten: one step within two
// hours, an hour apart. Notes and tasks added on the same three days: a
// same-day pair of three days.
func TestA93WorkFlow(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	a93Blank(t, conn)
	a93Put(t, conn, "calendar_events", `app, record_id, date, path, title, all_day, started_at`,
		`('calendar','event:a','2026-05-04','/day/2026-05-04','Standup',false,'2026-05-04T09:00:00Z')`)
	a93Put(t, conn, "time_entries", `app, record_id, date, path, title, started_at`, `('time','entry:1','2026-05-04','/e/1','Work','2026-05-04T10:00:00Z')`)
	a93Put(t, conn, "notes_notes", `app, record_id, date, path, title`, `('notes','note:1','2026-05-04','/note/1','A'),('notes','note:2','2026-05-05','/note/2','B'),('notes','note:3','2026-05-06','/note/3','C')`)
	a93Put(t, conn, "tasks_tasks", `app, record_id, date, path, title, status`, `('tasks','task:1','2026-05-04','/t/1','A','open'),('tasks','task:2','2026-05-05','/t/2','B','open'),('tasks','task:3','2026-05-06','/t/3','C','open')`)
	rows := a93Run(t, conn, "work-flow")
	h := a93Find(rows, "hours", "Calendar event → Time logged")
	if h == nil || wide.I(h["n"]) != 1 || wide.F(h["gap"]) != 60 {
		t.Fatalf("hours: %v", a93Section(rows, "hours"))
	}
	if s := a93Find(rows, "same_day", "Note written + Task added"); s == nil || wide.I(s["n"]) != 3 || wide.F(s["share"]) != 1 {
		t.Fatalf("same day: %v", a93Section(rows, "same_day"))
	}
}

// The same task added four times (spelling aside) is a candidate, marked
// when a repeating one exists; a payee typed in by hand in three months at
// about the same amount is one (the odd amount left out); notes titled
// "Weekly 12", "Weekly 13", "Weekly 14" a week apart are weekly; a flow is
// already automated.
func TestA93AutomationCandidates(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	a93Blank(t, conn)
	a93Put(t, conn, "tasks_tasks", a93TaskCols, `
  ('tasks','task:1','2026-03-01','/list/1?task=1','Buy eggs',1,'Shop','done',NULL,'2026-03-02','2026-03-02',false,false,'',0,0),
  ('tasks','task:2','2026-03-08','/list/1?task=2','buy  Eggs!',1,'Shop','done',NULL,'2026-03-09','2026-03-09',false,false,'',0,0),
  ('tasks','task:3','2026-03-15','/list/1?task=3','Buy eggs',1,'Shop','done',NULL,'2026-03-16','2026-03-16',false,false,'',0,0),
  ('tasks','task:4','2026-03-22','/list/1?task=4','Buy eggs',1,'Shop','open',NULL,NULL,'2026-03-22',false,false,'',0,0),
  ('tasks','task:5','2026-01-01','/list/1?task=5','Buy eggs',1,'Shop','open',NULL,NULL,'2026-01-01',false,true,'',0,0)`)
	a93Put(t, conn, "money_transactions", `app, record_id, date, path, kind, amount, currency, payee, source`, `
  ('money','tx:1','2026-01-05','/tx/1','expense',-5000,'EUR','Cleaner','manual'),
  ('money','tx:2','2026-02-05','/tx/2','expense',-5200,'EUR','Cleaner','manual'),
  ('money','tx:3','2026-03-05','/tx/3','expense',-4900,'EUR','Cleaner','manual'),
  ('money','tx:4','2026-03-20','/tx/4','expense',-15000,'EUR','Cleaner','manual'),
  ('money','tx:5','2026-01-05','/tx/5','expense',-999,'EUR','Netflix','subscription'),
  ('money','tx:6','2026-02-05','/tx/6','expense',-999,'EUR','Netflix','subscription'),
  ('money','tx:7','2026-03-05','/tx/7','expense',-999,'EUR','Netflix','subscription')`)
	a93Put(t, conn, "notes_notes", `app, record_id, date, path, title, folder`, `
  ('notes','note:1','2026-03-02','/note/1','Weekly 12','Work'),('notes','note:2','2026-03-09','/note/2','Weekly 13','Work'),
  ('notes','note:3','2026-03-16','/note/3','Weekly 14','Work')`)
	a93Put(t, conn, "flows_flows", `app, record_id, date, path, name, enabled, trigger_kind, trigger_app, trigger_topic, runs`,
		`('flows','flow:1','2026-01-01','/flows/1','Paid invoices to income',true,'event','invoicing','invoice_paid',12)`)
	rows := a93Run(t, conn, "automation-candidates")
	tk := a93Section(rows, "tasks")
	if len(tk) != 1 || wide.I(tk[0]["n"]) != 4 || tk[0]["cadence"] != "weekly" || tk[0]["status"] != "a repeating task exists" {
		t.Fatalf("tasks: %v", tk)
	}
	m := a93Section(rows, "money")
	if len(m) != 1 || m[0]["title"] != "Cleaner" || wide.I(m[0]["n"]) != 3 || wide.I(m[0]["typical"]) != 5000 || m[0]["currency"] != "EUR" {
		t.Fatalf("money: %v", m)
	}
	n := a93Section(rows, "notes")
	if len(n) != 1 || wide.I(n[0]["n"]) != 3 || n[0]["cadence"] != "weekly" {
		t.Fatalf("notes: %v", n)
	}
	if a := a93Find(rows, "automated", "Paid invoices to income"); a == nil || a["status"] != "on" || wide.I(a["n"]) != 12 {
		t.Fatalf("automated: %v", a93Section(rows, "automated"))
	}
}
