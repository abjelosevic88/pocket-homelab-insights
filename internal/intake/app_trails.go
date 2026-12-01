package intake

// Pocket Trails, read through pocket:records: outings (what was walked or
// ridden, how far, how high, how long and with whom), the routes they
// follow, the spots along them and the gear. Trails never lists a track, a
// description, notes, reports, the conditions, the safety contact or the
// weather, and sends positions rounded to 3 decimals (about 100 m).
func init() {
	Declare(&Spec{
		App:    "trails",
		Name:   "Pocket Trails",
		AppID:  "pocket-trails",
		Reason: "Read your outings, routes, spots and gear (names, distances, climb, times and who came; never tracks, descriptions, notes or reports, and places only to about 100 m) each night, for movement and outdoors",
		Area:   "Movement and outdoors",
		Icon:   "mountain",
		Tables: []TableSpec{
			{Kind: "outing", Name: "outings", Doc: "One outing on a day: planned, out now, done or called off, with what was walked (or the route's numbers), who came and its ids in Travel, Calendar, Health and Notes.",
				Path: "/outings/{id}", Date: "date",
				Cols: []Field{{Col: "title", From: "title"}, {Col: "activity", From: "activity"}, {Col: "status", From: "status"},
					{Col: "start_time", From: "start_time"}, {Col: "route_id", From: "route_id", Type: "BIGINT"}, {Col: "route_name", From: "route_name"},
					{Col: "rating", From: "rating", Type: "BIGINT"}, {Col: "distance_m", From: "distance_m", Type: "DOUBLE"},
					{Col: "gain_m", From: "gain_m", Type: "DOUBLE"}, {Col: "minutes", From: "minutes", Type: "BIGINT"},
					{Col: "start_lat", From: "start_lat", Type: "DOUBLE"}, {Col: "start_lng", From: "start_lng", Type: "DOUBLE"},
					{Col: "people", From: "people[].name", Type: "LIST"}, {Col: "people_emails", From: "people[].email", Type: "LIST"},
					{Col: "trip_ref", From: "trip_ref"}, {Col: "trip_name", From: "trip_name"}, {Col: "calendar_ref", From: "cal_ref"},
					{Col: "health_ref", From: "health_ref"}, {Col: "note_ref", From: "note_ref"}, {Col: "updated", From: "updated_at", Type: "DATE"}}},
			{Kind: "route", Name: "routes", Doc: "One route: activity, difficulty, distance, climb, time, where it starts and ends (3 decimals) and how often it was done.",
				Path: "/routes/{id}",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "activity", From: "activity"}, {Col: "level", From: "level"}, {Col: "region", From: "region"},
					{Col: "tags", From: "tags[]", Type: "LIST"}, {Col: "distance_m", From: "distance_m", Type: "DOUBLE"},
					{Col: "gain_m", From: "gain_m", Type: "DOUBLE"}, {Col: "loss_m", From: "loss_m", Type: "DOUBLE"},
					{Col: "min_ele", From: "min_ele", Type: "DOUBLE"}, {Col: "max_ele", From: "max_ele", Type: "DOUBLE"},
					{Col: "minutes", From: "minutes", Type: "BIGINT"}, {Col: "loop", From: "loop", Type: "BOOLEAN"}, {Col: "start_name", From: "start_name"},
					{Col: "start_lat", From: "start_lat", Type: "DOUBLE"}, {Col: "start_lng", From: "start_lng", Type: "DOUBLE"},
					{Col: "end_lat", From: "end_lat", Type: "DOUBLE"}, {Col: "end_lng", From: "end_lng", Type: "DOUBLE"},
					{Col: "favourite", From: "favourite", Type: "BOOLEAN"}, {Col: "archived", From: "archived", Type: "BOOLEAN"},
					{Col: "outings_done", From: "outings_done", Type: "BIGINT"}, {Col: "last_done", From: "last_done", Type: "DATE"},
					{Col: "created", From: "created_at", Type: "DATE"}}},
			{Kind: "spot", Name: "spots", Doc: "A spot along a route (water, hut, summit…), its position to 3 decimals and its Pocket Places id.",
				Path: "/routes/{route_id}",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "kind", From: "kind"}, {Col: "route_id", From: "route_id", Type: "BIGINT"},
					{Col: "route_name", From: "route_name"}, {Col: "lat", From: "lat", Type: "DOUBLE"}, {Col: "lng", From: "lng", Type: "DOUBLE"},
					{Col: "ele", From: "ele", Type: "DOUBLE"}, {Col: "place_ref", From: "place_ref"}}},
			{Kind: "gear", Name: "gear", Doc: "A piece of gear: category, weight, worn or used up, on how many packing lists, its Pocket Inventory id.",
				Path: "/gear",
				Cols: []Field{{Col: "name", From: "name"}, {Col: "category", From: "category"}, {Col: "weight_g", From: "weight_g", Type: "BIGINT"},
					{Col: "worn", From: "worn", Type: "BOOLEAN"}, {Col: "consumable", From: "consumable", Type: "BOOLEAN"},
					{Col: "archived", From: "archived", Type: "BOOLEAN"}, {Col: "packs", From: "packs", Type: "BIGINT"},
					{Col: "inventory_ref", From: "inventory_ref"}, {Col: "created", From: "created_at", Type: "DATE"}}},
		},
		View: ViewSpec{Table: "outings", Title: "coalesce(nullif(title, ''), route_name)", Fallback: "Outing", Group: "activity",
			Group2: "route_name", Group2Name: "By route", Value: "minutes", Unit: "minutes",
			LeftOut: "status <> 'done'", LeftOutWhy: "not done (planned, out now or called off)",
			Measure: "Time outdoors", GroupTitle: "By activity"},
	})
}
