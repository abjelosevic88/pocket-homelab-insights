package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/match"
)

// Fuzzy links (plan stage 7): every mention of a place, a person or a thing
// in the connected apps, grouped by app and normalised name
// (mentions_<class>), and the pairs of groups from two apps that may be the
// same (matches_<class>, scored in Go by package match). The person's
// decisions are applied when a view reads them, so a decision is never lost
// to a rebuild.

// Mention is one source of mentions: SQL expressions over one clean table.
type Mention struct {
	Class string // place | person | thing
	Table string // source table
	Name  string // expression: the name (required)
	// optional expressions
	City, Country, Lat, Lng, Email, Detail, Amount, Currency, Where string
	// Unnest: an expression giving a list; each entry is a mention, named x
	// in the other expressions (the addresses a mail was sent to).
	Unnest string
	// Link: an expression giving "<app>:<record_id>" of another app's
	// record this one shares an id with (a payment and the visit it paid).
	Link  string
	Reads []string // other tables Link reads
}

// Mentions are the built-in sources; the apps read through pocket:records
// add theirs (intake.Spec.Mentions).
var Mentions = []Mention{
	{Class: match.Place, Table: "places_places", Name: "name", City: "city", Country: "country", Lat: "lat", Lng: "lng", Detail: "kind"},
	{Class: match.Place, Table: "calendar_events", Name: "location", Detail: "'event location'"},
	{Class: match.Place, Table: "money_transactions", Name: "payee", Detail: "'payee'", Where: "kind = 'expense'",
		Link:  "(SELECT 'places:place:' || CAST(any_value(v.place_id) AS VARCHAR) FROM places_visits v WHERE v.money_tx_id <> 0 AND 'tx:' || CAST(v.money_tx_id AS VARCHAR) = money_transactions.record_id)",
		Reads: []string{"places_visits"}},
	{Class: match.Person, Table: "calendar_people", Name: "name", Email: "email", Detail: "role"},
	{Class: match.Person, Table: "invoicing_clients", Name: "name", Detail: "'client'"},
	{Class: match.Thing, Table: "garage_costs", Name: "vehicle", Detail: "'vehicle'"},
	{Class: match.Thing, Table: "time_projects", Name: "name", Detail: "'project'"},
	{Class: match.Thing, Table: "time_entries", Name: "project", Detail: "'project'"},
	{Class: match.Thing, Table: "invoicing_time", Name: "project", Detail: "'project'"},
}

func mentionSQL(m Mention) string {
	sc := intake.Schemas[m.Table]
	e := func(x, typ string) string {
		if x == "" {
			return "CAST(NULL AS " + typ + ")"
		}
		return "CAST(" + x + " AS " + typ + ")"
	}
	date := "''"
	if hasCol(sc, "date") {
		date = "coalesce(date, '')"
	}
	from := m.Table
	if m.Unnest != "" {
		from += ", unnest(" + m.Unnest + ") AS u(x)"
	}
	where := "nullif(trim(" + e(m.Name, "VARCHAR") + "), '') IS NOT NULL"
	if m.Email != "" {
		where = "(" + where + " OR nullif(trim(" + e(m.Email, "VARCHAR") + "), '') IS NOT NULL)"
	}
	if m.Where != "" {
		where += " AND (" + m.Where + ")"
	}
	return "SELECT " + lit(sc.App) + " AS app, record_id, " + date + " AS date, path, " +
		"coalesce(trim(" + e(m.Name, "VARCHAR") + "), '') AS name, " + e(m.City, "VARCHAR") + " AS city, " + e(m.Country, "VARCHAR") + " AS country, " +
		e(m.Lat, "DOUBLE") + " AS lat, " + e(m.Lng, "DOUBLE") + " AS lng, lower(trim(" + e(m.Email, "VARCHAR") + ")) AS email, " +
		e(m.Detail, "VARCHAR") + " AS detail, " + e(m.Amount, "BIGINT") + " AS amount, " + e(m.Currency, "VARCHAR") + " AS currency, " +
		e(m.Link, "VARCHAR") + " AS link FROM " + from + " WHERE " + where
}

// the grouping key: the e-mail address for people when there is one, else
// the name lowercased, without accents and punctuation (the Go side
// normalises again, more carefully, when it scores)
const mentionKey = `coalesce(nullif(email, ''), trim(regexp_replace(strip_accents(replace(lower(name), 'đ', 'dj')), '[^a-z0-9]+', ' ', 'g')))`

func mentionSteps() []Step {
	var out []Step
	all := append([]Mention(nil), Mentions...)
	for _, slug := range intake.SpecApps() {
		for _, sm := range intake.Specs[slug].Mentions {
			all = append(all, Mention{Class: sm.Class, Table: slug + "_" + sm.Table, Name: sm.Name, City: sm.City, Country: sm.Country, Lat: sm.Lat, Lng: sm.Lng,
				Email: sm.Email, Detail: sm.Detail, Amount: sm.Amount, Currency: sm.Currency, Where: sm.Where, Unnest: sm.Unnest, Link: sm.Link})
		}
	}
	for _, class := range match.Classes {
		var parts, reads []string
		seen := map[string]bool{}
		for _, m := range all {
			if m.Class != class {
				continue
			}
			if _, ok := intake.Schemas[m.Table]; !ok {
				continue
			}
			parts = append(parts, mentionSQL(m))
			for _, t := range append([]string{m.Table}, m.Reads...) {
				if !seen[t] {
					seen[t] = true
					reads = append(reads, t)
				}
			}
		}
		if len(parts) == 0 {
			continue
		}
		name := "mentions_" + class
		out = append(out, Step{Name: name, Layer: "joined",
			Doc:   "Every mention of a " + class + " in the connected apps, grouped by app and name (or e-mail address): how many records, when, and one to open.",
			Reads: reads,
			SQL: `WITH m AS (` + strings.Join(parts, "\nUNION ALL\n") + `), k AS (SELECT *, ` + mentionKey + ` AS key FROM m)
SELECT ` + lit(class) + ` AS class, app, key, mode(name) AS name, count(*) AS records, min(nullif(date, '')) AS first, max(nullif(date, '')) AS last,
  arg_max(path, date) AS path, mode(city) AS city, mode(country) AS country, avg(lat) AS lat, avg(lng) AS lng,
  coalesce(string_agg(DISTINCT nullif(email, ''), ' '), '') AS emails, coalesce(mode(detail), '') AS detail,
  array_to_string(list(record_id ORDER BY date DESC)[1:50], ' ') AS record_ids, mode(amount) AS amount, mode(currency) AS currency,
  coalesce(string_agg(DISTINCT nullif(link, ''), ' '), '') AS links
FROM k WHERE key <> '' GROUP BY app, key ORDER BY app, key`,
			Checks: []Check{{Kind: Unique, Col: "app || '/' || key", Doc: "one row per app and name"}}})
		out = append(out, Step{Name: "matches_" + class, Layer: "joined",
			Doc:   "Pairs of " + class + "s from two apps that may be the same, scored (sure ones are linked at once; the rest wait for the person).",
			Reads: []string{name}, Go: matchStep(class),
			Checks: []Check{{Kind: Unique, Col: "pair", Doc: "each pair once"}}})
	}
	return out
}

// matchStep scores one class's groups and writes matches_<class>.
func matchStep(class string) func(ctx context.Context, conn *sql.Conn) error {
	return func(ctx context.Context, conn *sql.Conn) error {
		rows, err := conn.QueryContext(ctx, `SELECT CAST(to_json(t) AS VARCHAR) FROM mentions_`+class+` t`)
		if err != nil {
			return err
		}
		var groups []match.Group
		for rows.Next() {
			var raw string
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return err
			}
			var g match.Group
			if err := json.Unmarshal([]byte(raw), &g); err != nil {
				rows.Close()
				return err
			}
			groups = append(groups, g)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		cands := match.Candidates(class, groups)
		if _, err := conn.ExecContext(ctx, `CREATE OR REPLACE TEMP TABLE matches_`+class+` (class VARCHAR, pair VARCHAR, a_app VARCHAR, a_key VARCHAR, b_app VARCHAR, b_key VARCHAR, score DOUBLE, reason VARCHAR, sure BOOLEAN, a VARCHAR, b VARCHAR)`); err != nil {
			return err
		}
		for _, c := range cands {
			a, _ := json.Marshal(c.A)
			b, _ := json.Marshal(c.B)
			if _, err := conn.ExecContext(ctx, `INSERT INTO matches_`+class+` VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				class, c.Pair, c.A.App, c.A.Key, c.B.App, c.B.Key, c.Score, c.Reason, c.Sure, string(a), string(b)); err != nil {
				return err
			}
		}
		return nil
	}
}
