package wide

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.4 Behaviour: life chapters. Change points in monthly series (where
// the money goes, the towns you are in, the music you play, the photos you
// take, how far you move), grouped into chapters where several fall
// within two months of each other.

const (
	chMinMonths = 12 // a series needs this many months
	chMinSeg    = 3  // and every part at least this many
	chMaxCP     = 4  // at most this many changes per series
	chGroup     = 2  // changes this many months apart or less make one chapter start
)

type chSeries struct {
	label, app, unit string // unit: share | count | km
	months           []string
	vals             []float64
}

// chQuery reads (month, key, value) rows into one series per key.
func chQuery(ctx context.Context, conn *sql.Conn, q string) (map[string][]string, map[string][]float64, error) {
	rows, err := Query(ctx, conn, `SELECT CAST(m AS VARCHAR) AS m, CAST(k AS VARCHAR) AS k, CAST(v AS DOUBLE) AS v FROM (`+q+`) ORDER BY k, m`)
	if err != nil {
		return nil, nil, err
	}
	ms, vs := map[string][]string{}, map[string][]float64{}
	for _, r := range rows {
		k := Str(r["k"])
		ms[k] = append(ms[k], Str(r["m"]))
		vs[k] = append(vs[k], F(r["v"]))
	}
	return ms, vs, nil
}

// chapterSeries are the monthly series, each over the months its source
// has records (a month with none is skipped, not counted as zero), but
// photos, whose months without any are real.
func chapterSeries(ctx context.Context, conn *sql.Conn) ([]chSeries, error) {
	var out []chSeries
	add := func(q, app, unit string, label func(k string) string) error {
		ms, vs, err := chQuery(ctx, conn, q)
		if err != nil {
			return err
		}
		keys := make([]string, 0, len(ms))
		for k := range ms {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, chSeries{label: label(k), app: app, unit: unit, months: ms[k], vals: vs[k]})
		}
		return nil
	}
	// the share of each of the six biggest spending categories
	if err := add(`WITH e AS (SELECT month AS m, category_top AS c, sum(amount_home) AS v FROM money_flow WHERE left_out = '' AND kind = 'expense' AND month <> '' GROUP BY 1, 2),
top AS (SELECT c FROM e GROUP BY c ORDER BY sum(v) DESC, c LIMIT 6),
mo AS (SELECT m, sum(v) AS t FROM e GROUP BY m HAVING sum(v) > 0)
SELECT mo.m, top.c AS k, coalesce(e.v, 0) / mo.t AS v FROM mo CROSS JOIN top LEFT JOIN e ON e.m = mo.m AND e.c = top.c ORDER BY 2, 1`, "money", "share",
		func(k string) string { return "Spending on " + k }); err != nil {
		return nil, err
	}
	// the towns: how many a month, and the share of stays outside the
	// month's main town
	if err := add(`WITH s AS (
  SELECT substr(date, 1, 7) AS m, lower(city) AS c, coalesce(minutes, 0) AS w FROM movement_visits WHERE coalesce(city, '') <> '' AND coalesce(date, '') <> ''
  UNION ALL SELECT substr(date, 1, 7), lower(city), coalesce(minutes, 0) FROM places_visits WHERE NOT coalesce(planned, false) AND coalesce(city, '') <> '' AND coalesce(date, '') <> ''
)
SELECT m, 'towns' AS k, count(DISTINCT c) AS v FROM s GROUP BY m ORDER BY m`, "movement", "count",
		func(string) string { return "Towns a month" }); err != nil {
		return nil, err
	}
	// the share of listens of each of the four biggest genres
	if err := add(`WITH l AS (SELECT substr(date, 1, 7) AS m, coalesce(nullif(trim(genre), ''), 'No genre') AS g FROM music_listens WHERE coalesce(date, '') <> ''),
top AS (SELECT g FROM l WHERE g <> 'No genre' GROUP BY g ORDER BY count(*) DESC, g LIMIT 4),
mo AS (SELECT m, count(*) AS t FROM l GROUP BY m)
SELECT mo.m, top.g AS k, (SELECT count(*) FROM l WHERE l.m = mo.m AND l.g = top.g) / mo.t AS v FROM mo CROSS JOIN top ORDER BY 2, 1`, "music", "share",
		func(k string) string { return "Listening to " + k }); err != nil {
		return nil, err
	}
	// photos a month (every month from the first to the last), and the
	// places they were taken (distinct 0.1° squares)
	if err := add(`WITH p AS (SELECT substr(date, 1, 7) AS m, lat, lng FROM photos_photos WHERE coalesce(date, '') <> ''),
b AS (SELECT CAST(min(m) || '-01' AS DATE) AS lo, CAST(max(m) || '-01' AS DATE) AS hi FROM p),
mo AS (SELECT strftime(CAST(unnest(generate_series(CAST(lo AS TIMESTAMP), CAST(hi AS TIMESTAMP), INTERVAL 1 MONTH)) AS DATE), '%Y-%m') AS m FROM b WHERE lo IS NOT NULL),
c AS (SELECT m, count(*) AS n, count(DISTINCT CASE WHEN lat IS NOT NULL AND lng IS NOT NULL AND NOT (lat = 0 AND lng = 0) THEN round(lat, 1) || ',' || round(lng, 1) END) AS places FROM p GROUP BY m)
SELECT mo.m, 'photos' AS k, coalesce(c.n, 0) AS v FROM mo LEFT JOIN c ON c.m = mo.m
UNION ALL SELECT mo.m, 'places', coalesce(c.places, 0) FROM mo LEFT JOIN c ON c.m = mo.m ORDER BY 2, 1`, "photos", "count",
		func(k string) string {
			if k == "places" {
				return "Places photographed a month"
			}
			return "Photos a month"
		}); err != nil {
		return nil, err
	}
	// how far you move a month
	if err := add(`SELECT substr(date, 1, 7) AS m, 'km' AS k, sum(coalesce(distance_km, 0)) AS v FROM movement_days WHERE coalesce(date, '') <> '' GROUP BY 1 ORDER BY 1`, "movement", "km",
		func(string) string { return "Distance moved a month" }); err != nil {
		return nil, err
	}
	return out, nil
}

func chSay(unit string, v float64) string {
	switch unit {
	case "share":
		return fmt.Sprintf("%.0f %%", v*100)
	case "km":
		return whole(v) + " km"
	}
	if v < 10 {
		return fmt.Sprintf("%.1f", v)
	}
	return whole(v)
}

type chChange struct {
	s             *chSeries
	at            time.Time
	month         string
	before, after float64
}

func monthOf(m string) (time.Time, bool) {
	t, err := time.Parse("2006-01", m)
	return t, err == nil
}

func monthsBetween(a, b time.Time) int {
	return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
}

func buildChapters(ctx context.Context, conn *sql.Conn) error {
	cols := []Col{{"section", "VARCHAR"}, {"pos", "BIGINT"}, {"title", "VARCHAR"}, {"app", "VARCHAR"}, {"start", "VARCHAR"}, {"ends", "VARCHAR"},
		{"months", "BIGINT"}, {"changes", "VARCHAR"}, {"level_before", "DOUBLE"}, {"level_after", "DOUBLE"}, {"said", "VARCHAR"}}
	series, err := chapterSeries(ctx, conn)
	if err != nil {
		return err
	}
	var changes []chChange
	lo, hi := "", ""
	for i := range series {
		s := &series[i]
		if len(s.vals) < chMinMonths {
			continue
		}
		if lo == "" || s.months[0] < lo {
			lo = s.months[0]
		}
		hi = max(hi, s.months[len(s.months)-1])
		cps := changePoints(s.vals, chMinSeg, chMaxCP)
		bounds := append(append([]int{0}, cps...), len(s.vals))
		for j, cp := range cps {
			at, ok := monthOf(s.months[cp])
			if !ok {
				continue
			}
			changes = append(changes, chChange{s: s, at: at, month: s.months[cp], before: mean(s.vals[bounds[j]:cp]), after: mean(s.vals[cp:bounds[j+2]])})
		}
	}
	if lo == "" {
		return Write(ctx, conn, "an_chapters", cols, nil)
	}
	sort.SliceStable(changes, func(i, j int) bool { return changes[i].at.Before(changes[j].at) })
	// chapter starts: changes within two months of a group's first change
	var groups [][]chChange
	for _, c := range changes {
		if n := len(groups); n > 0 && monthsBetween(groups[n-1][0].at, c.at) <= chGroup {
			groups[n-1] = append(groups[n-1], c)
			continue
		}
		groups = append(groups, []chChange{c})
	}
	t0, _ := monthOf(lo)
	t1, _ := monthOf(hi)
	type chapter struct {
		from, to time.Time
		what     []string
		apps     []string
	}
	var chs []chapter
	start := t0
	var what, apps []string
	for _, g := range groups {
		if g[0].at.After(start) {
			chs = append(chs, chapter{start, g[0].at.AddDate(0, -1, 0), what, apps})
		} else if len(chs) > 0 { // a change in the very first month joins the first chapter's start
			chs[len(chs)-1].what = append(chs[len(chs)-1].what, what...)
		}
		start, what, apps = g[0].at, nil, nil
		seenApp := map[string]bool{}
		for _, c := range g {
			dir := "up"
			if c.after < c.before {
				dir = "down"
			}
			what = append(what, fmt.Sprintf("%s %s from %s to %s", c.s.label, dir, chSay(c.s.unit, c.before), chSay(c.s.unit, c.after)))
			if !seenApp[c.s.app] {
				seenApp[c.s.app] = true
				apps = append(apps, c.s.app)
			}
		}
	}
	chs = append(chs, chapter{start, t1, what, apps})
	var rows [][]any
	for i, c := range chs {
		n := monthsBetween(c.from, c.to) + 1
		title := c.from.Format("Jan 2006") + " – " + c.to.Format("Jan 2006")
		if i == len(chs)-1 {
			title = "Since " + c.from.Format("Jan 2006")
		}
		if n == 1 {
			title = c.from.Format("Jan 2006")
		}
		said := strings.Join(c.what, "; ")
		if i == 0 && said == "" {
			said = "Where your records begin."
		}
		if len(chs) == 1 {
			said = "No lasting change found: one chapter so far."
		}
		rows = append(rows, []any{"chapters", len(chs) - 1 - i, title, strings.Join(c.apps, ", "), c.from.Format("2006-01"), c.to.Format("2006-01"), n, said, nil, nil, nil})
	}
	for i := len(changes) - 1; i >= 0; i-- {
		c := changes[i]
		dir := "up"
		if c.after < c.before {
			dir = "down"
		}
		rows = append(rows, []any{"changes", len(changes) - 1 - i, c.s.label + ", " + c.at.Format("Jan 2006"), c.s.app, c.month, nil, nil,
			fmt.Sprintf("%s from %s to %s", dir, chSay(c.s.unit, c.before), chSay(c.s.unit, c.after)), round2(c.before), round2(c.after), c.s.unit})
	}
	return Write(ctx, conn, "an_chapters", cols, rows)
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

func init() {
	Register(&Analysis{
		ID: "chapters", Name: "Life chapters", Area: "9.4",
		Doc:      "The stretches of your life your records fall into: months when several things changed at once (where the money went, the towns you were in, the music you played, the photos you took, how far you moved) start a new chapter.",
		Method:   "Monthly series: the share of spending in each of your six biggest Money categories, how many towns you stayed in (Movement and Places), the share of listens in each of your four biggest Music genres, photos a month and the places they were taken (0.1° squares), and the distance Movement logged. A month with no records of that app is skipped, not counted as zero (photos: every month from the first to the last). Each series with 12 months or more is split by binary segmentation: where splitting it into two parts with different averages lowers the squared error by more than a penalty (3 × noise² × ln months, the noise from the month-to-month differences), at most four times, each part at least three months. Changes in different series within two months of each other start one chapter, named by what changed.",
		Optional: []string{"money", "movement", "places", "music", "photos"},
		Steps: []model.Step{{
			Name: "an_chapters", Doc: "Chapters of life, found from change points in monthly series of spending, towns, music genres, photos and distance (life chapters).",
			Reads: []string{"money_flow", "movement_visits", "places_visits", "music_listens", "photos_photos", "movement_days"},
			Go:    buildChapters,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || title", Doc: "one row per chapter and per change"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "When", Kind: Text},
			{Key: "changes", Label: "What changed", Kind: Text, Wide: true},
			{Key: "months", Label: "Months", Kind: Int},
			{Key: "app", Label: "From", Kind: Text},
		},
		Sections: []Section{
			{Key: "chapters", Title: "Chapters", Doc: "Newest first, each with what changed as it began."},
			{Key: "changes", Title: "Every change", Doc: "Each series' changes in level, newest first."},
		},
		Tiles: []Tile{
			{Label: "Chapters", Agg: "count", Kind: Int, Section: "chapters"},
			{Label: "Changes found", Agg: "count", Kind: Int, Section: "changes"},
			{Label: "This chapter", Agg: "first", Col: "title", Kind: Text, Section: "chapters"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "Months per chapter", X: "title", Y: "months", YKind: Int, Section: "chapters"}},
		Sort:   "section, pos",
	})
}
