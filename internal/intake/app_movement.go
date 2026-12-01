package intake

// Pocket Movement, read through pocket:records: places by name, city and
// country (their spot rounded to about 100 m, none inside a privacy zone),
// stays, journeys and day totals. Movement never lists a recorded
// position, a route, an address or a note, so none of those can reach
// Insights.
func init() {
	Declare(&Spec{
		App:    "movement",
		Name:   "Pocket Movement",
		AppID:  "pocket-movement",
		Reason: "Read your places (name, town, country, spot rounded to about 100 m), stays, journeys and daily distance (never a recorded position, a route, an address or a note) each night, for movement and outdoors",
		Area:   "Movement and outdoors",
		Icon:   "route",
		Tables: []TableSpec{
			{Kind: "place", Name: "places", Doc: "A place you stop at: name, kind, category, town, country, its spot rounded to 3 decimals (empty inside a privacy zone) and how often and how long you were there.",
				Path: "/places/{id}",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "kind", From: "kind"}, {Col: "category", From: "category"},
					{Col: "city", From: "city"}, {Col: "country", From: "country"},
					{Col: "lat", From: "lat", Type: "DOUBLE"}, {Col: "lng", From: "lng", Type: "DOUBLE"}, {Col: "hidden", From: "hidden", Type: "BOOLEAN"},
					{Col: "visits", From: "visits", Type: "BIGINT"}, {Col: "total_minutes", From: "total_minutes", Type: "BIGINT"},
					{Col: "first_visit", From: "first_visit", Type: "DATE"}, {Col: "last_visit", From: "last_visit", Type: "DATE"},
					{Col: "created", From: "created_at", Type: "DATE"}}},
			{Kind: "visit", Name: "visits", Doc: "A stay at one spot (declined ones are not listed), dated by the local day it began, with its place, times and minutes.",
				Path: "/timeline/{day}", Date: "day",
				Cols: []Field{{Col: "place_id", From: "place_id", Type: "BIGINT"}, {Col: "place", From: "place"},
					{Col: "city", From: "city"}, {Col: "country", From: "country"},
					{Col: "started_at", From: "start"}, {Col: "ended_at", From: "end"}, {Col: "minutes", From: "minutes", Type: "BIGINT"},
					{Col: "status", From: "status"}, {Col: "manual", From: "manual", Type: "BOOLEAN"}}},
			{Kind: "journey", Name: "journeys", Doc: "A journey between two stays: times, minutes, km, mode, countries, climb and the stays before and after.",
				Path: "/timeline/{day}", Date: "day",
				Cols: []Field{{Col: "started_at", From: "start"}, {Col: "ended_at", From: "end"}, {Col: "minutes", From: "minutes", Type: "BIGINT"},
					{Col: "distance_km", From: "distance_km", Type: "DOUBLE"}, {Col: "mode", From: "mode"},
					{Col: "countries", From: "countries[]", Type: "LIST"}, {Col: "elevation_gain_m", From: "elevation_gain_m", Type: "DOUBLE"},
					{Col: "from_place_id", From: "from_place_id", Type: "BIGINT"}, {Col: "from_place", From: "from_place"},
					{Col: "to_place_id", From: "to_place_id", Type: "BIGINT"}, {Col: "to_place", From: "to_place"}}},
			{Kind: "day", Name: "days", Doc: "One local day's totals: km travelled, minutes moving, stays, places and countries.",
				IDFrom: "date", Path: "/timeline/{date}", Date: "date",
				Cols: []Field{{Col: "distance_km", From: "distance_km", Type: "DOUBLE"}, {Col: "moving_minutes", From: "moving_minutes", Type: "BIGINT"},
					{Col: "visits", From: "visits", Type: "BIGINT"}, {Col: "places", From: "places", Type: "BIGINT"},
					{Col: "countries", From: "countries[]", Type: "LIST"}}},
		},
		View: ViewSpec{Table: "visits", Title: "place", Fallback: "(Unnamed stop)", Group: "place", Group2: "city", Group2Name: "Town",
			Value: "minutes", Unit: "minutes", Measure: "Time at places", GroupTitle: "By place"},
	})
}
