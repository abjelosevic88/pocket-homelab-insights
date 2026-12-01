// Package appview is the ready-made view of one app: its records over a
// range, totalled the same way as every other view (confirmed, to review,
// left out, each opening its records), by month and by its natural groups.
package appview

import (
	"fmt"
	"sort"
	"strings"
)

// Row is one row of an app_<slug> model step.
type Row struct {
	App      string   `json:"app"`
	RecordID string   `json:"record_id"`
	Date     string   `json:"date"`
	Title    string   `json:"title"`
	Grp      string   `json:"grp"`
	Grp2     string   `json:"grp2"`
	Value    *int64   `json:"value"`
	Unit     string   `json:"unit"` // money | minutes | day
	Currency string   `json:"currency"`
	Path     string   `json:"path"`
	LeftOut  string   `json:"left_out"`
	TMax     *float64 `json:"t_max"`
	Precip   *float64 `json:"precip"`
}

// Rec is one record in a list.
type Rec struct {
	Key      string `json:"key"`
	Date     string `json:"date"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Value    *int64 `json:"value"`
	Currency string `json:"currency,omitempty"`
	URL      string `json:"url"`
	Note     string `json:"note,omitempty"`
}

// Bucket is a total of some records.
type Bucket struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value int64  `json:"value"`
	Count int    `json:"count"`
}

// Group is one way of splitting the confirmed total.
type Group struct {
	Title string   `json:"title"`
	Rows  []Bucket `json:"rows"`
}

// Stat is one extra figure (weather has no total).
type Stat struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Part is one part of the total.
type Part struct {
	Value int64  `json:"value"`
	Count int    `json:"count"`
	Note  string `json:"note"`
}

// View is one app's ready-made view.
type View struct {
	App      string `json:"app"`
	Unit     string `json:"unit"`
	Currency string `json:"currency,omitempty"`
	Measure  string `json:"measure"` // what the total is ("Spent", "Hours", …)
	Parts    struct {
		Confirmed  Part `json:"confirmed"`
		Unresolved Part `json:"unresolved"`
		LeftOut    Part `json:"left_out"`
	} `json:"parts"`
	Income     *int64   `json:"income,omitempty"` // Money: income beside the spending
	Months     []Bucket `json:"months"`
	Groups     []Group  `json:"groups"`
	Stats      []Stat   `json:"stats"`
	Records    []Rec    `json:"records"` // confirmed, newest first (at most MaxRecords)
	More       int      `json:"more"`    // confirmed records not listed
	Unresolved []Rec    `json:"unresolved"`
	LeftOut    []Rec    `json:"left_out"`
}

// MaxRecords listed per view.
const MaxRecords = 300

// Meta is what an app's view says about itself.
type Meta struct {
	Measure, Group, Group2, Unresolved string
}

// Metas per app.
var Metas = map[string]Meta{
	"garage":    {"Costs", "By vehicle", "By kind", "Nothing to review inside Garage; a cost that may also be in Money is in Car costs."},
	"money":     {"Spent", "By category", "", "Two transactions of the same kind, day, amount and payee with no shared id; the later one waits until you decide."},
	"time":      {"Hours", "By project", "By client", "Nothing to review inside Pocket Time; a session that may also be in Invoicing is in Projects."},
	"invoicing": {"Invoiced before tax", "By client", "By status", "Nothing to review: an invoice is one record in one app."},
	"calendar":  {"Hours booked", "By calendar", "Timed or all day", "Nothing to review inside Calendar."},
	"places":    {"Spent at places", "By kind", "By city", "Nothing to review inside Places; a visit paid with a Money transaction shares its id and is shown with it in Unusual spending."},
	"weather":   {"Diary days", "By place", "By weather", "Nothing to review inside Weather."},
}

// Build makes the view of one app's rows over [from, to] ("" = open).
// pending are records that wait for a review (by record id → note), with the
// amount they would add.
func Build(app string, rows []Row, from, to, base string, pending map[string]string) View {
	md := Metas[app]
	v := View{App: app, Measure: md.Measure, Months: []Bucket{}, Groups: []Group{}, Stats: []Stat{}, Records: []Rec{}, Unresolved: []Rec{}, LeftOut: []Rec{}}
	in := func(d string) bool { return d != "" && (from == "" || d >= from) && (to == "" || d <= to) }
	url := func(p string) string {
		if base == "" || p == "" {
			return ""
		}
		return strings.TrimRight(base, "/") + p
	}
	// the view's currency: the one most confirmed records are in
	cur := map[string]int{}
	for _, r := range rows {
		if r.Unit == "money" && r.LeftOut == "" && in(r.Date) {
			cur[r.Currency]++
		}
		if r.Unit != "" {
			v.Unit = r.Unit
		}
	}
	best := ""
	for c, n := range cur {
		if best == "" || n > cur[best] || (n == cur[best] && c < best) {
			best = c
		}
	}
	v.Currency = best
	if v.Unit == "" {
		v.Unit = map[string]string{"time": "minutes", "calendar": "minutes", "weather": "day"}[app]
		if v.Unit == "" {
			v.Unit = "money"
		}
	}
	rec := func(r Row, note string) Rec {
		detail := r.Grp
		if r.Grp2 != "" && r.Grp2 != r.Grp {
			detail = strings.TrimSpace(detail + " · " + r.Grp2)
		}
		return Rec{Key: app + ":" + r.RecordID, Date: r.Date, Title: r.Title, Detail: detail, Value: r.Value, Currency: r.Currency, URL: url(r.Path), Note: note}
	}
	months := map[string]*Bucket{}
	g1, g2 := map[string]*Bucket{}, map[string]*Bucket{}
	add := func(m map[string]*Bucket, k string, val int64) {
		if k == "" {
			k = "—"
		}
		b := m[k]
		if b == nil {
			b = &Bucket{Key: k, Label: k}
			m[k] = b
		}
		b.Value += val
		b.Count++
	}
	var income int64
	var confirmed []Rec
	var tmax []float64
	rain, snow := 0, 0
	for _, r := range rows {
		if r.LeftOut != "" {
			if r.Date == "" || in(r.Date) {
				v.LeftOut = append(v.LeftOut, rec(r, r.LeftOut))
				v.Parts.LeftOut.Count++
			}
			continue
		}
		if !in(r.Date) {
			continue
		}
		if r.Unit == "money" && r.Currency != v.Currency {
			v.LeftOut = append(v.LeftOut, rec(r, fmt.Sprintf("in %s, not %s (no conversion here)", r.Currency, v.Currency)))
			v.Parts.LeftOut.Count++
			continue
		}
		val := int64(0)
		if r.Value != nil {
			val = *r.Value
		}
		if note, ok := pending[r.RecordID]; ok {
			v.Unresolved = append(v.Unresolved, rec(r, note))
			v.Parts.Unresolved.Value += val
			v.Parts.Unresolved.Count++
			continue
		}
		if app == "money" {
			switch r.Grp2 {
			case "income":
				income += val
				confirmed = append(confirmed, rec(r, "income"))
				continue
			case "expense":
			default:
				continue
			}
		}
		if r.Unit == "count" {
			val = 1
		}
		if app == "weather" {
			if r.TMax != nil {
				tmax = append(tmax, *r.TMax)
			}
			switch r.Grp2 {
			case "rain":
				rain++
			case "snow":
				snow++
			}
			val = 1
		}
		v.Parts.Confirmed.Value += val
		v.Parts.Confirmed.Count++
		add(months, r.Date[:7], val)
		add(g1, r.Grp, val)
		if md.Group2 != "" {
			add(g2, r.Grp2, val)
		}
		confirmed = append(confirmed, rec(r, ""))
	}
	if app == "money" {
		v.Income = &income
	}
	v.Parts.Confirmed.Note = fmt.Sprintf("%d %s, each counted once", v.Parts.Confirmed.Count, plural(v.Parts.Confirmed.Count, "record", "records"))
	v.Parts.Unresolved.Note = md.Unresolved
	v.Parts.LeftOut.Note = "No date, another currency, still running or planned; each says why."
	sort.Slice(confirmed, func(i, j int) bool {
		if confirmed[i].Date != confirmed[j].Date {
			return confirmed[i].Date > confirmed[j].Date
		}
		return confirmed[i].Key > confirmed[j].Key
	})
	if len(confirmed) > MaxRecords {
		v.More = len(confirmed) - MaxRecords
		confirmed = confirmed[:MaxRecords]
	}
	v.Records = confirmed
	for _, k := range sortedKeys(months) {
		v.Months = append(v.Months, *months[k])
	}
	v.Groups = append(v.Groups, Group{Title: md.Group, Rows: byValue(g1)})
	if md.Group2 != "" {
		v.Groups = append(v.Groups, Group{Title: md.Group2, Rows: byValue(g2)})
	}
	if app == "weather" && len(tmax) > 0 {
		var sum, hi, lo float64 = 0, tmax[0], tmax[0]
		for _, t := range tmax {
			sum += t
			hi, lo = max(hi, t), min(lo, t)
		}
		v.Stats = append(v.Stats, Stat{"Average high", fmt.Sprintf("%.1f °C", sum/float64(len(tmax)))}, Stat{"Warmest day", fmt.Sprintf("%.1f °C", hi)},
			Stat{"Coldest high", fmt.Sprintf("%.1f °C", lo)}, Stat{"Days with rain", fmt.Sprint(rain)}, Stat{"Days with snow", fmt.Sprint(snow)})
	}
	return v
}

func byValue(m map[string]*Bucket) []Bucket {
	out := make([]Bucket, 0, len(m))
	for _, b := range m {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Value != out[j].Value {
			return out[i].Value > out[j].Value
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Label < out[j].Label
	})
	return out
}

func sortedKeys(m map[string]*Bucket) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
