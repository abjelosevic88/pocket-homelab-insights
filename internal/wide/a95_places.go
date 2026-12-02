package wide

import "github.com/abjelosevic88/pocket-homelab-insights/internal/model"

// 9.5 Places: frequent stops, time and money by area, and places not
// visited for a long time.

// stays are the visits both place apps log: Movement's stays (found from
// the phone's location) and Places' visits (logged by hand), never planned
// ones. "Now" is the newest stay, so the result does not move with the
// clock between pulls.
const staysSQL = `stays AS (
  SELECT 'movement' AS app, CAST(place_id AS VARCHAR) AS pid, place, city, country, date, coalesce(minutes, 0) AS minutes, CAST(NULL AS BIGINT) AS spent
  FROM movement_visits WHERE coalesce(date, '') <> '' AND place_id <> 0
  UNION ALL
  SELECT 'places', CAST(v.place_id AS VARCHAR), v.place, v.city, v.country, v.date, coalesce(v.minutes, 0),
    coalesce(f.amount_home, CASE WHEN v.currency = (SELECT max(value) FROM state_meta WHERE key = 'money.home_currency') THEN v.spent END)
  FROM places_visits v LEFT JOIN money_flow f ON f.visit = v.record_id AND f.left_out = ''
  WHERE NOT coalesce(v.planned, false) AND coalesce(v.date, '') <> '' AND v.place_id <> 0
), newest AS (SELECT CAST(max(date) AS DATE) AS d FROM stays)`

func init() {
	Register(&Analysis{
		ID: "frequent-stops", Name: "Frequent stops", Area: "9.5",
		Doc:      "The places you stop at most in the last twelve months, and the ones you used to visit and have not been to for half a year or more.",
		Method:   "One row per place per app: Movement's stays (found from your phone's location; declined ones are not there) and Places' visits (planned ones left out until they happen). Twelve months and half a year count back from your newest stay, not from today, so a late pull does not make places look forgotten. A place logged in both apps shows once for each; Places, people and things links the two. Spent: the Money payments made at Places visits (shared id), in Money's home currency.",
		Apps:     []string{},
		Optional: []string{"movement", "places", "money"},
		Steps: []model.Step{{
			Name: "an_frequent_stops", Doc: "Places by stays in the last twelve months, and places not visited for half a year (frequent stops).",
			Reads: []string{"movement_visits", "movement_places", "places_visits", "places_places", "money_flow", "state_meta"},
			SQL: `WITH ` + staysSQL + `,
per AS (
  SELECT app, pid, mode(place) AS title, mode(city) AS city, mode(country) AS country, count(*) AS visits,
    count(*) FILTER (WHERE CAST(date AS DATE) > (SELECT d FROM newest) - INTERVAL 365 DAY) AS visits_12m,
    CAST(sum(minutes) AS BIGINT) AS minutes, min(date) AS first, max(date) AS last, CAST(sum(spent) AS BIGINT) AS spent,
    date_diff('day', CAST(max(date) AS DATE), (SELECT d FROM newest)) AS days_since
  FROM stays GROUP BY app, pid
)
SELECT CASE WHEN per.days_since >= 182 THEN 'lapsed' ELSE 'frequent' END AS section,
  per.app, per.pid AS place_id, coalesce(nullif(per.title, ''), 'Unnamed place') AS title, per.city, per.country,
  per.visits, per.visits_12m, per.minutes, per.first, per.last, per.days_since, per.spent,
  coalesce(mp.path, pp.path, '') AS path
FROM per
LEFT JOIN movement_places mp ON per.app = 'movement' AND mp.record_id = 'place:' || per.pid
LEFT JOIN places_places pp ON per.app = 'places' AND pp.record_id = 'place:' || per.pid
WHERE (per.days_since >= 182 AND per.visits >= 3) OR (per.days_since < 182 AND per.visits_12m >= 3)`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "app || '/' || place_id", Doc: "one row per place and app"},
				{Kind: model.NonNeg, Col: "minutes", Doc: "time at a place is never negative"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Place", Kind: Text},
			{Key: "city", Label: "Town", Kind: Text, Wide: true},
			{Key: "visits_12m", Label: "Stays, 12 months", Kind: Int},
			{Key: "visits", Label: "Stays, all", Kind: Int},
			{Key: "minutes", Label: "Time there", Kind: Minutes},
			{Key: "last", Label: "Last", Kind: Date},
			{Key: "spent", Label: "Spent", Kind: Money},
		},
		Sections: []Section{
			{Key: "frequent", Title: "Where you stop most", Doc: "At least three stays in the last twelve months."},
			{Key: "lapsed", Title: "Not lately", Doc: "At least three stays, none in the last half year: places you used to go to."},
		},
		Tiles: []Tile{
			{Label: "Frequent stops", Agg: "count", Kind: Int, Section: "frequent"},
			{Label: "Stays there, 12 months", Agg: "sum", Col: "visits_12m", Kind: Int, Section: "frequent"},
			{Label: "Not visited lately", Agg: "count", Kind: Int, Section: "lapsed"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "Stays in the last twelve months", X: "title", Y: "visits_12m", YKind: Int, Section: "frequent", Top: 12}},
		Sort:   "section, visits_12m DESC, visits DESC, title",
		Output: true,
	})

	Register(&Analysis{
		ID: "areas", Name: "Time and money by area", Area: "9.5",
		Doc:      "Where your days go: the towns you spend time in, how many days and hours, what you paid there, and the trips you took.",
		Method:   "Time: Movement's stays when Movement is linked, else Places' visits (the two log the same stays, so they are never added together); a day counts for a town when at least one stay began there. Spent: Money expenses paid at a Places visit in that town (shared id), in Money's home currency; payments with no visit are not placed anywhere. Trips: each Pocket Travel trip with its town, days and what it cost, in the trip's own currency.",
		Optional: []string{"movement", "places", "money", "travel"},
		Steps: []model.Step{{
			Name: "an_areas", Doc: "Towns by time and money, and trips (time and money by area).",
			Reads: []string{"movement_visits", "places_visits", "money_flow", "travel_trips", "state_meta"},
			SQL: `WITH src AS (SELECT CASE WHEN (SELECT count(*) FROM movement_visits) > 0 THEN 'movement' ELSE 'places' END AS app),
st AS (
  SELECT 'movement' AS app, city, country, date, coalesce(minutes, 0) AS minutes FROM movement_visits WHERE coalesce(date, '') <> ''
  UNION ALL
  SELECT 'places', city, country, date, coalesce(minutes, 0) FROM places_visits WHERE NOT coalesce(planned, false) AND coalesce(date, '') <> ''
), t AS (
  SELECT coalesce(nullif(city, ''), 'Unknown town') AS city, max(country) AS country, count(*) AS stays, count(DISTINCT date) AS days, CAST(sum(minutes) AS BIGINT) AS minutes,
    min(date) AS first, max(date) AS last
  FROM st WHERE app = (SELECT app FROM src) GROUP BY 1
), m AS (
  SELECT coalesce(nullif(city, ''), 'Unknown town') AS city, CAST(sum(amount_home) AS BIGINT) AS spent, count(*) AS payments
  FROM money_flow WHERE left_out = '' AND kind = 'expense' AND visit <> '' GROUP BY 1
)
SELECT 'areas' AS section, coalesce(t.city, m.city) AS title, t.country, coalesce(t.stays, 0) AS stays, coalesce(t.days, 0) AS days,
  coalesce(t.minutes, 0) AS minutes, m.spent, coalesce(m.payments, 0) AS payments, t.first, t.last,
  CAST(NULL AS VARCHAR) AS currency, '' AS app, '' AS path
FROM t FULL JOIN m ON m.city = t.city
UNION ALL
SELECT 'trips', coalesce(nullif(name, ''), destination, 'Trip'), country, 0, coalesce(days, 0), 0,
  CASE WHEN coalesce(spent, 0) > 0 THEN spent END, 0, start_date, end_date, upper(currency), 'travel', path
FROM travel_trips`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || title || '/' || coalesce(first, '')", Doc: "one row per town and per trip"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Town or trip", Kind: Text},
			{Key: "country", Label: "Country", Kind: Text, Wide: true},
			{Key: "days", Label: "Days", Kind: Int},
			{Key: "minutes", Label: "Time there", Kind: Minutes},
			{Key: "spent", Label: "Spent", Kind: Money},
			{Key: "last", Label: "Last", Kind: Date},
		},
		Sections: []Section{
			{Key: "areas", Title: "Towns", Doc: "Every town you stayed in, by time spent."},
			{Key: "trips", Title: "Trips", Doc: "Your Pocket Travel trips; what they cost is in each trip's own currency."},
		},
		Tiles: []Tile{
			{Label: "Towns", Agg: "count", Kind: Int, Section: "areas"},
			{Label: "Time placed", Agg: "sum", Col: "minutes", Kind: Minutes, Section: "areas"},
			{Label: "Paid at a visit", Agg: "sum", Col: "spent", Kind: Money, Section: "areas"},
			{Label: "Trips", Agg: "count", Kind: Int, Section: "trips"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "Days per town", X: "title", Y: "days", YKind: Int, Section: "areas", Top: 12}},
		Sort:   "section, days DESC, minutes DESC, title",
		Output: true,
	})
}
