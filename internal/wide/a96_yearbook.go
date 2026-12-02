package wide

import (
	"strconv"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.6 Yearly: the yearbook, one list per year of what the person's apps
// counted, each line opening the record behind it.
//
// Sections are the years. A declaration cannot add sections as the data
// grows, so every year from 1990 to 2099 is declared, newest first; the page
// shows only the years that have rows, the newest as the first tab. One
// section per year (rather than one per kind of highlight) reads as a
// yearbook: open a year, see that year.
//
// Each highlight is one row: title, value and its unit (count, minutes,
// money in minor units, km, or a name), shown (the value as text, since one
// column cannot carry a different unit on each row), detail, the record it
// opens (app + path: the top one) and refs (a few more). "Now" is the
// newest record, not today, and a year whose records stop before 31
// December says "so far".

// refSQL is a refs entry ("app|path|label") built in SQL.
func refSQL(app, path, label string) string {
	return "'" + app + "|' || coalesce(" + path + ", '') || '|' || replace(coalesce(CAST(" + label + " AS VARCHAR), ''), '|', '/')"
}

// nSQL is a count with its noun ("1 stay", "3 stays") in SQL.
func nSQL(expr, one, many string) string {
	return "(format('{:,} ', " + expr + ") || CASE WHEN (" + expr + ") = 1 THEN '" + one + "' ELSE '" + many + "' END)"
}

// yearSections are the years, newest first.
func yearSections() []Section {
	var out []Section
	for y := 2099; y >= 1990; y-- {
		out = append(out, Section{Key: strconv.Itoa(y), Title: strconv.Itoa(y)})
	}
	return out
}

// yearbookSelect turns the highlights CTE h (year, ord, key, title, value,
// unit, label, detail, app, path, refs, currency, d_last, anchor) into the
// result: the last ten years up to the newest record's, with a line saying
// how far the newest year goes when it is not over.
func yearbookSelect(h string) string {
	return `WITH ` + h + `,
lim AS (
  SELECT d, substr(d, 1, 4) AS y FROM (
    SELECT coalesce(max(d_last) FILTER (WHERE anchor), max(d_last)) AS d FROM h WHERE regexp_matches(coalesce(d_last, ''), '^\d{4}-\d{2}-\d{2}')
  ) WHERE d IS NOT NULL
)
SELECT h.year AS section, h.ord, h.key, h.title, CAST(h.value AS DOUBLE) AS value, h.unit,
  CASE h.unit
    WHEN 'money' THEN trim(format('{:,} {}', CAST(round(h.value / 100) AS BIGINT), coalesce(h.currency, '')))
    WHEN 'minutes' THEN CASE WHEN h.value >= 60 THEN format('{:,} h', CAST(round(h.value / 60) AS BIGINT)) ELSE format('{} min', CAST(round(h.value) AS BIGINT)) END
    WHEN 'km' THEN format('{:,} km', CAST(round(h.value) AS BIGINT))
    WHEN 'text' THEN h.label
    ELSE format('{:,}', CAST(round(h.value) AS BIGINT))
  END AS shown,
  coalesce(h.detail, '') AS detail, coalesce(h.app, '') AS app, coalesce(h.path, '') AS path,
  coalesce(h.refs, CAST([] AS VARCHAR[])) AS refs, h.currency,
  CASE WHEN h.year = lim.y THEN h.key ELSE '' END AS latest
FROM h, lim
WHERE regexp_matches(coalesce(h.year, ''), '^\d{4}$') AND h.year BETWEEN '1990' AND lim.y AND CAST(h.year AS INTEGER) > CAST(lim.y AS INTEGER) - 10
UNION ALL BY NAME
SELECT y AS section, 0 AS ord, 'covers' AS key, 'Records up to' AS title, CAST(NULL AS DOUBLE) AS value, 'text' AS unit,
  strftime(CAST(d AS DATE), '%-d %B') || ' (so far)' AS shown,
  'This year is not over in your records yet, so its numbers are so far.' AS detail, '' AS app, '' AS path,
  CAST([] AS VARCHAR[]) AS refs, CAST(NULL AS VARCHAR) AS currency, 'covers' AS latest
FROM lim WHERE substr(d, 6, 5) <> '12-31'`
}

// yearbookH is every highlight, one row per year (car costs: per year and
// currency).
var yearbookH = `home AS (SELECT max(value) AS cur FROM state_meta WHERE key = 'money.home_currency'),
base AS (SELECT max(value) AS cur FROM state_meta WHERE key = 'invoicing.base_currency'),
src AS (SELECT CASE WHEN (SELECT count(*) FROM movement_visits) > 0 THEN 'movement' ELSE 'places' END AS app),
pv AS (
  SELECT 'movement' AS app, CAST(place_id AS VARCHAR) AS pid, place, city, date FROM movement_visits
  WHERE coalesce(date, '') <> '' AND place_id <> 0 AND (SELECT app FROM src) = 'movement'
  UNION ALL
  SELECT 'places', CAST(place_id AS VARCHAR), place, city, date FROM places_visits
  WHERE NOT coalesce(planned, false) AND coalesce(date, '') <> '' AND place_id <> 0 AND (SELECT app FROM src) = 'places'
),
pvy AS (
  SELECT pv.app, substr(pv.date, 1, 4) AS year, pv.pid, mode(pv.place) AS place, count(*) AS n, max(pv.date) AS dl, max(coalesce(mp.path, pp.path)) AS path
  FROM pv LEFT JOIN movement_places mp ON pv.app = 'movement' AND mp.record_id = 'place:' || pv.pid
  LEFT JOIN places_places pp ON pv.app = 'places' AND pp.record_id = 'place:' || pv.pid
  GROUP BY pv.app, substr(pv.date, 1, 4), pv.pid
),
towns AS (SELECT substr(date, 1, 4) AS year, city, count(DISTINCT date) AS days, max(date) AS dl FROM pv WHERE coalesce(city, '') <> '' GROUP BY 1, 2),
newp AS (
  SELECT 'movement' AS app, name, path, first_visit AS first, visits FROM movement_places
  WHERE NOT coalesce(hidden, false) AND coalesce(first_visit, '') <> '' AND (SELECT app FROM src) = 'movement'
  UNION ALL
  SELECT 'places', mode(v.place), max(p.path), min(v.date), count(*) FROM places_visits v LEFT JOIN places_places p ON p.record_id = 'place:' || CAST(v.place_id AS VARCHAR)
  WHERE NOT coalesce(v.planned, false) AND coalesce(v.date, '') <> '' AND v.place_id <> 0 AND (SELECT app FROM src) = 'places'
  GROUP BY v.place_id
),
dist AS (
  SELECT date, distance_km AS km, moving_minutes AS mins, path FROM movement_days WHERE coalesce(date, '') <> ''
  UNION ALL
  SELECT date, sum(distance_km), sum(minutes), max(path) FROM movement_journeys
  WHERE coalesce(date, '') <> '' AND (SELECT count(*) FROM movement_days) = 0 GROUP BY date
),
books AS (
  SELECT 'bookshelf' AS app, 1 AS pref, b.title, b.path, r.finished_on AS d
  FROM bookshelf_reads r JOIN bookshelf_books b ON b.record_id = 'book:' || CAST(r.book_id AS VARCHAR)
  WHERE NOT coalesce(r.abandoned, false) AND coalesce(r.finished_on, '') <> ''
  UNION ALL
  SELECT 'bookshelf', 1, b.title, b.path, b.finished_on FROM bookshelf_books b
  WHERE coalesce(b.finished_on, '') <> '' AND NOT EXISTS (SELECT 1 FROM bookshelf_reads r
    WHERE 'book:' || CAST(r.book_id AS VARCHAR) = b.record_id AND NOT coalesce(r.abandoned, false) AND coalesce(r.finished_on, '') <> '')
  UNION ALL
  SELECT 'library', 2, title, path, finished FROM library_reads WHERE status = 'read' AND coalesce(finished, '') <> ''
  UNION ALL
  SELECT 'audiobooks', 3, title, path, date FROM audiobooks_finishes WHERE coalesce(date, '') <> ''
),
booky AS (
  SELECT substr(d, 1, 4) AS year, lower(trim(title)) AS k, arg_min(app, pref) AS app, arg_min(path, pref) AS path, arg_min(title, pref) AS title, max(d) AS d
  FROM books WHERE coalesce(trim(title), '') <> '' GROUP BY 1, 2
),
art AS (
  SELECT substr(date, 1, 4) AS year, artist, count(*) AS n, mode(album_id) AS album, max(date) AS dl
  FROM music_listens WHERE coalesce(date, '') <> '' AND coalesce(artist, '') <> '' GROUP BY 1, 2
),
plays AS (SELECT substr(date, 1, 4) AS year, count(*) AS n FROM music_listens WHERE coalesce(date, '') <> '' GROUP BY 1),
phm AS (
  SELECT substr(date, 1, 7) AS month, count(*) AS n, count(*) FILTER (WHERE media_type = 'video') AS videos,
    arg_max(path, CASE WHEN favorite THEN '1' ELSE '0' END || coalesce(taken_at, date)) AS top, max(date) AS dl,
    list(` + refSQL("photos", "path", "date") + ` ORDER BY taken_at DESC) FILTER (WHERE favorite) AS favs
  FROM photos_photos WHERE coalesce(date, '') <> '' GROUP BY 1
),
hab AS (
  SELECT substr(c.date, 1, 4) AS year, c.habit, count(*) FILTER (WHERE c.done) AS done, count(*) AS marked, max(c.date) AS dl, max(h.path) AS path
  FROM habits_checkins c LEFT JOIN habits_habits h ON h.record_id = 'habit:' || c.habit_id
  WHERE c.type = 'habit' AND coalesce(c.date, '') <> '' GROUP BY 1, 2
),
wk AS (
  SELECT substr(w.date, 1, 4) AS year, coalesce(nullif(w.client, ''), nullif(w.time_client, ''), nullif(w.project, ''), 'No client') AS who,
    max(c.path) AS path, sum(w.minutes) AS m, count(*) AS n, max(w.date) AS dl
  FROM work_sessions w LEFT JOIN invoicing_clients c ON c.record_id = w.client_id
  WHERE w.left_out = '' AND coalesce(w.date, '') <> '' GROUP BY 1, 2
),
h AS (
  SELECT substr(date, 1, 4) AS year, CASE kind WHEN 'expense' THEN 1 ELSE 2 END AS ord,
    CASE kind WHEN 'expense' THEN 'spent' ELSE 'earned' END AS key, CASE kind WHEN 'expense' THEN 'Money spent' ELSE 'Money earned' END AS title,
    sum(amount_home) AS value, 'money' AS unit,
    CASE kind WHEN 'expense' THEN ` + nSQL("count(*)", "payment", "payments") + ` ELSE ` + nSQL("count(*)", "income", "incomes") + ` END || ', as Money counts them' AS detail,
    'money' AS app, arg_max(path, amount_home) AS path,
    list(` + refSQL("money", "path", "coalesce(nullif(payee, ''), nullif(description, ''), category_top)") + ` ORDER BY amount_home DESC)[1:3] AS refs,
    (SELECT cur FROM home) AS currency, max(date) AS d_last, false AS anchor
  FROM money_flow WHERE left_out = '' AND kind IN ('expense', 'income') AND amount_home IS NOT NULL AND coalesce(date, '') <> ''
  GROUP BY substr(date, 1, 4), kind
  UNION ALL BY NAME
  SELECT year, 3 AS ord, 'hours' AS key, 'Hours worked' AS title, sum(m) AS value, 'minutes' AS unit,
    ` + nSQL("sum(n)", "session", "sessions") + ` || '; most for ' || arg_max(who, m) AS detail,
    'invoicing' AS app, arg_max(path, m) AS path,
    (list(` + refSQL("invoicing", "path", "who") + ` ORDER BY m DESC) FILTER (WHERE path IS NOT NULL))[1:3] AS refs,
    max(dl) AS d_last, true AS anchor
  FROM wk GROUP BY year
  UNION ALL BY NAME
  SELECT substr(date, 1, 4) AS year, 4 AS ord, 'invoiced' AS key, 'Invoiced (before tax)' AS title, sum(net_base) AS value, 'money' AS unit,
    ` + nSQL("count(*)", "invoice", "invoices") + ` AS detail, 'invoicing' AS app, arg_max(path, net_base) AS path,
    list(` + refSQL("invoicing", "path", "'Invoice ' || number || ' · ' || client") + ` ORDER BY net_base DESC)[1:3] AS refs,
    (SELECT cur FROM base) AS currency, max(date) AS d_last, false AS anchor
  FROM invoices_base WHERE left_out = '' AND net_base IS NOT NULL AND coalesce(date, '') <> '' GROUP BY 1
  UNION ALL BY NAME
  SELECT substr(date, 1, 4) AS year, 5 AS ord, 'car' AS key, 'Car costs' AS title, sum(amount) AS value, 'money' AS unit,
    ` + nSQL("count(*)", "cost", "costs") + ` || ' logged in Garage' AS detail, 'garage' AS app, arg_max(path, amount) AS path,
    list(` + refSQL("garage", "path", "coalesce(nullif(title, ''), kind)") + ` ORDER BY amount DESC)[1:3] AS refs,
    upper(currency) AS currency, max(date) AS d_last, true AS anchor
  FROM garage_costs WHERE coalesce(date, '') <> '' GROUP BY substr(date, 1, 4), upper(currency)
  UNION ALL BY NAME
  SELECT year, 6 AS ord, 'places' AS key, 'Places visited' AS title, count(*) AS value, 'count' AS unit,
    'most often: ' || arg_max(place, n) || ' (' || ` + nSQL("max(n)", "stay", "stays") + ` || ')' AS detail, any_value(app) AS app, arg_max(path, n) AS path,
    (list(` + refSQL("' || app || '", "path", "place") + ` ORDER BY n DESC) FILTER (WHERE path IS NOT NULL))[1:3] AS refs,
    max(dl) AS d_last, true AS anchor
  FROM pvy GROUP BY year
  UNION ALL BY NAME
  SELECT year, 7 AS ord, 'towns' AS key, 'Towns' AS title, count(*) AS value, 'count' AS unit,
    'most days in ' || arg_max(city, days) || ' (' || ` + nSQL("max(days)", "day", "days") + ` || ')' AS detail, max(dl) AS d_last, true AS anchor
  FROM towns GROUP BY year
  UNION ALL BY NAME
  SELECT substr(first, 1, 4) AS year, 8 AS ord, 'new_places' AS key, 'New places' AS title, count(*) AS value, 'count' AS unit,
    'places you went to for the first time' AS detail, any_value(app) AS app, arg_max(path, visits) AS path,
    list(` + refSQL("' || app || '", "path", "name") + ` ORDER BY visits DESC)[1:3] AS refs,
    max(first) AS d_last, true AS anchor
  FROM newp GROUP BY 1
  UNION ALL BY NAME
  SELECT substr(start_date, 1, 4) AS year, 9 AS ord, 'trips' AS key, 'Trips' AS title, count(*) AS value, 'count' AS unit,
    ` + nSQL("sum(coalesce(days, 0))", "day", "days") + ` || ' away' AS detail, 'travel' AS app, arg_max(path, days) AS path,
    list(` + refSQL("travel", "path", "coalesce(nullif(name, ''), destination)") + ` ORDER BY start_date)[1:3] AS refs,
    max(start_date) AS d_last, false AS anchor
  FROM travel_trips WHERE coalesce(start_date, '') <> '' AND coalesce(status, '') NOT IN ('planning', 'upcoming', 'cancelled') GROUP BY 1
  UNION ALL BY NAME
  SELECT substr(date, 1, 4) AS year, 10 AS ord, 'distance' AS key, 'Distance moved' AS title, sum(km) AS value, 'km' AS unit,
    ` + nSQL("CAST(round(sum(coalesce(mins, 0)) / 60) AS BIGINT)", "hour", "hours") + ` || ' on the move; most on ' || strftime(CAST(arg_max(date, km) AS DATE), '%-d %B') AS detail,
    'movement' AS app, arg_max(path, km) AS path,
    list(` + refSQL("movement", "path", "date || ' · ' || CAST(round(km) AS BIGINT) || ' km'") + ` ORDER BY km DESC)[1:3] AS refs,
    max(date) AS d_last, true AS anchor
  FROM dist WHERE km > 0 GROUP BY 1
  UNION ALL BY NAME
  SELECT substr(date, 1, 4) AS year, 11 AS ord, 'outings' AS key, 'Outings' AS title, count(*) AS value, 'count' AS unit,
    format('{:,} km, {:,} m climbed', CAST(round(sum(coalesce(distance_m, 0)) / 1000) AS BIGINT), CAST(round(sum(coalesce(gain_m, 0))) AS BIGINT)) AS detail,
    'trails' AS app, arg_max(path, distance_m) AS path,
    list(` + refSQL("trails", "path", "coalesce(nullif(title, ''), nullif(route_name, ''), activity)") + ` ORDER BY distance_m DESC)[1:3] AS refs,
    max(date) AS d_last, true AS anchor
  FROM trails_outings WHERE status = 'done' AND coalesce(date, '') <> '' GROUP BY 1
  UNION ALL BY NAME
  SELECT year, 12 AS ord, 'books' AS key, 'Books finished' AS title, count(*) AS value, 'count' AS unit,
    concat_ws(', ', CASE WHEN count(*) FILTER (WHERE app <> 'audiobooks') > 0 THEN format('{} read', count(*) FILTER (WHERE app <> 'audiobooks')) END,
      CASE WHEN count(*) FILTER (WHERE app = 'audiobooks') > 0 THEN format('{} listened to', count(*) FILTER (WHERE app = 'audiobooks')) END) AS detail,
    arg_max(app, d) AS app, arg_max(path, d) AS path,
    list(` + refSQL("' || app || '", "path", "title") + ` ORDER BY d DESC)[1:3] AS refs,
    max(d) AS d_last, true AS anchor
  FROM booky GROUP BY year
  UNION ALL BY NAME
  SELECT a.year, 13 AS ord, 'artist' AS key, 'Most played artist' AS title, max(a.n) AS value, 'text' AS unit, arg_max(a.artist, a.n) AS label,
    ` + nSQL("max(a.n)", "play", "plays") + ` || ' of ' || format('{:,}', max(p.n)) || ' in all' AS detail, 'music' AS app, '/albums/' || arg_max(a.album, a.n) AS path,
    list(` + refSQL("music", "'/albums/' || a.album", "a.artist || ' (' || a.n || ')'") + ` ORDER BY a.n DESC)[1:3] AS refs,
    max(a.dl) AS d_last, true AS anchor
  FROM art a JOIN plays p ON p.year = a.year GROUP BY a.year
  UNION ALL BY NAME
  SELECT substr(finished_on, 1, 4) AS year, 14 AS ord, 'podcasts' AS key, 'Podcast episodes finished' AS title, count(*) AS value, 'count' AS unit,
    format('most from {}', mode(show_title)) AS detail, 'podcasts' AS app, arg_max(path, finished_on) AS path,
    list(` + refSQL("podcasts", "path", "title") + ` ORDER BY finished_on DESC)[1:3] AS refs,
    max(finished_on) AS d_last, true AS anchor
  FROM podcasts_episodes WHERE finished AND coalesce(finished_on, '') <> '' GROUP BY 1
  UNION ALL BY NAME
  SELECT substr(date, 1, 4) AS year, 15 AS ord, 'notes' AS key, 'Notes written' AS title, count(*) AS value, 'count' AS unit,
    format('{:,} words in them now', sum(coalesce(words, 0))) AS detail, 'notes' AS app, arg_max(path, words) AS path,
    list(` + refSQL("notes", "path", "coalesce(nullif(title, ''), 'Untitled note')") + ` ORDER BY words DESC)[1:3] AS refs,
    max(date) AS d_last, true AS anchor
  FROM notes_notes WHERE coalesce(date, '') <> '' GROUP BY 1
  UNION ALL BY NAME
  SELECT substr(done, 1, 4) AS year, 16 AS ord, 'tasks' AS key, 'Tasks done' AS title, count(*) AS value, 'count' AS unit,
    format('most in {}', mode(coalesce(nullif(list, ''), 'Inbox'))) AS detail, 'tasks' AS app, arg_max(path, done) AS path,
    list(` + refSQL("tasks", "path", "title") + ` ORDER BY done DESC)[1:3] AS refs,
    max(done) AS d_last, true AS anchor
  FROM tasks_tasks WHERE status = 'done' AND coalesce(done, '') <> '' GROUP BY 1
  UNION ALL BY NAME
  SELECT year, 17 AS ord, 'habits' AS key, 'Habit days kept' AS title, sum(done) AS value, 'count' AS unit,
    format('{:,} of ', sum(done)) || ` + nSQL("sum(marked)", "marked day", "marked days") + ` || ' done; kept most: ' || arg_max(habit, done) AS detail,
    'habits' AS app, arg_max(path, done) AS path,
    (list(` + refSQL("habits", "path", "habit || ' (' || "+nSQL("done", "day", "days")+" || ')'") + ` ORDER BY done DESC) FILTER (WHERE done > 0))[1:3] AS refs,
    max(dl) AS d_last, true AS anchor
  FROM hab GROUP BY year
  UNION ALL BY NAME
  SELECT substr(month, 1, 4) AS year, 18 AS ord, 'photos' AS key, 'Photos and videos taken' AS title, sum(n) AS value, 'count' AS unit,
    'most in ' || strftime(CAST(arg_max(month, n) || '-01' AS DATE), '%B') || format(' ({:,})', max(n)) || CASE WHEN sum(videos) > 0 THEN '; ' || ` + nSQL("sum(videos)", "video", "videos") + ` ELSE '' END AS detail,
    'photos' AS app, arg_max(top, n) AS path,
    coalesce((flatten(list(favs ORDER BY month DESC) FILTER (WHERE favs IS NOT NULL)))[1:3],
      (list(` + refSQL("photos", "top", "strftime(CAST(month || '-01' AS DATE), '%B')") + ` ORDER BY n DESC))[1:3]) AS refs,
    max(dl) AS d_last, true AS anchor
  FROM phm GROUP BY 1
  UNION ALL BY NAME
  SELECT substr(delivered_on, 1, 4) AS year, 19 AS ord, 'parcels' AS key, 'Parcels received' AS title, count(*) AS value, 'count' AS unit,
    format('most from {}', mode(coalesce(nullif(shop, ''), carrier))) AS detail, 'parcels' AS app, arg_max(path, delivered_on) AS path,
    list(` + refSQL("parcels", "path", "coalesce(nullif(title, ''), shop)") + ` ORDER BY delivered_on DESC)[1:3] AS refs,
    max(delivered_on) AS d_last, true AS anchor
  FROM parcels_parcels WHERE direction = 'in' AND status = 'delivered' AND coalesce(delivered_on, '') <> '' GROUP BY 1
  UNION ALL BY NAME
  SELECT substr(bought_date, 1, 4) AS year, 20 AS ord, 'wishes' AS key, 'Wishes bought' AS title, count(*) AS value, 'count' AS unit,
    'things from your wish lists marked bought' AS detail, 'wishlist' AS app, arg_max(path, bought_date) AS path,
    list(` + refSQL("wishlist", "path", "title") + ` ORDER BY bought_date DESC)[1:3] AS refs,
    max(bought_date) AS d_last, true AS anchor
  FROM wishlist_wishes WHERE status = 'bought' AND coalesce(bought_date, '') <> '' GROUP BY 1
)`

// yearbookHealthH is Health's workouts per year (Tier C, so an analysis of
// its own: the yearbook stays Tier A/B).
var yearbookHealthH = `h AS (
  SELECT substr(date, 1, 4) AS year, 1 AS ord, 'workouts' AS key, 'Workouts' AS title, count(*) AS value, 'count' AS unit,
    CAST(NULL AS VARCHAR) AS label, CAST(NULL AS VARCHAR) AS currency,
    format('most often: {}', mode(coalesce(nullif(name, ''), kind))) AS detail, 'health' AS app, arg_max(path, duration_s) AS path,
    list(` + refSQL("health", "path", "coalesce(nullif(name, ''), kind) || ' · ' || date") + ` ORDER BY duration_s DESC)[1:3] AS refs,
    max(date) AS d_last, true AS anchor
  FROM health_workouts WHERE coalesce(date, '') <> '' GROUP BY 1
  UNION ALL BY NAME
  SELECT substr(date, 1, 4) AS year, 2 AS ord, 'workout_time' AS key, 'Time working out' AS title, sum(coalesce(duration_s, 0)) / 60.0 AS value, 'minutes' AS unit,
    format('longest: {} min', CAST(round(max(duration_s) / 60.0) AS BIGINT)) AS detail, max(date) AS d_last, true AS anchor
  FROM health_workouts WHERE coalesce(date, '') <> '' GROUP BY 1 HAVING sum(coalesce(duration_s, 0)) > 0
  UNION ALL BY NAME
  SELECT substr(date, 1, 4) AS year, 3 AS ord, 'workout_km' AS key, 'Distance in workouts' AS title, sum(distance_m) / 1000.0 AS value, 'km' AS unit,
    ` + nSQL("count(*) FILTER (WHERE distance_m > 0)", "workout with a distance", "workouts with a distance") + ` AS detail, max(date) AS d_last, true AS anchor
  FROM health_workouts WHERE coalesce(date, '') <> '' GROUP BY 1 HAVING sum(coalesce(distance_m, 0)) > 0
)`

var yearColumns = []Column{
	{Key: "title", Label: "Highlight", Kind: Text},
	{Key: "shown", Label: "Total", Kind: Text},
	{Key: "detail", Label: "More", Kind: Text, Wide: true},
}

func init() {
	Register(&Analysis{
		ID: "yearbook", Name: "Your year", Area: "9.6",
		Doc:    "One page per year: what you spent and earned, worked, where you went, what you read, played, wrote, finished and kept up, from every app that has it. Each line opens the record behind it.",
		Method: "One line per highlight per year, only when its app has records that year; the last ten years up to your newest record (not today), and a year whose records stop before 31 December is marked so far. Money spent and earned: Money's income and expenses in its home currency, transfers left out, as Money counts them (possible duplicates are not taken out here). Hours worked: work sessions from Invoicing and Pocket Time, each once. Invoiced: sent invoices before tax in Invoicing's base currency. Car costs: Garage's costs per currency. Places and towns: Movement's stays (Places' visits when Movement is not linked); new places are those first visited that year (the first year of an app's records makes every place new). Trips: Travel trips that started (planned and cancelled ones left out). Distance: Movement's daily km. Outings: Trails outings done. Books finished: Bookshelf reads finished (not given up), Library reads and Audiobooks finishes; a book with the same title finished in two apps the same year counts once. Most played artist: Music plays. Podcast episodes finished, notes written (by the day they were made), tasks done (by the day they were done), habit days marked done, photos and videos (Photos sends the last 24 months only), parcels delivered to you, and wishes marked bought. Health is left out so this page stays Tier A/B; workouts are in Your year in workouts.",
		Optional: []string{"money", "invoicing", "time", "garage", "movement", "places", "travel", "trails", "bookshelf", "library", "audiobooks",
			"music", "podcasts", "notes", "tasks", "habits", "photos", "parcels", "wishlist"},
		Steps: []model.Step{{
			Name: "an_yearbook", Doc: "One line per highlight per year, from every app that has it (the yearbook).",
			Reads: []string{"money_flow", "work_sessions", "invoices_base", "invoicing_clients", "garage_costs", "movement_visits", "movement_places", "movement_days",
				"movement_journeys", "places_visits", "places_places", "travel_trips", "trails_outings", "bookshelf_books", "bookshelf_reads", "library_reads",
				"audiobooks_finishes", "music_listens", "podcasts_episodes", "notes_notes", "tasks_tasks", "habits_checkins", "habits_habits", "photos_photos",
				"parcels_parcels", "wishlist_wishes", "state_meta"},
			SQL: yearbookSelect(yearbookH),
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || key || '/' || coalesce(currency, '')", Doc: "one line per highlight and year (car costs: per currency)"},
				{Kind: model.NonNeg, Col: "value", Doc: "no highlight is negative"},
			},
		}},
		Columns:  yearColumns,
		Sections: yearSections(),
		Tiles: []Tile{
			{Label: "Years", Agg: "distinct", Col: "section", Kind: Int},
			{Label: "Spent, latest year", Agg: "max", Col: "value", Kind: Money, WhereCol: "latest", WhereVal: "spent", Note: "As Money counts it, in its home currency"},
			{Label: "Hours worked, latest year", Agg: "max", Col: "value", Kind: Minutes, WhereCol: "latest", WhereVal: "hours"},
			{Label: "Books finished, latest year", Agg: "max", Col: "value", Kind: Int, WhereCol: "latest", WhereVal: "books"},
			{Label: "Places visited, latest year", Agg: "max", Col: "value", Kind: Int, WhereCol: "latest", WhereVal: "places"},
		},
		Sort:   "section DESC, ord, currency",
		Output: true,
	})

	Register(&Analysis{
		ID: "yearbook-health", Name: "Your year in workouts", Area: "9.6",
		Doc:      "Your workouts per year from Pocket Health: how many, how long and how far, each opening the longest one.",
		Method:   "Pocket Health's workouts, by the day they began; the last ten years up to your newest workout (not today), the newest year marked so far when it is not over. Time: each workout's duration; distance: the workouts that have one. Health is Tier C, so this is apart from Your year, which stays Tier A/B.",
		Apps:     []string{"health"},
		Optional: []string{},
		Steps: []model.Step{{
			Name: "an_yearbook_health", Doc: "Workouts per year: how many, how long, how far (the yearbook's Health page).",
			Reads: []string{"health_workouts"},
			SQL:   yearbookSelect(yearbookHealthH),
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || key", Doc: "one line per highlight and year"},
				{Kind: model.NonNeg, Col: "value", Doc: "no highlight is negative"},
			},
		}},
		Columns:  yearColumns,
		Sections: yearSections(),
		Tiles: []Tile{
			{Label: "Years", Agg: "distinct", Col: "section", Kind: Int},
			{Label: "Workouts, latest year", Agg: "max", Col: "value", Kind: Int, WhereCol: "latest", WhereVal: "workouts"},
			{Label: "Time, latest year", Agg: "max", Col: "value", Kind: Minutes, WhereCol: "latest", WhereVal: "workout_time"},
		},
		Sort: "section DESC, ord",
	})
}
