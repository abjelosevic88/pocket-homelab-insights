package intake

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/teambition/rrule-go"
)

// Context for the first analyses (cash-flow forecast, unusual spending):
// what was on the calendar, where the person went and what the weather was.
// Places visits name the Money transaction they were paid with
// (money_tx_id), a shared id like Garage's.

// ---- Calendar ----

// CalEvent is one calendar event, or one occurrence of a repeating one.
type CalEvent struct {
	App       string `json:"app"`
	RecordID  string `json:"record_id"` // "event:<uid>" | "event:<uid>@20261130T173000Z"
	Date      string `json:"date"`      // the local day it starts
	Path      string `json:"path"`      // the day in Pocket Calendar
	Title     string `json:"title"`
	Calendar  string `json:"calendar"`
	Location  string `json:"location"`
	AllDay    bool   `json:"all_day"`
	StartedAt string `json:"started_at"`
	EndedAt   string `json:"ended_at"`
	Minutes   int64  `json:"minutes"`
	Days      int64  `json:"days"` // local days it covers (1 for most)
	Recurring bool   `json:"recurring"`
	Series    string `json:"series"` // the event's UID
	Busy      bool   `json:"busy"`   // not marked free (TRANSP:TRANSPARENT)
	UpdatedAt string `json:"updated_at"`
}

// CalPerson is someone an event was with (an attendee or the organiser):
// their name and e-mail address, nothing else.
type CalPerson struct {
	App      string `json:"app"`
	RecordID string `json:"record_id"` // "person:<uid>:<email or name>"
	Date     string `json:"date"`      // the event's (first) day
	Path     string `json:"path"`
	Series   string `json:"series"`
	Event    string `json:"event"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Role     string `json:"role"` // attendee | organizer
}

// Calendar reads GET /api/v1/export.ics of Pocket Calendar: every event of
// the person's own calendars as iCalendar, each with its calendar's name
// (X-WR-CALNAME). Descriptions, attendees, organisers, alarms and links are
// walked past unread; repeating events are expanded into occurrences from
// CalendarPast before the export to CalendarAhead after it.
type Calendar struct{}

func (Calendar) App() string  { return "calendar" }
func (Calendar) Name() string { return "Pocket Calendar" }

// CalendarSchemas are the export contract versions this adapter reads
// (X-POCKET-SCHEMA on the VCALENDAR; absent = 1).
var CalendarSchemas = map[string]bool{"1": true}

// The window repeating events are expanded in, and the caps that keep one
// runaway rule from filling the lake.
var (
	CalendarPast   = 3 * 365 * 24 * time.Hour
	CalendarAhead  = 90 * 24 * time.Hour
	maxOccurrences = 2000   // per repeating event
	maxCalRows     = 200000 // per export
)

var calKept = []string{"VCALENDAR", "VCALENDAR.PRODID", "VCALENDAR.X-POCKET-SCHEMA", "VCALENDAR.VEVENT"}
var calEventKept = []string{"UID", "SUMMARY", "LOCATION", "DTSTART", "DTEND", "DURATION", "RRULE", "RDATE", "EXDATE", "RECURRENCE-ID", "STATUS", "TRANSP", "X-WR-CALNAME", "LAST-MODIFIED", "DTSTAMP", "ATTENDEE", "ORGANIZER"}

func (Calendar) Read(r io.Reader, max int64, insp *Inspector) (*Batch, int64, error) {
	b := &Batch{App: "calendar", Schema: "calendar/1"}
	keep := map[string]bool{}
	b.Kept = append(b.Kept, calKept...)
	for _, k := range calKept {
		keep[k] = true
	}
	for _, f := range calEventKept {
		keep["VCALENDAR.VEVENT."+f] = true
		b.Kept = append(b.Kept, "VCALENDAR.VEVENT."+f)
	}
	var events []*icsComp
	top, n, err := readICS(r, max, insp, keep, func(c *icsComp) error {
		events = append(events, c)
		if len(events) > maxCalRows {
			return fmt.Errorf("more than %d events in one export", maxCalRows)
		}
		return nil
	})
	if err != nil {
		return nil, n, err
	}
	prodid := ""
	schema := "1"
	if p, ok := top.get("PRODID"); ok {
		prodid = p.Value
	}
	if p, ok := top.get("X-POCKET-SCHEMA"); ok {
		schema = strings.TrimSpace(p.Value)
	}
	if !strings.Contains(prodid, "Pocket Calendar") {
		return nil, n, &SchemaError{fmt.Sprintf("not a Pocket Calendar export (PRODID %q)", prodid)}
	}
	if !CalendarSchemas[schema] {
		return nil, n, &SchemaError{fmt.Sprintf("Pocket Calendar export contract %s is newer than this Insights knows (it reads %s); update Insights", schema, keys(CalendarSchemas))}
	}
	b.Schema = "calendar/" + schema
	now := time.Now()
	from, to := now.Add(-CalendarPast), now.Add(CalendarAhead)

	// masters and their overrides (RECURRENCE-ID), by UID
	type series struct {
		master    *icsComp
		overrides map[int64]*icsComp // by the original start (unix)
	}
	byUID := map[string]*series{}
	var order []string
	for _, c := range events {
		uid := icsText(propVal(c, "UID"))
		if uid == "" {
			b.Dropped++
			continue
		}
		s := byUID[uid]
		if _, isOverride := c.get("RECURRENCE-ID"); s != nil && s.master != nil && !isOverride {
			// the same UID twice (copied between two calendars): two events
			for i := 2; ; i++ {
				alt := fmt.Sprintf("%s~%d", uid, i)
				if byUID[alt] == nil {
					uid, s = alt, nil
					break
				}
			}
		}
		if s == nil {
			s = &series{overrides: map[int64]*icsComp{}}
			byUID[uid] = s
			order = append(order, uid)
		}
		if rid, ok := c.get("RECURRENCE-ID"); ok {
			if t, _, ok := icsTime(rid); ok {
				s.overrides[t.Unix()] = c
				continue
			}
		}
		s.master = c
	}
	et := Table{Schema: Schemas["calendar_events"]}
	add := func(c *icsComp, uid string, start, end time.Time, allDay, recurring bool, key string) {
		if strings.EqualFold(propVal(c, "STATUS"), "CANCELLED") {
			b.Dropped++
			return
		}
		ev := CalEvent{App: "calendar", RecordID: "event:" + uid, Title: firstOf(icsText(propVal(c, "SUMMARY")), "(No title)"),
			Calendar: icsText(propVal(c, "X-WR-CALNAME")), Location: icsText(propVal(c, "LOCATION")), AllDay: allDay,
			Recurring: recurring, Series: uid, Busy: !strings.EqualFold(propVal(c, "TRANSP"), "TRANSPARENT"),
			UpdatedAt: icsStamp(firstOf(propVal(c, "LAST-MODIFIED"), propVal(c, "DTSTAMP")))}
		if key != "" {
			ev.RecordID += "@" + key
		}
		if allDay {
			ev.Date = start.Format("2006-01-02")
			days := int64(end.Sub(start).Hours()/24 + 0.5)
			if days < 1 {
				days = 1
			}
			ev.Days = days
			ev.StartedAt, ev.EndedAt = ev.Date, end.Format("2006-01-02")
		} else {
			ls, le := start.In(time.Local), end.In(time.Local)
			ev.Date = ls.Format("2006-01-02")
			ev.StartedAt, ev.EndedAt = start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339)
			if m := int64(end.Sub(start).Minutes()); m > 0 {
				ev.Minutes = m
			}
			ev.Days = 1
			if le.After(ls) {
				// local days touched (an event ending at midnight stays on its day)
				d0 := time.Date(ls.Year(), ls.Month(), ls.Day(), 0, 0, 0, 0, time.Local)
				d1 := time.Date(le.Year(), le.Month(), le.Day(), 0, 0, 0, 0, time.Local)
				if le.Equal(d1) {
					d1 = d1.AddDate(0, 0, -1)
				}
				if n := int64(d1.Sub(d0).Hours()/24+0.5) + 1; n > 1 {
					ev.Days = n
				}
			}
		}
		ev.Path = "/day/" + ev.Date
		et.Rows, et.IDs = append(et.Rows, ev), append(et.IDs, ev.RecordID)
		b.span(ev.Date)
	}
	for _, uid := range order {
		s := byUID[uid]
		m := s.master
		if m == nil {
			// overrides without their series: each stands alone
			for _, c := range s.overrides {
				if st, ad, ok := eventSpan(c); ok {
					add(c, uid, st, ad.end, ad.allDay, true, occKey(st, ad.allDay))
				}
			}
			continue
		}
		start, sp, ok := eventSpan(m)
		if !ok {
			b.Dropped++
			continue
		}
		rule := propVal(m, "RRULE")
		if rule == "" && len(m.all("RDATE")) == 0 {
			add(m, uid, start, sp.end, sp.allDay, false, "")
			continue
		}
		set := &rrule.Set{}
		if rule != "" {
			opt, err := rrule.StrToROptionInLocation(rule, start.Location())
			if err != nil {
				// a rule we cannot read: keep the first occurrence only
				add(m, uid, start, sp.end, sp.allDay, false, "")
				continue
			}
			opt.Dtstart = start
			if !opt.Until.IsZero() && sp.allDay {
				opt.Until = time.Date(opt.Until.Year(), opt.Until.Month(), opt.Until.Day(), 23, 59, 59, 0, start.Location())
			}
			rr, err := rrule.NewRRule(*opt)
			if err != nil {
				add(m, uid, start, sp.end, sp.allDay, false, "")
				continue
			}
			set.RRule(rr)
		} else {
			set.RDate(start)
		}
		set.DTStart(start)
		for _, p := range m.all("RDATE") {
			for _, t := range icsTimes(p) {
				set.RDate(t)
			}
		}
		for _, p := range m.all("EXDATE") {
			for _, t := range icsTimes(p) {
				set.ExDate(t)
			}
		}
		dur := sp.end.Sub(start)
		lo := from.Add(-dur)
		occ := set.Between(lo, to, true)
		if len(occ) > maxOccurrences {
			occ = occ[len(occ)-maxOccurrences:]
			b.Dropped++
		}
		for _, t := range occ {
			if o, ok := s.overrides[t.Unix()]; ok {
				if st, osp, ok := eventSpan(o); ok {
					add(o, uid, st, osp.end, osp.allDay, true, occKey(t, sp.allDay))
				}
				continue
			}
			add(m, uid, t, t.Add(dur), sp.allDay, true, occKey(t, sp.allDay))
		}
		if len(et.Rows) > maxCalRows {
			return nil, n, fmt.Errorf("more than %d calendar rows after expanding repeating events", maxCalRows)
		}
	}
	sort.Slice(et.Rows, func(i, j int) bool { return et.Rows[i].(CalEvent).RecordID < et.Rows[j].(CalEvent).RecordID })
	et.IDs = et.IDs[:0]
	for _, row := range et.Rows {
		et.IDs = append(et.IDs, row.(CalEvent).RecordID)
	}
	// who an event was with (name and e-mail address only): for matching
	// people across Contacts, Calendar and Mail
	pt := Table{Schema: Schemas["calendar_people"]}
	seenP := map[string]bool{}
	for _, uid := range order {
		s := byUID[uid]
		comps := []*icsComp{}
		if s.master != nil {
			comps = append(comps, s.master)
		}
		for _, c := range s.overrides {
			comps = append(comps, c)
		}
		for _, c := range comps {
			if strings.EqualFold(propVal(c, "STATUS"), "CANCELLED") {
				continue
			}
			st, sp, ok := eventSpan(c)
			if !ok {
				continue
			}
			date := st.Format("2006-01-02")
			if !sp.allDay {
				date = st.In(time.Local).Format("2006-01-02")
			}
			for _, role := range []string{"ATTENDEE", "ORGANIZER"} {
				for _, p := range c.all(role) {
					email := strings.ToLower(strings.TrimSpace(p.Value))
					if i := strings.Index(strings.ToLower(email), "mailto:"); i >= 0 {
						email = strings.TrimSpace(email[i+7:])
					}
					if !strings.Contains(email, "@") {
						email = ""
					}
					name := icsText(strings.Trim(p.Params["CN"], `"`))
					key := firstOf(email, strings.ToLower(name))
					if key == "" {
						continue
					}
					id := "person:" + uid + ":" + key
					if seenP[id] {
						continue
					}
					seenP[id] = true
					pt.Rows = append(pt.Rows, CalPerson{App: "calendar", RecordID: id, Date: date, Path: "/day/" + date, Series: uid,
						Event: firstOf(icsText(propVal(c, "SUMMARY")), "(No title)"), Name: name, Email: email, Role: strings.ToLower(role)})
				}
			}
		}
	}
	sort.Slice(pt.Rows, func(i, j int) bool { return pt.Rows[i].(CalPerson).RecordID < pt.Rows[j].(CalPerson).RecordID })
	for _, row := range pt.Rows {
		pt.IDs = append(pt.IDs, row.(CalPerson).RecordID)
	}
	b.Extra = []Table{et, pt}
	b.Records = len(et.Rows)
	return b, n, nil
}

type span struct {
	end    time.Time
	allDay bool
}

// eventSpan reads DTSTART and DTEND (or DURATION).
func eventSpan(c *icsComp) (time.Time, span, bool) {
	p, ok := c.get("DTSTART")
	if !ok {
		return time.Time{}, span{}, false
	}
	start, allDay, ok := icsTime(p)
	if !ok {
		return time.Time{}, span{}, false
	}
	end := start
	if e, ok := c.get("DTEND"); ok {
		if t, _, ok := icsTime(e); ok && !t.Before(start) {
			end = t
		}
	} else if d, ok := c.get("DURATION"); ok {
		end = start.Add(icsDuration(d.Value))
	}
	if allDay && !end.After(start) {
		end = start.AddDate(0, 0, 1)
	}
	return start, span{end: end, allDay: allDay}, true
}

func occKey(t time.Time, allDay bool) string {
	if allDay {
		return t.Format("20060102")
	}
	return t.UTC().Format("20060102T150405Z")
}

func propVal(c *icsComp, name string) string {
	p, _ := c.get(name)
	return p.Value
}

// icsTime reads a DATE or DATE-TIME property (TZID, UTC "Z", or floating =
// this box's zone). All-day dates are midnight in this box's zone.
func icsTime(p icsProp) (time.Time, bool, bool) {
	v := strings.TrimSpace(p.Value)
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return parseICSTime(v, p.Params)
}

func icsTimes(p icsProp) []time.Time {
	var out []time.Time
	for _, v := range strings.Split(p.Value, ",") {
		if t, _, ok := parseICSTime(strings.TrimSpace(v), p.Params); ok {
			out = append(out, t)
		}
	}
	return out
}

var zoneCache = map[string]*time.Location{}

func parseICSTime(v string, params map[string]string) (time.Time, bool, bool) {
	if strings.EqualFold(params["VALUE"], "DATE") || len(v) == 8 {
		t, err := time.ParseInLocation("20060102", v, time.Local)
		return t, true, err == nil
	}
	if strings.HasSuffix(v, "Z") {
		t, err := time.Parse("20060102T150405Z", v)
		return t, false, err == nil
	}
	loc := time.Local
	if tz := params["TZID"]; tz != "" {
		if l, ok := zoneCache[tz]; ok {
			loc = l
		} else if l, err := time.LoadLocation(strings.TrimPrefix(tz, "/")); err == nil {
			zoneCache[tz], loc = l, l
		} else {
			zoneCache[tz] = time.Local
		}
	}
	t, err := time.ParseInLocation("20060102T150405", v, loc)
	return t, false, err == nil
}

// icsDuration reads an RFC 5545 duration (P1D, PT1H30M, P1W).
func icsDuration(v string) time.Duration {
	v = strings.TrimSpace(strings.ToUpper(v))
	neg := strings.HasPrefix(v, "-")
	v = strings.TrimLeft(v, "+-")
	v = strings.TrimPrefix(v, "P")
	var d time.Duration
	num := 0
	inTime := false
	for _, ch := range v {
		switch {
		case ch >= '0' && ch <= '9':
			num = num*10 + int(ch-'0')
		case ch == 'T':
			inTime = true
		case ch == 'W':
			d += time.Duration(num) * 7 * 24 * time.Hour
			num = 0
		case ch == 'D':
			d += time.Duration(num) * 24 * time.Hour
			num = 0
		case ch == 'H' && inTime:
			d += time.Duration(num) * time.Hour
			num = 0
		case ch == 'M' && inTime:
			d += time.Duration(num) * time.Minute
			num = 0
		case ch == 'S' && inTime:
			d += time.Duration(num) * time.Second
			num = 0
		}
	}
	if neg {
		return -d
	}
	return d
}

// icsStamp turns 20261201T125416Z into RFC 3339 ("" when unreadable).
func icsStamp(v string) string {
	if t, err := time.Parse("20060102T150405Z", strings.TrimSpace(v)); err == nil {
		return t.Format(time.RFC3339)
	}
	return ""
}

// ---- Places ----

// Visit is one Pocket Places visit (that happened or is planned).
type Visit struct {
	App       string `json:"app"`
	RecordID  string `json:"record_id"` // "visit:41"
	Date      string `json:"date"`
	Path      string `json:"path"` // the place's page
	PlaceID   int64  `json:"place_id"`
	Place     string `json:"place"`
	Kind      string `json:"kind"`
	City      string `json:"city"`
	Country   string `json:"country"`
	Minutes   int64  `json:"minutes"`
	Spent     int64  `json:"spent"` // minor units
	Currency  string `json:"currency"`
	MoneyTxID int64  `json:"money_tx_id"` // the Money transaction it was paid with (0 = none)
	Planned   bool   `json:"planned"`
	Trip      string `json:"trip"`
	UpdatedAt string `json:"updated_at"`
}

// Place is one Pocket Places place.
type Place struct {
	App       string   `json:"app"`
	RecordID  string   `json:"record_id"` // "place:8"
	Path      string   `json:"path"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	City      string   `json:"city"`
	Country   string   `json:"country"`
	Lat       *float64 `json:"lat"`
	Lng       *float64 `json:"lng"`
	Status    string   `json:"status"` // want | been
	UpdatedAt string   `json:"updated_at"`
}

// Places reads GET /api/v1/export.json of Pocket Places
// ({"app":"pocket-places","places":[…],"visits":[…],"lists":[…]}). Notes,
// who a visit was with, addresses, phone numbers, websites and lists are
// walked past unread.
type Places struct{}

func (Places) App() string  { return "places" }
func (Places) Name() string { return "Pocket Places" }

// PlacesSchemas are the export contract versions this adapter reads.
var PlacesSchemas = map[string]bool{"1": true}

func (Places) Read(r io.Reader, max int64, insp *Inspector) (*Batch, int64, error) {
	b := &Batch{App: "places", Schema: "places/1"}
	var app, schema string
	type place struct {
		ID        int64    `json:"id"`
		Name      string   `json:"name"`
		Kind      string   `json:"kind"`
		City      string   `json:"city"`
		Country   string   `json:"country"`
		Lat       *float64 `json:"lat"`
		Lng       *float64 `json:"lng"`
		Status    string   `json:"status"`
		Currency  string   `json:"currency"`
		UpdatedAt string   `json:"updated_at"`
	}
	type visit struct {
		ID        int64  `json:"id"`
		PlaceID   int64  `json:"place_id"`
		Date      string `json:"date"`
		Planned   bool   `json:"planned"`
		Minutes   int64  `json:"minutes"`
		Spent     int64  `json:"spent"`
		Currency  string `json:"currency"`
		MoneyTxID *int64 `json:"money_tx_id"`
		TripName  string `json:"trip_name"`
		UpdatedAt string `json:"updated_at"`
		PlaceName string `json:"place_name"`
		PlaceKind string `json:"place_kind"`
		City      string `json:"city"`
	}
	var places []place
	var visits []visit
	str := func(dst *string) Handler {
		return func(raw json.RawMessage) error { _ = json.Unmarshal(raw, dst); return nil }
	}
	w := &Walker{Inspect: insp, Handlers: map[string]Handler{
		"app":            str(&app),
		"version":        str(&b.AppVersion),
		"exported_at":    str(&b.ExportedAt),
		"schema_version": func(raw json.RawMessage) error { schema = strings.Trim(string(raw), `"`); return nil },
		"places[]": func(raw json.RawMessage) error {
			var p place
			if err := json.Unmarshal(raw, &p); err != nil {
				return fmt.Errorf("a place: %w", err)
			}
			places = append(places, p)
			return nil
		},
		"visits[]": func(raw json.RawMessage) error {
			var v visit
			if err := json.Unmarshal(raw, &v); err != nil {
				return fmt.Errorf("a visit: %w", err)
			}
			visits = append(visits, v)
			return nil
		},
	}}
	b.Kept = []string{"app", "version", "exported_at", "schema_version", "places[]", "visits[]"}
	for _, f := range []string{"id", "name", "kind", "city", "country", "lat", "lng", "status", "currency", "updated_at"} {
		b.Kept = append(b.Kept, "places[]."+f)
	}
	for _, f := range []string{"id", "place_id", "date", "planned", "minutes", "spent", "currency", "money_tx_id", "trip_name", "updated_at", "place_name", "place_kind", "city"} {
		b.Kept = append(b.Kept, "visits[]."+f)
	}
	if err := w.Walk(r, max); err != nil {
		return nil, w.Bytes, err
	}
	if app != "pocket-places" {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("not a Pocket Places export (app %q)", app)}
	}
	if schema == "" {
		schema = "1"
	}
	if !PlacesSchemas[schema] {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("Pocket Places export contract %s is newer than this Insights knows (it reads %s); update Insights", schema, keys(PlacesSchemas))}
	}
	b.Schema = "places/" + schema
	byID := map[int64]place{}
	pt := Table{Schema: Schemas["places_places"]}
	sort.Slice(places, func(i, j int) bool { return places[i].ID < places[j].ID })
	for _, p := range places {
		byID[p.ID] = p
		row := Place{App: "places", RecordID: fmt.Sprintf("place:%d", p.ID), Path: fmt.Sprintf("/places/%d", p.ID), Name: strings.TrimSpace(p.Name),
			Kind: p.Kind, City: strings.TrimSpace(p.City), Country: strings.TrimSpace(p.Country), Lat: p.Lat, Lng: p.Lng, Status: p.Status, UpdatedAt: p.UpdatedAt}
		pt.Rows, pt.IDs = append(pt.Rows, row), append(pt.IDs, row.RecordID)
	}
	vt := Table{Schema: Schemas["places_visits"]}
	sort.Slice(visits, func(i, j int) bool { return visits[i].ID < visits[j].ID })
	for _, v := range visits {
		p := byID[v.PlaceID]
		row := Visit{App: "places", RecordID: fmt.Sprintf("visit:%d", v.ID), Date: normDate(v.Date), Path: fmt.Sprintf("/places/%d", v.PlaceID),
			PlaceID: v.PlaceID, Place: strings.TrimSpace(firstOf(v.PlaceName, p.Name)), Kind: firstOf(v.PlaceKind, p.Kind),
			City: strings.TrimSpace(firstOf(v.City, p.City)), Country: strings.TrimSpace(p.Country), Minutes: v.Minutes, Spent: v.Spent,
			Currency: strings.ToUpper(firstOf(v.Currency, p.Currency)), Planned: v.Planned, Trip: strings.TrimSpace(v.TripName), UpdatedAt: v.UpdatedAt}
		if v.MoneyTxID != nil {
			row.MoneyTxID = *v.MoneyTxID
		}
		vt.Rows, vt.IDs = append(vt.Rows, row), append(vt.IDs, row.RecordID)
		b.span(row.Date)
	}
	b.Extra = []Table{vt, pt}
	b.Records = len(vt.Rows)
	return b, w.Bytes, nil
}

// ---- Weather ----

// WeatherDay is one day of the weather diary at one of the person's places.
type WeatherDay struct {
	App        string   `json:"app"`
	RecordID   string   `json:"record_id"` // "day:1:2026-11-30"
	Date       string   `json:"date"`
	Path       string   `json:"path"`
	LocationID int64    `json:"location_id"`
	Location   string   `json:"location"`
	Home       bool     `json:"home"`
	Code       int64    `json:"code"` // WMO weather code
	TMin       *float64 `json:"t_min"`
	TMax       *float64 `json:"t_max"`
	Precip     *float64 `json:"precip"`
	Snow       *float64 `json:"snow"`
	Wind       *float64 `json:"wind"`
	SunshineH  *float64 `json:"sunshine_h"`
	UpdatedAt  string   `json:"updated_at"`
}

// Weather reads GET /api/v1/export.json of Pocket Weather
// ({"app":"pocket-weather","locations":[…],"days":[…],"warnings":[…]}). The
// person's diary notes, pollen, warnings and what they did with the advice
// are walked past unread.
type Weather struct{}

func (Weather) App() string  { return "weather" }
func (Weather) Name() string { return "Pocket Weather" }

// WeatherSchemas are the export contract versions this adapter reads.
var WeatherSchemas = map[string]bool{"1": true}

func (Weather) Read(r io.Reader, max int64, insp *Inspector) (*Batch, int64, error) {
	b := &Batch{App: "weather", Schema: "weather/1"}
	var app, schema string
	type location struct {
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		IsHome bool   `json:"is_home"`
	}
	type day struct {
		LocationID int64    `json:"location_id"`
		Date       string   `json:"date"`
		Code       int64    `json:"code"`
		TMin       *float64 `json:"t_min"`
		TMax       *float64 `json:"t_max"`
		Precip     *float64 `json:"precip"`
		Snow       *float64 `json:"snow"`
		Wind       *float64 `json:"wind"`
		SunshineH  *float64 `json:"sunshine_h"`
		UpdatedAt  string   `json:"updated_at"`
	}
	locs := map[int64]location{}
	var days []day
	str := func(dst *string) Handler {
		return func(raw json.RawMessage) error { _ = json.Unmarshal(raw, dst); return nil }
	}
	w := &Walker{Inspect: insp, Handlers: map[string]Handler{
		"app":            str(&app),
		"version":        str(&b.AppVersion),
		"exported_at":    str(&b.ExportedAt),
		"schema_version": func(raw json.RawMessage) error { schema = strings.Trim(string(raw), `"`); return nil },
		"locations[]": func(raw json.RawMessage) error {
			var l location
			if err := json.Unmarshal(raw, &l); err != nil {
				return fmt.Errorf("a place: %w", err)
			}
			locs[l.ID] = l
			return nil
		},
		"days[]": func(raw json.RawMessage) error {
			var d day
			if err := json.Unmarshal(raw, &d); err != nil {
				return fmt.Errorf("a diary day: %w", err)
			}
			days = append(days, d)
			return nil
		},
	}}
	b.Kept = []string{"app", "version", "exported_at", "schema_version", "locations[]", "locations[].id", "locations[].name", "locations[].is_home", "days[]"}
	for _, f := range []string{"location_id", "date", "code", "t_min", "t_max", "precip", "snow", "wind", "sunshine_h", "updated_at"} {
		b.Kept = append(b.Kept, "days[]."+f)
	}
	if err := w.Walk(r, max); err != nil {
		return nil, w.Bytes, err
	}
	if app != "pocket-weather" {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("not a Pocket Weather export (app %q)", app)}
	}
	if schema == "" {
		schema = "1"
	}
	if !WeatherSchemas[schema] {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("Pocket Weather export contract %s is newer than this Insights knows (it reads %s); update Insights", schema, keys(WeatherSchemas))}
	}
	b.Schema = "weather/" + schema
	dt := Table{Schema: Schemas["weather_days"]}
	sort.Slice(days, func(i, j int) bool {
		if days[i].LocationID != days[j].LocationID {
			return days[i].LocationID < days[j].LocationID
		}
		return days[i].Date < days[j].Date
	})
	for _, d := range days {
		l := locs[d.LocationID]
		row := WeatherDay{App: "weather", RecordID: fmt.Sprintf("day:%d:%s", d.LocationID, normDate(d.Date)), Date: normDate(d.Date), Path: "/diary",
			LocationID: d.LocationID, Location: strings.TrimSpace(l.Name), Home: l.IsHome, Code: d.Code, TMin: d.TMin, TMax: d.TMax,
			Precip: d.Precip, Snow: d.Snow, Wind: d.Wind, SunshineH: d.SunshineH, UpdatedAt: d.UpdatedAt}
		if row.Date == "" {
			b.Dropped++
			continue
		}
		dt.Rows, dt.IDs = append(dt.Rows, row), append(dt.IDs, row.RecordID)
		b.span(row.Date)
	}
	b.Extra = []Table{dt}
	b.Records = len(dt.Rows)
	return b, w.Bytes, nil
}
