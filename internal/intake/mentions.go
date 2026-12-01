package intake

// The places, people and things the pocket:records apps name, for matching
// them across apps (package match, model steps mentions_<class>). Kept in
// one place so the matching rules are read together; each entry is SQL over
// the spec table's columns.
var specMentions = map[string][]MentionSpec{
	"contacts": {{Class: "person", Table: "contacts", Name: "name", Email: "x", Unnest: "CASE WHEN coalesce(emails, '') = '' THEN [''] ELSE string_split(emails, ', ') END", Detail: "'contact'"}},
	"mail": {
		{Class: "person", Table: "messages", Name: "from_name", Email: "from_addr", Detail: "'sender'"},
		{Class: "person", Table: "messages", Name: "''", Email: "x", Unnest: "string_split(coalesce(to_addrs, '') || CASE WHEN coalesce(cc_addrs, '') = '' THEN '' ELSE ', ' || cc_addrs END, ', ')", Detail: "'recipient'"},
	},
	"trails": {
		{Class: "place", Table: "routes", Name: "start_name", Lat: "start_lat", Lng: "start_lng", Detail: "'route start'"},
		{Class: "place", Table: "spots", Name: "name", Lat: "lat", Lng: "lng", Detail: "kind"},
		{Class: "person", Table: "outings", Name: "x", Unnest: "string_split(coalesce(people, ''), ', ')", Detail: "'came along'"},
		{Class: "person", Table: "outings", Name: "''", Email: "x", Unnest: "string_split(coalesce(people_emails, ''), ', ')", Detail: "'came along'"},
		{Class: "thing", Table: "gear", Name: "name", Detail: "'gear'"},
	},
	"travel": {
		{Class: "place", Table: "places", Name: "name", Lat: "lat", Lng: "lng", Detail: "category"},
		{Class: "place", Table: "stays", Name: "name", Lat: "lat", Lng: "lng", Detail: "'stay'"},
	},
	"movement":  {{Class: "place", Table: "places", Name: "name", City: "city", Country: "country", Lat: "lat", Lng: "lng", Detail: "kind", Where: "NOT coalesce(hidden, false)"}},
	"inventory": {{Class: "thing", Table: "items", Name: "name", Amount: "price_minor", Currency: "currency", Detail: "'item'"}},
	"home": {
		{Class: "thing", Table: "things", Name: "name", Amount: "price", Currency: "currency", Detail: "'house thing'"},
		{Class: "person", Table: "pros", Name: "name", Detail: "'pro'"},
	},
	"printfarm": {{Class: "thing", Table: "printers", Name: "name", Amount: "price", Currency: "currency", Detail: "'printer'"}},
	"wishlist":  {{Class: "thing", Table: "wishes", Name: "title", Amount: "bought_price_minor", Currency: "currency", Detail: "'wish'"}},
	"projects":  {{Class: "thing", Table: "projects", Name: "name", Detail: "'project'"}},
}

func addMentions() {
	for app, list := range specMentions {
		sp := Specs[app]
		if sp == nil {
			continue
		}
		tables := map[string]bool{}
		for _, t := range sp.Tables {
			tables[t.Name] = true
		}
		for _, m := range list {
			if tables[m.Table] {
				sp.Mentions = append(sp.Mentions, m)
			}
		}
	}
}
