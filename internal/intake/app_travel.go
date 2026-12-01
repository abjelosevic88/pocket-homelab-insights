package intake

// Pocket Travel, read through pocket:records: the person's own trips with
// their places, stays, legs and costs. Never descriptions, notes, the
// journal, documents, photos, addresses, phone numbers or booking numbers
// (the app does not list them).
func init() {
	Declare(&Spec{
		App: "travel", Name: "Pocket Travel", AppID: "pocket-travel",
		Reason: "Read your trips, places, stays, travel and trip costs (names, destinations, dates, coordinates and amounts; never notes, the journal, documents, photos, addresses or booking numbers) each night, as context for unusual spending",
		Area:   "Context for unusual spending",
		Icon:   "plane",
		Tables: []TableSpec{
			{Kind: "trip", Name: "trips", Doc: "Your own trips: destination, city and country, dates, status, budget, spent and planned in the trip's currency (minor units).",
				Path: "/trips/{id}", Date: "start_date",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "destination", From: "destination"}, {Col: "city", From: "city"}, {Col: "country", From: "country"},
					{Col: "start_date", From: "start_date", Type: "DATE"}, {Col: "end_date", From: "end_date", Type: "DATE"}, {Col: "days", From: "days", Type: "BIGINT"},
					{Col: "status", From: "status"}, {Col: "currency", From: "currency"}, {Col: "budget", From: "budget", Type: "BIGINT"},
					{Col: "spent", From: "spent", Type: "BIGINT"}, {Col: "planned", From: "planned", Type: "BIGINT"},
					{Col: "lat", From: "lat", Type: "DOUBLE"}, {Col: "lng", From: "lng", Type: "DOUBLE"}, {Col: "timezone", From: "timezone"},
					{Col: "money_tag", From: "money_tag"}, {Col: "archived", From: "archived", Type: "BOOLEAN"}}},
			{Kind: "place", Name: "places", Doc: "Places on a trip: name, category, coordinates, the day planned, status and price (minor units).",
				Path: "/trips/{trip_id}/places", Date: "day_date",
				Cols: []Field{{Col: "trip_id", From: "trip_id", Type: "BIGINT"}, {Col: "name", From: "name"}, {Col: "category", From: "category"},
					{Col: "lat", From: "lat", Type: "DOUBLE"}, {Col: "lng", From: "lng", Type: "DOUBLE"}, {Col: "duration_min", From: "duration_min", Type: "BIGINT"},
					{Col: "status", From: "status"}, {Col: "visited_on", From: "visited_at", Type: "DATE"}, {Col: "rating", From: "rating", Type: "DOUBLE"},
					{Col: "price", From: "price", Type: "BIGINT"}, {Col: "currency", From: "currency"}, {Col: "tags", From: "tags"}}},
			{Kind: "stay", Name: "stays", Doc: "Where you slept: name, type, coordinates, check-in and check-out, price (minor units).",
				Path: "/trips/{trip_id}/stay", Date: "check_in",
				Cols: []Field{{Col: "trip_id", From: "trip_id", Type: "BIGINT"}, {Col: "name", From: "name"}, {Col: "type", From: "type"},
					{Col: "lat", From: "lat", Type: "DOUBLE"}, {Col: "lng", From: "lng", Type: "DOUBLE"}, {Col: "check_out", From: "check_out", Type: "DATE"},
					{Col: "price", From: "price", Type: "BIGINT"}, {Col: "currency", From: "currency"}, {Col: "paid", From: "paid", Type: "BOOLEAN"},
					{Col: "rating", From: "rating", Type: "DOUBLE"}}},
			{Kind: "leg", Name: "legs", Doc: "Travel between places: type, carrier, from and to with coordinates, times, distance, price (minor units).",
				Path: "/trips/{trip_id}/stay", Date: "depart_at",
				Cols: []Field{{Col: "trip_id", From: "trip_id", Type: "BIGINT"}, {Col: "type", From: "type"}, {Col: "name", From: "name"}, {Col: "carrier", From: "carrier"},
					{Col: "from_name", From: "from_name"}, {Col: "from_lat", From: "from_lat", Type: "DOUBLE"}, {Col: "from_lng", From: "from_lng", Type: "DOUBLE"},
					{Col: "to_name", From: "to_name"}, {Col: "to_lat", From: "to_lat", Type: "DOUBLE"}, {Col: "to_lng", From: "to_lng", Type: "DOUBLE"},
					{Col: "depart_at", From: "depart_at"}, {Col: "arrive_at", From: "arrive_at"}, {Col: "distance_km", From: "distance_km", Type: "DOUBLE"},
					{Col: "price", From: "price", Type: "BIGINT"}, {Col: "currency", From: "currency"}, {Col: "paid", From: "paid", Type: "BOOLEAN"}}},
			{Kind: "expense", Name: "expenses", Doc: "Trip costs, planned or spent, in their own currency and the trip's (minor units); money_tx_id is the Pocket Money transaction a synced cost came from.",
				Path: "/trips/{trip_id}/budget", Date: "date",
				Cols: []Field{{Col: "trip_id", From: "trip_id", Type: "BIGINT"}, {Col: "name", From: "name"}, {Col: "category", From: "category"}, {Col: "kind", From: "kind"},
					{Col: "amount", From: "amount", Type: "BIGINT"}, {Col: "currency", From: "currency"}, {Col: "amount_home", From: "amount_home", Type: "BIGINT"},
					{Col: "trip_currency", From: "trip_currency"}, {Col: "fx_rate", From: "fx_rate", Type: "DOUBLE"}, {Col: "source", From: "source"},
					{Col: "money_tx_id", From: "money_tx_id"}, {Col: "link_kind", From: "link_kind"}, {Col: "link_id", From: "link_id", Type: "BIGINT"}}},
		},
		View: ViewSpec{Table: "trips", Title: "name", Fallback: "A trip", Group: "coalesce(nullif(country, ''), destination)", Group2: "status", Group2Name: "By status",
			Value: "spent", Unit: "money", Currency: "currency", Measure: "Spent on trips", GroupTitle: "By country",
			LeftOut: "status = 'cancelled' OR archived", LeftOutWhy: "cancelled or archived"},
	})
}
