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

// 9.4 Behaviour: types of day, by transparent rules over the daily
// features. ClassifyDay is a contract: the Flows output classifies days
// with only the apps it may send (have), so a feature of an excluded app
// is treated as absent, never as zero.

// The types of day (stable keys), in the order the rules try them.
const (
	DayTravel   = "travel"
	DayMeetings = "meeting_heavy"
	DayWork     = "work_day"
	DayOutdoors = "outdoors"
	DaySocial   = "social"
	DayRest     = "rest"
	DayMixed    = "mixed"
)

// DayTypes are every type ClassifyDay gives, in display order (the order
// the rules try them); "" means nothing to go by.
var DayTypes = []string{DayTravel, DayMeetings, DayWork, DayOutdoors, DaySocial, DayRest, DayMixed}

var dayTypeLabels = map[string]string{
	DayTravel: "Travel", DayMeetings: "Meeting-heavy", DayWork: "Work day", DayOutdoors: "Outdoors",
	DaySocial: "Social", DayRest: "Rest", DayMixed: "Mixed",
}

// DayTypeLabel is a type's short English label ("Work day"); "" for "".
func DayTypeLabel(typ string) string {
	if l, ok := dayTypeLabels[typ]; ok {
		return l
	}
	return typ
}

// The rules' thresholds.
const (
	tripKm       = 150   // moved this far: a travel day
	awayTownMin  = 240   // out of the home town this long: travel
	meetingsMany = 4     // this many meetings: meeting-heavy
	busyMany     = 240   // or this many minutes busy in the calendar
	workMin      = 240   // worked this long: a work day
	outdoorMin   = 60    // an outing or workouts this long: outdoors
	stepsMany    = 15000 // or this many steps
	restWorkMin  = 60    // rest: under this much work,
	restSteps    = 6000  // fewer steps,
	restKm       = 10    // less distance,
	restAwayMin  = 120   // less time away from home,
	restWorkout  = 30    // shorter workouts
)

var dayFeatApp = func() map[string]string {
	m := map[string]string{}
	for _, f := range dayFeats {
		m[f.Key] = f.App
	}
	return m
}()

// ClassifyDay gives one day a type, by the first rule that holds, with the
// facts it rests on (the type keys as in DayTypes):
//
//	travel         on a Pocket Travel trip, or 4 h or more out of your home
//	               town, or 150 km or more moved
//	meeting_heavy  4 or more meetings, or 4 h or more busy in the calendar
//	work_day       4 h or more worked (Time and Invoicing)
//	outdoors       an outing or workouts of 1 h or more, or 15,000+ steps
//	social         an outing with others, or a one-off event with others on
//	               a day with at most one meeting and under 2 h worked
//	rest           none of these, and little going on: under 1 h worked, at
//	               most one meeting, and (where known) under 6,000 steps,
//	               10 km moved, 2 h away from home and 30 min of workouts
//	mixed          none of these, and more going on than on a rest day
//
// v holds the day's features by DayFeature.Key (a missing key or NaN is
// unknown). Only features whose app have(app) allows are read; the rest
// count as unknown, not as zero. When no rule up to social holds and fewer
// than two of work, meetings, steps, distance, time away and workouts are
// known, there is too little to tell rest from mixed and the type is ""
// (as with nothing to go by at all).
func ClassifyDay(v map[string]float64, have func(app string) bool) (typ string, reasons []string) {
	get := func(key string) (float64, bool) {
		app, ok := dayFeatApp[key]
		if !ok || (have != nil && !have(app)) {
			return 0, false
		}
		x, ok := v[key]
		if !ok || math.IsNaN(x) {
			return 0, false
		}
		return x, true
	}
	known := false
	for _, f := range dayFeats {
		if f.Key == "mood" || f.Key == "t_max" || f.Key == "precip" {
			continue
		}
		if _, ok := get(f.Key); ok {
			known = true
			break
		}
	}
	if !known {
		return "", nil
	}
	wt, okT := get("work_time")
	wi, okI := get("work_invoicing")
	work, workKnown := wt+wi, okT || okI
	meet, meetKnown := get("meetings")
	busy, _ := get("busy_min")

	// travel
	if x, ok := get("on_trip"); ok && x >= 1 {
		reasons = append(reasons, "on a Pocket Travel trip")
	}
	if x, ok := get("out_of_town_min"); ok && x >= awayTownMin {
		reasons = append(reasons, hrs(x)+" out of your home town")
	}
	if x, ok := get("distance_km"); ok && x >= tripKm {
		reasons = append(reasons, fmt.Sprintf("%s km moved", whole(x)))
	}
	if len(reasons) > 0 {
		return DayTravel, reasons
	}
	// meeting-heavy
	if meetKnown && meet >= meetingsMany {
		reasons = append(reasons, plural(meet, "meeting"))
	}
	if busy >= busyMany {
		reasons = append(reasons, hrs(busy)+" in meetings")
	}
	if len(reasons) > 0 {
		if workKnown && work > 0 {
			reasons = append(reasons, hrs(work)+" worked")
		}
		return DayMeetings, reasons
	}
	// work day
	if workKnown && work >= workMin {
		reasons = append(reasons, hrs(work)+" worked")
		if meetKnown && meet > 0 {
			reasons = append(reasons, plural(meet, "meeting"))
		}
		return DayWork, reasons
	}
	// outdoors
	if x, ok := get("outing_min"); ok && x >= outdoorMin {
		reasons = append(reasons, "an outing of "+hrs(x))
	}
	if x, ok := get("workout_min"); ok && x >= outdoorMin {
		reasons = append(reasons, hrs(x)+" of workouts")
	}
	if x, ok := get("steps"); ok && x >= stepsMany {
		reasons = append(reasons, whole(x)+" steps")
	}
	if len(reasons) > 0 {
		return DayOutdoors, reasons
	}
	// social
	if x, ok := get("outing_people"); ok && x >= 1 {
		reasons = append(reasons, "an outing with "+plural(x, "person"))
	}
	if x, ok := get("with_people"); ok && x >= 1 && (!meetKnown || meet <= 1) && (!workKnown || work < 120) {
		reasons = append(reasons, plural(x, "one-off event")+" with others")
	}
	if len(reasons) > 0 {
		return DaySocial, reasons
	}
	// rest
	rest := true
	activity := 0 // facts known
	if workKnown {
		activity++
		if work >= restWorkMin {
			rest = false
		} else {
			reasons = append(reasons, "under 1 h worked")
		}
	}
	if meetKnown {
		activity++
		if meet > 1 {
			rest = false
		} else if meet == 0 {
			reasons = append(reasons, "no meetings")
		} else {
			reasons = append(reasons, "one meeting")
		}
	}
	for _, c := range []struct {
		key   string
		limit float64
		say   func(float64) string
	}{
		{"steps", restSteps, func(x float64) string { return whole(x) + " steps" }},
		{"distance_km", restKm, func(x float64) string { return whole(x) + " km moved" }},
		{"away_min", restAwayMin, func(x float64) string { return hrs(x) + " away from home" }},
		{"workout_min", restWorkout, func(x float64) string { return hrs(x) + " of workouts" }},
	} {
		if x, ok := get(c.key); ok {
			activity++
			if x >= c.limit {
				rest = false
			} else {
				reasons = append(reasons, c.say(x))
			}
		}
	}
	if activity < 2 {
		return "", nil // too little to tell rest from a day with no records
	}
	if rest {
		return DayRest, reasons
	}
	// mixed: the facts that kept it from the others
	reasons = nil
	if workKnown && work > 0 {
		reasons = append(reasons, hrs(work)+" worked")
	}
	if meetKnown && meet > 0 {
		reasons = append(reasons, plural(meet, "meeting"))
	}
	if x, ok := get("steps"); ok {
		reasons = append(reasons, whole(x)+" steps")
	}
	if x, ok := get("distance_km"); ok && x > 0 {
		reasons = append(reasons, whole(x)+" km moved")
	}
	if x, ok := get("away_min"); ok && x > 0 {
		reasons = append(reasons, hrs(x)+" away from home")
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "some records, none that fit a rule")
	}
	return DayMixed, reasons
}

// hrs says minutes as hours ("45 min", "2 h", "2.5 h").
func hrs(min float64) string {
	if min < 60 {
		return fmt.Sprintf("%.0f min", min)
	}
	h := math.Round(min/30) / 2
	if h == math.Trunc(h) {
		return fmt.Sprintf("%.0f h", h)
	}
	return fmt.Sprintf("%.1f h", h)
}

// whole says a number rounded, with thousands separated by commas.
func whole(x float64) string {
	n := int64(math.Round(x))
	s := fmt.Sprint(n)
	if n < 0 {
		return "-" + whole(-x)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func plural(n float64, one string) string {
	if math.Round(n) == 1 {
		return "one " + one
	}
	if one == "person" {
		return whole(n) + " people"
	}
	return whole(n) + " " + one + "s"
}

// dailyRows reads the daily step: dates and each day's known features.
func dailyRows(ctx context.Context, conn *sql.Conn) ([]string, []map[string]float64, error) {
	rows, err := Query(ctx, conn, `SELECT * FROM daily ORDER BY date`)
	if err != nil {
		return nil, nil, err
	}
	dates := make([]string, len(rows))
	vals := make([]map[string]float64, len(rows))
	for i, r := range rows {
		dates[i] = Str(r["date"])
		m := map[string]float64{}
		for _, f := range dayFeats {
			if x, ok := r[f.Key]; ok && x != nil {
				m[f.Key] = F(x)
			}
		}
		vals[i] = m
	}
	return dates, vals, nil
}

func buildDayTypes(ctx context.Context, conn *sql.Conn) error {
	dates, vals, err := dailyRows(ctx, conn)
	if err != nil {
		return err
	}
	cols := []Col{{"section", "VARCHAR"}, {"pos", "BIGINT"}, {"title", "VARCHAR"}, {"date", "VARCHAR"}, {"weekday", "VARCHAR"},
		{"type", "VARCHAR"}, {"reasons", "VARCHAR"}, {"days", "BIGINT"}, {"share", "DOUBLE"}, {"recent", "BIGINT"}, {"last", "VARCHAR"}}
	var rows [][]any
	type agg struct {
		days, recent int
		last         string
	}
	per := map[string]*agg{}
	newest := ""
	if len(dates) > 0 {
		newest = dates[len(dates)-1]
	}
	nt, _ := time.Parse("2006-01-02", newest)
	total := 0
	pos := 0
	for i := len(dates) - 1; i >= 0; i-- {
		typ, why := ClassifyDay(vals[i], nil)
		if typ == "" {
			continue
		}
		d, err := time.Parse("2006-01-02", dates[i])
		if err != nil {
			continue
		}
		total++
		a := per[typ]
		if a == nil {
			a = &agg{last: dates[i]}
			per[typ] = a
		}
		a.days++
		if nt.Sub(d) < 90*24*time.Hour {
			a.recent++
		}
		rows = append(rows, []any{"days", pos, dates[i], dates[i], d.Weekday().String()[:3], DayTypeLabel(typ), strings.Join(why, "; "), nil, nil, nil, nil})
		pos++
	}
	types := make([]string, 0, len(per))
	for t := range per {
		types = append(types, t)
	}
	sort.Slice(types, func(i, j int) bool {
		if per[types[i]].days != per[types[j]].days {
			return per[types[i]].days > per[types[j]].days
		}
		return types[i] < types[j]
	})
	for i, t := range types {
		a := per[t]
		rows = append(rows, []any{"types", i, DayTypeLabel(t), nil, nil, t, typeDoc[t], a.days, float64(a.days) / float64(total), a.recent, a.last})
	}
	return writeMany(ctx, conn, "an_day_types", cols, rows)
}

var typeDoc = map[string]string{
	DayTravel:   "on a trip, 4 h or more out of your home town, or 150 km or more moved",
	DayMeetings: "4 or more meetings, or 4 h or more in meetings",
	DayWork:     "4 h or more worked",
	DayOutdoors: "an outing or workouts of 1 h or more, or 15,000 steps or more",
	DaySocial:   "an outing with others, or a one-off event with others on a light day",
	DayRest:     "little worked, at most one meeting, few steps and little moving",
	DayMixed:    "something going on, but no rule fits",
}

func init() {
	Register(&Analysis{
		ID: "day-types", Name: "Types of day", Area: "9.4",
		Doc:      "Each day sorted into one of a few types (travel, meeting-heavy, work day, outdoors, social, rest, mixed) by plain rules over what your apps recorded, with the reasons.",
		Method:   "The rules are tried in order and the first that holds gives the type: travel (on a Pocket Travel trip, 4 h or more out of your home town, or 150 km or more moved), meeting-heavy (4 or more meetings, or 4 h or more busy in the calendar), work day (4 h or more worked in Time or Invoicing), outdoors (a Trails outing or Health workouts of 1 h or more, or 15,000 steps or more), social (an outing with others, or a one-off calendar event with others on a day with at most one meeting and under 2 h worked), rest (under 1 h worked, at most one meeting, and where known under 6,000 steps, 10 km moved, 2 h away from home and 30 min of workouts), else mixed. Rest and mixed need at least two of those facts known. A feature whose app is not linked is unknown, not zero. Days with too little to go by are left out. The last 90 days count back from your newest day, not from today.",
		Optional: dayApps(),
		Steps: []model.Step{{
			Name: "an_day_types", Doc: "Each day's type by the day-type rules, with the reasons, and how many days of each type (types of day).",
			Reads: []string{"daily"},
			Go:    buildDayTypes,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || title", Doc: "one row per day and per type"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Day or type", Kind: Text},
			{Key: "type", Label: "Type", Kind: Text},
			{Key: "reasons", Label: "Why", Kind: Text, Wide: true},
			{Key: "days", Label: "Days", Kind: Int},
			{Key: "share", Label: "Share", Kind: Pct},
			{Key: "recent", Label: "Last 90 days", Kind: Int},
			{Key: "last", Label: "Last", Kind: Date},
		},
		Sections: []Section{
			{Key: "types", Title: "Types", Doc: "How many days of each type."},
			{Key: "days", Title: "Day by day", Doc: "Each day's type and why, newest first."},
		},
		Tiles: []Tile{
			{Label: "Days sorted", Agg: "sum", Col: "days", Kind: Int, Section: "types"},
			{Label: "Most common", Agg: "first", Col: "title", Kind: Text, Section: "types"},
			{Label: "Types", Agg: "count", Kind: Int, Section: "types"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "Days of each type", X: "title", Y: "days", YKind: Int, Section: "types"}},
		Sort:   "section = 'days', pos",
		Limit:  400,
		Output: true,
	})
}
