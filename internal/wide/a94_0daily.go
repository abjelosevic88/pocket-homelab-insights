package wide

import (
	"fmt"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.4 Behaviour: the daily features every behaviour analysis reads.
//
// The step "daily" is one row per day with features from many apps. Its
// columns are a contract (the Flows output and the self-experiments read
// it; ClassifyDay names its keys):
//
//	date   VARCHAR  the day, YYYY-MM-DD
//	<key>  DOUBLE   one column per DayFeature.Key, in DayFeatures order;
//	                NULL where that feature's app has no data that day
//
// "No data that day": a count or a duration (meetings, minutes, photos) is
// 0 on a day inside the span of its app's records and NULL outside it (for
// Movement and Health, whose tracking can be off for days, only on days
// with a record of that app: a Movement day or stay, a Health reading or
// workout). Home, for time away, is the Movement place (and town) with the
// most stay minutes that year. A reading (steps, sleep, mood, weather) is NULL when nothing
// was read that day. The days run from the oldest record to the newest one
// that is not on a calendar, a trip or in a forecast (those can be in the
// future), at most six years; days with no feature at all are left out.
// It never depends on the clock.
//
// The file sorts first among the behaviour analyses, so "daily" is
// registered (with the experiments analysis, below) before the analyses
// that read it.

// DayFeature is one column of the daily step and the app it comes from.
type DayFeature struct {
	Key, Label, App string
}

// dayFeat is how a feature is worked out: q selects (d DATE, v DOUBLE),
// one row per day with records; zero: a count, 0 on covered days.
type dayFeat struct {
	DayFeature
	q    string
	zero bool
}

// dayCover is the days an app's records cover: q selects (d DATE); span:
// every day from its first to its last, else only those days.
type dayCover struct {
	q    string
	span bool
}

// mailOut and mailIn tell sent and received mail apart (junk, trash and
// drafts are neither).
const (
	mailOut = `folder_role = 'sent'`
	mailIn  = `coalesce(folder_role, '') NOT IN ('sent', 'junk', 'trash', 'drafts', 'spam', 'archive_sent')`
)

// the home place and town of Movement, per year (people move): where the
// most stay minutes were that year.
const mvHome = `(SELECT y, place_id FROM (SELECT substr(date, 1, 4) AS y, place_id, row_number() OVER (PARTITION BY substr(date, 1, 4) ORDER BY sum(coalesce(minutes, 0)) DESC, place_id) AS rn
  FROM movement_visits WHERE place_id <> 0 GROUP BY 1, 2) WHERE rn = 1)`
const mvTown = `(SELECT y, town FROM (SELECT substr(date, 1, 4) AS y, lower(city) AS town, row_number() OVER (PARTITION BY substr(date, 1, 4) ORDER BY sum(coalesce(minutes, 0)) DESC, lower(city)) AS rn
  FROM movement_visits WHERE coalesce(city, '') <> '' GROUP BY 1, 2) WHERE rn = 1)`

// weather at home: the place marked home in Pocket Weather, else the one
// with the longest diary (as day_context).
const wxHome = `(SELECT location_id FROM weather_days GROUP BY location_id ORDER BY max(CASE WHEN home THEN 1 ELSE 0 END) DESC, count(*) DESC, location_id LIMIT 1)`

func td(col string) string { return `TRY_CAST(` + col + ` AS DATE)` }

var dayFeats = []dayFeat{
	{DayFeature{"spent", "Spent (home currency)", "money"},
		`SELECT ` + td("date") + ` AS d, sum(amount_home) / 100.0 AS v FROM money_flow WHERE left_out = '' AND kind = 'expense' GROUP BY 1`, true},
	{DayFeature{"work_time", "Worked (Time), minutes", "time"},
		`SELECT ` + td("date") + ` AS d, sum(minutes) AS v FROM work_sessions WHERE left_out = '' AND app = 'time' GROUP BY 1`, true},
	{DayFeature{"work_invoicing", "Worked (Invoicing), minutes", "invoicing"},
		`SELECT ` + td("date") + ` AS d, sum(minutes) AS v FROM work_sessions WHERE left_out = '' AND app = 'invoicing' GROUP BY 1`, true},
	{DayFeature{"meetings", "Meetings", "calendar"},
		`SELECT ` + td("date") + ` AS d, count(*) AS v FROM calendar_events WHERE NOT all_day AND busy GROUP BY 1`, true},
	{DayFeature{"busy_min", "Busy in the calendar, minutes", "calendar"},
		`SELECT ` + td("date") + ` AS d, least(sum(coalesce(minutes, 0)), 1440) AS v FROM calendar_events WHERE NOT all_day AND busy GROUP BY 1`, true},
	{DayFeature{"with_people", "One-off events with others", "calendar"},
		`SELECT ` + td("date") + ` AS d, count(*) AS v FROM calendar_events WHERE NOT coalesce(recurring, false) AND series <> '' AND series IN (SELECT series FROM calendar_people WHERE series <> '') GROUP BY 1`, true},
	{DayFeature{"away_min", "Away from home, minutes", "movement"},
		`SELECT ` + td("v.date") + ` AS d, least(sum(coalesce(v.minutes, 0)), 1440) AS v FROM movement_visits v LEFT JOIN ` + mvHome + ` h ON h.y = substr(v.date, 1, 4)
  WHERE v.place_id <> 0 AND v.place_id IS DISTINCT FROM h.place_id GROUP BY 1`, true},
	{DayFeature{"out_of_town_min", "Out of your home town, minutes", "movement"},
		`SELECT ` + td("v.date") + ` AS d, least(sum(coalesce(v.minutes, 0)), 1440) AS v FROM movement_visits v LEFT JOIN ` + mvTown + ` h ON h.y = substr(v.date, 1, 4)
  WHERE coalesce(v.city, '') <> '' AND lower(v.city) IS DISTINCT FROM h.town GROUP BY 1`, true},
	{DayFeature{"distance_km", "Distance moved, km", "movement"},
		`SELECT ` + td("date") + ` AS d, sum(distance_km) AS v FROM movement_days GROUP BY 1`, true},
	{DayFeature{"on_trip", "On a trip (1 = yes)", "travel"},
		`SELECT DISTINCT CAST(unnest(generate_series(CAST(` + td("start_date") + ` AS TIMESTAMP), CAST(` + td("end_date") + ` AS TIMESTAMP), INTERVAL 1 DAY)) AS DATE) AS d, 1.0 AS v
  FROM travel_trips WHERE status <> 'cancelled' AND NOT coalesce(archived, false) AND ` + td("start_date") + ` <= ` + td("end_date") + ` AND date_diff('day', ` + td("start_date") + `, ` + td("end_date") + `) < 400`, true},
	{DayFeature{"place_visits", "Places visits", "places"},
		`SELECT ` + td("date") + ` AS d, count(*) AS v FROM places_visits WHERE NOT coalesce(planned, false) GROUP BY 1`, true},
	{DayFeature{"steps", "Steps", "health"},
		`SELECT ` + td("date") + ` AS d, max(value) AS v FROM health_measurements WHERE metric = 'steps' GROUP BY 1`, false},
	{DayFeature{"sleep_min", "Sleep, minutes", "health"},
		`SELECT d, max(v) AS v FROM (
    SELECT ` + td("date") + ` AS d, sum(asleep_s) / 60.0 AS v FROM health_nights WHERE coalesce(asleep_s, 0) > 0 GROUP BY 1
    UNION ALL SELECT ` + td("date") + `, max(value) FROM health_measurements WHERE metric = 'sleep_asleep' GROUP BY 1) GROUP BY d`, false},
	{DayFeature{"workout_min", "Workouts, minutes", "health"},
		`SELECT ` + td("date") + ` AS d, sum(coalesce(duration_s, 0)) / 60.0 AS v FROM health_workouts GROUP BY 1`, true},
	{DayFeature{"habits_done", "Habits done", "habits"},
		`SELECT ` + td("date") + ` AS d, count(*) FILTER (WHERE done) AS v FROM habits_checkins GROUP BY 1`, true},
	{DayFeature{"mood", "Mood (1 to 5)", "day"},
		`SELECT ` + td("date") + ` AS d, avg(mood) AS v FROM day_days WHERE mood BETWEEN 1 AND 5 GROUP BY 1`, false},
	{DayFeature{"music_min", "Music, minutes", "music"},
		`SELECT ` + td("date") + ` AS d, sum(CASE WHEN coalesce(ms_played, 0) > 0 THEN ms_played / 60000.0 ELSE coalesce(duration_s, 0) / 60.0 END) AS v FROM music_listens GROUP BY 1`, true},
	{DayFeature{"podcast_min", "Podcasts, minutes", "podcasts"},
		`SELECT ` + td("date") + ` AS d, sum(coalesce(minutes, 0)) AS v FROM podcasts_listens GROUP BY 1`, true},
	{DayFeature{"audiobook_min", "Audiobooks, minutes", "audiobooks"},
		`SELECT ` + td("date") + ` AS d, sum(coalesce(minutes, 0)) AS v FROM audiobooks_listens GROUP BY 1`, true},
	{DayFeature{"reading_min", "Reading (Library), minutes", "library"},
		`SELECT ` + td("date") + ` AS d, sum(CASE WHEN coalesce(minutes, 0) > 0 THEN minutes ELSE coalesce(seconds, 0) / 60.0 END) AS v FROM library_sessions GROUP BY 1`, true},
	{DayFeature{"notes_written", "Notes written", "notes"},
		`SELECT ` + td("date") + ` AS d, count(*) AS v FROM notes_notes GROUP BY 1`, true},
	{DayFeature{"tasks_done", "Tasks done", "tasks"},
		`SELECT ` + td("substr(done, 1, 10)") + ` AS d, count(*) AS v FROM tasks_tasks WHERE coalesce(done, '') <> '' GROUP BY 1`, true},
	{DayFeature{"photos", "Photos taken", "photos"},
		`SELECT ` + td("date") + ` AS d, count(*) AS v FROM photos_photos GROUP BY 1`, true},
	{DayFeature{"mail_sent", "Mail sent", "mail"},
		`SELECT ` + td("date") + ` AS d, count(*) AS v FROM mail_messages WHERE ` + mailOut + ` GROUP BY 1`, true},
	{DayFeature{"mail_received", "Mail received", "mail"},
		`SELECT ` + td("date") + ` AS d, count(*) AS v FROM mail_messages WHERE ` + mailIn + ` GROUP BY 1`, true},
	{DayFeature{"outing_min", "Outings (Trails), minutes", "trails"},
		`SELECT ` + td("date") + ` AS d, sum(coalesce(minutes, 0)) AS v FROM trails_outings WHERE status = 'done' GROUP BY 1`, true},
	{DayFeature{"outing_people", "Outing companions", "trails"},
		`SELECT ` + td("date") + ` AS d, sum(CASE WHEN coalesce(people, '') = '' THEN 0 ELSE len(string_split(people, ', ')) END) AS v FROM trails_outings WHERE status = 'done' GROUP BY 1`, true},
	{DayFeature{"t_max", "Top temperature, °C", "weather"},
		`SELECT ` + td("date") + ` AS d, max(t_max) AS v FROM weather_days WHERE location_id = ` + wxHome + ` AND t_max IS NOT NULL GROUP BY 1`, false},
	{DayFeature{"precip", "Rain and snow, mm", "weather"},
		`SELECT ` + td("date") + ` AS d, max(precip) AS v FROM weather_days WHERE location_id = ` + wxHome + ` AND precip IS NOT NULL GROUP BY 1`, false},
}

// dayCovers: the days each app's counts are 0 rather than unknown.
var dayCovers = map[string]dayCover{
	"money":      {`SELECT ` + td("date") + ` AS d FROM money_flow WHERE left_out = ''`, true},
	"time":       {`SELECT ` + td("date") + ` AS d FROM work_sessions WHERE left_out = '' AND app = 'time'`, true},
	"invoicing":  {`SELECT ` + td("date") + ` AS d FROM work_sessions WHERE left_out = '' AND app = 'invoicing'`, true},
	"calendar":   {`SELECT ` + td("date") + ` AS d FROM calendar_events WHERE NOT all_day`, true},
	"movement":   {`SELECT ` + td("date") + ` AS d FROM movement_days UNION SELECT ` + td("date") + ` FROM movement_visits`, false},
	"travel":     {`SELECT ` + td("start_date") + ` AS d FROM travel_trips WHERE status <> 'cancelled' UNION ALL SELECT ` + td("end_date") + ` FROM travel_trips WHERE status <> 'cancelled'`, true},
	"places":     {`SELECT ` + td("date") + ` AS d FROM places_visits WHERE NOT coalesce(planned, false)`, true},
	"health":     {`SELECT ` + td("date") + ` AS d FROM health_measurements UNION SELECT ` + td("date") + ` FROM health_workouts`, false},
	"habits":     {`SELECT ` + td("date") + ` AS d FROM habits_checkins`, true},
	"music":      {`SELECT ` + td("date") + ` AS d FROM music_listens`, true},
	"podcasts":   {`SELECT ` + td("date") + ` AS d FROM podcasts_listens`, true},
	"audiobooks": {`SELECT ` + td("date") + ` AS d FROM audiobooks_listens`, true},
	"library":    {`SELECT ` + td("date") + ` AS d FROM library_sessions`, true},
	"notes":      {`SELECT ` + td("date") + ` AS d FROM notes_notes`, true},
	"tasks":      {`SELECT ` + td("date") + ` AS d FROM tasks_tasks UNION ALL SELECT ` + td("substr(done, 1, 10)") + ` FROM tasks_tasks`, true},
	"photos":     {`SELECT ` + td("date") + ` AS d FROM photos_photos`, true},
	"mail":       {`SELECT ` + td("date") + ` AS d FROM mail_messages`, true},
	"trails":     {`SELECT ` + td("date") + ` AS d FROM trails_outings WHERE status = 'done'`, true},
}

// DayFeatures is every feature column of the daily step, with its app.
var DayFeatures = func() []DayFeature {
	out := make([]DayFeature, len(dayFeats))
	for i, f := range dayFeats {
		out[i] = f.DayFeature
	}
	return out
}()

// DayFeatureByKey finds a feature.
func DayFeatureByKey(key string) (DayFeature, bool) {
	for _, f := range DayFeatures {
		if f.Key == key {
			return f, true
		}
	}
	return DayFeature{}, false
}

// future apps: their dates can be ahead of the records (planned events,
// trips, forecasts), so they do not set the newest day.
var dayFuture = map[string]bool{"calendar": true, "travel": true, "weather": true}

// dailySQL builds the daily step from dayFeats and dayCovers.
func dailySQL() string {
	var b strings.Builder
	b.WriteString("WITH ")
	var all []string
	for i, f := range dayFeats {
		fmt.Fprintf(&b, "f%d AS (SELECT d, CAST(v AS DOUBLE) AS v FROM (%s) WHERE d IS NOT NULL),\n", i, f.q)
		all = append(all, fmt.Sprintf("SELECT d, %s AS app FROM f%d", Lit(f.App), i))
	}
	apps := []string{}
	seen := map[string]bool{}
	for _, f := range dayFeats {
		if c, ok := dayCovers[f.App]; ok && !seen[f.App] {
			seen[f.App] = true
			apps = append(apps, f.App)
			if c.span {
				fmt.Fprintf(&b, "c_%s AS (SELECT min(d) AS lo, max(d) AS hi FROM (%s) WHERE d IS NOT NULL),\n", f.App, c.q)
			} else {
				fmt.Fprintf(&b, "c_%s AS (SELECT DISTINCT d FROM (%s) WHERE d IS NOT NULL),\n", f.App, c.q)
			}
		}
	}
	future := []string{}
	for a := range dayFuture {
		future = append(future, Lit(a))
	}
	fmt.Fprintf(&b, "alld AS (%s),\n", strings.Join(all, " UNION ALL "))
	fmt.Fprintf(&b, "hi AS (SELECT coalesce(max(d) FILTER (WHERE app NOT IN (%s)), max(d)) AS hi FROM alld),\n", strings.Join(sortedStrings(future), ", "))
	b.WriteString("bounds AS (SELECT greatest((SELECT min(d) FROM alld), hi - INTERVAL 2191 DAY) AS lo, hi FROM hi),\n")
	b.WriteString("days AS (SELECT CAST(unnest(generate_series(CAST(lo AS TIMESTAMP), CAST(hi AS TIMESTAMP), INTERVAL 1 DAY)) AS DATE) AS d FROM bounds WHERE lo IS NOT NULL),\n")
	b.WriteString("t AS (SELECT strftime(days.d, '%Y-%m-%d') AS date")
	for i, f := range dayFeats {
		c, ok := dayCovers[f.App]
		switch {
		case !f.zero || !ok:
			fmt.Fprintf(&b, ",\n  f%d.v AS %s", i, f.Key)
		case c.span:
			fmt.Fprintf(&b, ",\n  CASE WHEN days.d BETWEEN c_%s.lo AND c_%s.hi THEN coalesce(f%d.v, 0) END AS %s", f.App, f.App, i, f.Key)
		default:
			fmt.Fprintf(&b, ",\n  CASE WHEN c_%s.d IS NOT NULL THEN coalesce(f%d.v, 0) END AS %s", f.App, i, f.Key)
		}
	}
	b.WriteString("\nFROM days")
	for i := range dayFeats {
		fmt.Fprintf(&b, "\nLEFT JOIN f%d ON f%d.d = days.d", i, i)
	}
	for _, a := range apps {
		if dayCovers[a].span {
			fmt.Fprintf(&b, "\nCROSS JOIN c_%s", a)
		} else {
			fmt.Fprintf(&b, "\nLEFT JOIN c_%s ON c_%s.d = days.d", a, a)
		}
	}
	keys := make([]string, len(dayFeats))
	for i, f := range dayFeats {
		keys[i] = f.Key
	}
	fmt.Fprintf(&b, ")\nSELECT * FROM t WHERE coalesce(%s) IS NOT NULL ORDER BY date", strings.Join(keys, ", "))
	return b.String()
}

func sortedStrings(v []string) []string {
	out := append([]string(nil), v...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// dailyReads are the tables the daily features read.
var dailyReads = []string{"money_flow", "work_sessions", "calendar_events", "calendar_people", "movement_visits", "movement_days",
	"travel_trips", "places_visits", "health_measurements", "health_nights", "health_workouts", "habits_checkins", "day_days",
	"music_listens", "podcasts_listens", "audiobooks_listens", "library_sessions", "notes_notes", "tasks_tasks", "photos_photos",
	"mail_messages", "trails_outings", "weather_days"}

// dayApps are the apps of the daily features, once each, in order.
func dayApps() []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range DayFeatures {
		if !seen[f.App] {
			seen[f.App] = true
			out = append(out, f.App)
		}
	}
	return out
}

// coverageSQL: one row per feature, how many days have it.
func coverageSQL() string {
	parts := make([]string, len(dayFeats))
	for i, f := range dayFeats {
		parts[i] = fmt.Sprintf(`SELECT 'features' AS section, %d AS pos, %s AS key, %s AS title, %s AS app, count(%s) AS days,
  min(date) FILTER (WHERE %s IS NOT NULL) AS first, max(date) FILTER (WHERE %s IS NOT NULL) AS last, avg(%s) AS mean FROM daily`,
			i, Lit(f.Key), Lit(f.Label), Lit(f.App), f.Key, f.Key, f.Key, f.Key)
	}
	return "SELECT * FROM (" + strings.Join(parts, "\nUNION ALL\n") + ") WHERE days > 0"
}

// dailyStep is the shared daily step (registered once, with experiments).
var dailyStep = model.Step{
	Name:  "daily",
	Doc:   "One row per day with features from many apps (money spent, hours worked, meetings, time away, steps, sleep, habits, mood, listening, notes, tasks, photos, mail, the weather): the behaviour analyses' shared input. NULL where an app has no data that day.",
	Reads: dailyReads,
	SQL:   dailySQL(),
	Checks: []model.Check{
		{Kind: model.Unique, Col: "date", Doc: "one row per day"},
		{Kind: model.DateFormat, Col: "date", Doc: "dates are YYYY-MM-DD"},
	},
}

func init() {
	Register(&Analysis{
		ID: "experiments", Name: "Self-experiments", Area: "9.4",
		Doc:      "Change one thing for a while (go to bed earlier, walk at lunch, no coffee after noon) and see whether a day's outcome moves: on the days you tried it against the days you did not, overall and by type of day.",
		Method:   "You name the change, the outcome (one of the daily features below), and the days it ran: from a start to an end date, or every other day. The baseline is the period you give, else as many days right before the start (at least 14); for every other day, the days in between. Insights compares the outcome's average on experiment days with baseline days, with an effect size (the difference in standard deviations) and a permutation test: how often shuffling the days at random gives a difference as large (5,000 shuffles). It says when there are too few days (fewer than 7 on either side, 4 within a type of day). Types of day come from the day-type rules, using only apps at the outcome's privacy tier or looser, and never the outcome itself. The table below lists each daily feature and how many days have it.",
		Caveat:   "An experiment shows what happened on these days, not why: other things change too. Run it long enough, and again, before you trust it.",
		Optional: dayApps(),
		Page:     "/analyses/experiments",
		Steps: []model.Step{dailyStep, {
			Name: "an_experiments", Doc: "Each daily feature and the days that have it (the outcomes a self-experiment can measure).",
			Reads: []string{"daily"},
			SQL:   coverageSQL(),
		}},
		Columns: []Column{
			{Key: "title", Label: "Feature", Kind: Text},
			{Key: "app", Label: "App", Kind: Text, Wide: true},
			{Key: "days", Label: "Days", Kind: Int},
			{Key: "mean", Label: "Average", Kind: Num},
			{Key: "first", Label: "From", Kind: Date},
			{Key: "last", Label: "To", Kind: Date},
		},
		Sections: []Section{{Key: "features", Title: "Daily features", Doc: "What a self-experiment can measure, and how many days have it."}},
		Tiles: []Tile{
			{Label: "Features with data", Agg: "count", Kind: Int, Note: "daily features with at least one day"},
			{Label: "Most days", Agg: "max", Col: "days", Kind: Int},
		},
		Sort: "pos",
	})
}
