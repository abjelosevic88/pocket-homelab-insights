package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- demo mode ----
//
// An invented person, so a new user (or a public demo) can try every view
// without real data: 26 months of Garage, Money, Calendar, Places and Weather
// and six months of Pocket Time and Invoicing. Calendar, Places, Weather,
// Time and Invoicing go through their real adapters (from documents in the
// apps' own export formats). Money also gets the snapshots Insights would
// have held at the end of each of the last 12 months, so the forecast's
// backtest has something to test. Demo sources need no link and are never
// pulled; they never mix with real data: a person who has pulled a real app
// cannot switch the demo on, and switching it off deletes it all.

// demoVersion changes whenever the invented data changes: a box seeded with
// an older demo is cleared and seeded again.
const demoVersion = "3"

func demoKey(uid int64) string { return fmt.Sprintf("demo:version:%d", uid) }

var errRealData = errors.New("this account holds real data from a linked app; demo data would mix with it")

// hasRealData reports whether the person has pulled a real app.
func (s *Server) hasRealData(ctx context.Context, uid int64) bool {
	for _, a := range sourceApps {
		if src, err := s.store.GetSource(ctx, uid, a.slug); err == nil && !src.Demo && (src.SnapshotID != nil || src.State == store.StateComplete) {
			return true
		}
	}
	return false
}

// demoOn reports whether the person is looking at demo data.
func (s *Server) demoOn(ctx context.Context, uid int64) bool {
	for _, a := range sourceApps {
		if src, err := s.store.GetSource(ctx, uid, a.slug); err == nil && src.Demo {
			return true
		}
	}
	return false
}

// seedDemo gives the person the invented data (DEMO_DATA for the owner, or
// the person's own switch).
func (s *Server) seedDemo(ctx context.Context, uid int64) error {
	ctx = context.WithoutCancel(ctx)
	if s.hasRealData(ctx, uid) {
		return errRealData
	}
	if v, _, ok := s.store.CacheGet(ctx, demoKey(uid)); ok && v == demoVersion && s.demoOn(ctx, uid) {
		return nil
	}
	s.clearDemo(ctx, uid)
	u, err := s.store.GetUser(ctx, uid)
	if err != nil {
		return err
	}
	now := time.Now()
	life := demoLife(now)
	t, i, err := demoWorkBatches(now)
	if err != nil {
		return err
	}
	// Money as Insights would have held it at the end of each of the last
	// 12 months, oldest first, then today's
	m0 := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	for k := -11; k <= 0; k++ {
		start := m0.AddDate(0, k, 0)
		at := start.Add(-3 * time.Hour) // the night before the month began
		if err := s.seedOne(ctx, u, life.moneyBefore(start.Format("2006-01-02"))); err != nil {
			return err
		}
		src, err := s.store.GetSource(ctx, uid, "money")
		if err != nil || src.SnapshotID == nil {
			return fmt.Errorf("demo money history: no snapshot")
		}
		if err := s.store.BackdateSnapshot(ctx, uid, *src.SnapshotID, at); err != nil {
			return err
		}
	}
	for _, b := range []*intake.Batch{life.garage, life.money, t, i, life.calendar, life.places, life.weather} {
		if err := s.seedOne(ctx, u, b); err != nil {
			return err
		}
	}
	if err := s.store.CachePut(ctx, demoKey(uid), demoVersion); err != nil {
		return err
	}
	s.log.Info("demo data seeded", "user", uid, "version", demoVersion)
	return nil
}

// clearDemo deletes every demo source of a person (snapshots, inventory,
// derived results); the apps go back to "never pulled".
func (s *Server) clearDemo(ctx context.Context, uid int64) {
	cleared := false
	for _, a := range sourceApps {
		src, err := s.store.GetSource(ctx, uid, a.slug)
		if err != nil || !src.Demo {
			continue
		}
		cleared = true
		l := s.lock(uid, a.slug)
		l.Lock()
		s.bumpEpoch(uid, a.slug)
		fl := s.fileLock(uid, a.slug)
		fl.Lock()
		if _, err := s.store.ForgetApp(ctx, uid, a.slug); err != nil {
			s.log.Error("demo off", "user", uid, "app", a.slug, "err", err)
		}
		_ = s.lake.RemovePerson(uid, a.slug)
		_ = s.store.UnmarkDemo(ctx, uid, a.slug)
		fl.Unlock()
		l.Unlock()
	}
	if cleared {
		s.dropModels(ctx, uid)
		_ = s.store.CachePut(ctx, demoKey(uid), "off")
		s.log.Info("demo data cleared", "user", uid)
	}
}

// GET /demo: whether the demo is on and whether it can be.
// POST /demo {"on": true|false}
func (s *Server) handleDemo(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	if r.Method == http.MethodPost {
		var in struct {
			On bool `json:"on"`
		}
		if err := decode(r, &in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		if in.On {
			if err := s.seedDemo(ctx, u.ID); err != nil {
				if errors.Is(err, errRealData) {
					writeErr(w, http.StatusConflict, "Your account holds real data from a linked app, and demo data would mix with it. Try the demo with another account.")
					return
				}
				s.fail(w, err, "demo")
				return
			}
		} else {
			s.clearDemo(ctx, u.ID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"on": s.demoOn(ctx, u.ID), "can": !s.hasRealData(ctx, u.ID), "version": demoVersion})
}

func (s *Server) seedOne(ctx context.Context, u *store.User, b *intake.Batch) error {
	uid := u.ID
	a, _ := sourceBySlug(b.App)
	if err := s.store.MarkDemo(ctx, uid, b.App); err != nil {
		return err
	}
	if err := b.Check(); err != nil {
		return fmt.Errorf("demo %s: %w", b.App, err)
	}
	id, err := s.store.StartPull(ctx, uid, b.App, "demo")
	if err != nil {
		return err
	}
	p := &store.Pull{ID: id, UserID: uid, App: b.App, Trigger: "demo", Records: b.Records, DateMin: b.DateMin, DateMax: b.DateMax, Schema: b.Schema, Reason: "invented demo data"}
	stage, err := s.lake.Stage(ctx, uid, id, b, "")
	if err != nil {
		return err
	}
	var ferr error
	finish := func(state, reason string) (*store.Pull, error) {
		p.State, p.Reason = state, reason
		_ = s.store.FinishPull(ctx, p)
		ferr = fmt.Errorf("demo %s: %s", b.App, reason)
		return p, nil
	}
	if _, err := s.publish(ctx, u, a, p, b, stage, s.epochOf(uid, b.App), finish); err != nil {
		return err
	}
	return ferr
}

// life is the invented person's apps.
type life struct {
	garage, money, calendar, places, weather *intake.Batch
}

// moneyBefore is Money as it was before a day (its transactions dated earlier).
func (l life) moneyBefore(day string) *intake.Batch {
	m := *l.money
	m.Txs = nil
	m.DateMin, m.DateMax = "", ""
	for _, t := range l.money.Txs {
		if t.Date < day {
			m.Txs = append(m.Txs, t)
			if m.DateMin == "" || t.Date < m.DateMin {
				m.DateMin = t.Date
			}
			if t.Date > m.DateMax {
				m.DateMax = t.Date
			}
		}
	}
	m.Records = len(m.Txs)
	return &m
}

// demoLife invents 26 months of one person (deterministic for a given day).
// Car: two vehicles, fill-ups, services, repairs, a Garage-only service and
// two possible duplicates, a toll abroad left out for its currency. Money:
// salary (with a raise a year ago), freelance income now and then, rent,
// utilities that follow the seasons, a phone and a streaming subscription, a
// yearly home insurance, transfers to savings, groceries, eating out (a third
// of it at places in Pocket Places, sharing the id), and a few things a
// person would call unusual: a city break to Vienna four months ago (on the
// calendar, at places in Vienna, in Vienna's weather), an anniversary dinner
// last month, a new laptop two months ago, and the groceries typed twice
// three weeks ago.
func demoLife(now time.Time) life {
	r := rand.New(rand.NewSource(42))
	g := &intake.Batch{App: "garage", Schema: "garage/1", AppVersion: "demo", ExportedAt: store.Now()}
	m := &intake.Batch{App: "money", Schema: "money/1", AppVersion: "demo", ExportedAt: store.Now(), HomeCurrency: "EUR"}
	m.Categories = []intake.Category{
		{ID: 1, Name: "Groceries", Kind: "expense"}, {ID: 2, Name: "Eating out", Kind: "expense"},
		{ID: 3, Name: "Car", Kind: "expense"}, {ID: 4, Name: "Fuel", Kind: "expense", ParentID: 3}, {ID: 5, Name: "Parking", Kind: "expense", ParentID: 3},
		{ID: 6, Name: "Home", Kind: "expense"}, {ID: 7, Name: "Salary", Kind: "income"}, {ID: 8, Name: "Freelance", Kind: "income"},
		{ID: 9, Name: "Utilities", Kind: "expense", ParentID: 6}, {ID: 10, Name: "Subscriptions", Kind: "expense"}, {ID: 11, Name: "Travel", Kind: "expense"},
		{ID: 12, Name: "Electronics", Kind: "expense"}, {ID: 13, Name: "Insurance", Kind: "expense", ParentID: 6},
	}
	cat := map[int64]string{}
	for _, c := range m.Categories {
		cat[c.ID] = c.Name
	}
	for _, c := range m.Categories {
		if c.ParentID != 0 {
			cat[c.ID] = cat[c.ParentID] + " › " + c.Name
		}
	}
	nextTx := int64(1000)
	txk := func(kind, date string, amount int64, cid int64, payee, desc, source, ext string) int64 {
		nextTx++
		m.Txs = append(m.Txs, intake.Tx{App: "money", RecordID: fmt.Sprintf("tx:%d", nextTx), Date: date, Path: fmt.Sprintf("/transactions/%d", nextTx),
			Kind: kind, Amount: amount, Currency: "EUR", AmountHome: amount, CategoryID: cid, Category: cat[cid], Payee: payee, Description: desc,
			Source: source, ExternalID: ext})
		return nextTx
	}
	tx := func(date string, amount int64, cid int64, payee, desc, source, ext string) int64 {
		return txk("expense", date, amount, cid, payee, desc, source, ext)
	}
	vehicles := []struct {
		id   int64
		name string
	}{{1, "Octavia"}, {2, "Vespa"}}
	nextRec, nextFuel := int64(100), int64(500)
	cost := func(kind string, vid int64, date, title string, amount int64, linked bool, payee string) {
		var id, tab string
		if kind == "fuel" {
			nextFuel++
			id, tab = fmt.Sprintf("fuel:%d", nextFuel), "fuel"
		} else {
			nextRec++
			id, tab = fmt.Sprintf("record:%d", nextRec), "service"
		}
		c := intake.Cost{App: "garage", RecordID: id, Date: date, Path: fmt.Sprintf("/vehicles/%d/%s", vid, tab), Kind: kind, VehicleID: vid,
			Vehicle: vehicles[vid-1].name, Title: title, Amount: amount, Currency: "EUR"}
		if linked {
			cid := int64(3)
			if kind == "fuel" {
				cid = 4
			}
			c.MoneyTxID = tx(date, amount, cid, payee, vehicles[vid-1].name+" "+title, "garage", id)
		}
		g.Costs = append(g.Costs, c)
	}
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	at := func(monthsAgo, d int) string {
		t := now.AddDate(0, -monthsAgo, 0)
		return day(time.Date(t.Year(), t.Month(), d, 12, 0, 0, 0, time.Local))
	}
	start := now.AddDate(0, -26, 0)

	// places: (id, name, kind, city, country)
	type place struct {
		id                        int64
		name, kind, city, country string
	}
	places := []place{
		{1, "Ministry of Ćejf", "cafe", "Sarajevo", "BA"}, {2, "Kibe Mahala", "restaurant", "Sarajevo", "BA"}, {3, "Dveri", "restaurant", "Sarajevo", "BA"},
		{4, "Sarajevska Pivara", "bar", "Sarajevo", "BA"}, {5, "Ćevabdžinica Željo", "restaurant", "Sarajevo", "BA"},
		{6, "Figlmüller", "restaurant", "Vienna", "AT"}, {7, "Café Central", "cafe", "Vienna", "AT"}, {8, "Albertina", "museum", "Vienna", "AT"},
		{9, "Plachutta", "restaurant", "Vienna", "AT"},
	}
	type visit = map[string]any
	var visits []visit
	nextVisit := int64(1)
	visitAt := func(p place, date string, spent int64, txID int64, minutes int, trip string) {
		v := visit{"id": nextVisit, "place_id": p.id, "date": date, "time": "19:30", "planned": false, "rating": 4, "notes": "", "with_whom": "",
			"minutes": minutes, "spent": spent, "currency": "EUR", "money_tx_id": nil, "trip_name": trip, "place_name": p.name, "place_kind": p.kind, "city": p.city}
		if txID != 0 {
			v["money_tx_id"] = txID
		}
		visits = append(visits, v)
		nextVisit++
	}
	restaurants := []place{places[1], places[2], places[4]}

	stations := []string{"OMV", "Shell", "MOL", "Eko"}
	for t := start; t.Before(now); t = t.AddDate(0, 0, 1) {
		d := day(t)
		monthsAgo := int(now.Sub(t).Hours() / 24 / 30.44)
		switch t.Day() {
		case 1:
			salary := int64(295000)
			if monthsAgo < 12 {
				salary = 320000 // a raise a year ago
			}
			txk("income", d, salary, 7, "Employer d.o.o.", "Salary", "", "")
		case 2:
			tx(d, 75000, 6, "Landlord", "Rent", "", "")
		case 3:
			txk("transfer", d, 30000, 0, "Savings", "To savings", "", "")
		case 5:
			tx(d, 2500, 10, "Telekom", "Phone", "subscription", fmt.Sprintf("subscription:1:%s", d))
		case 8:
			tx(d, 1299, 10, "Streamly", "Streaming", "subscription", fmt.Sprintf("subscription:2:%s", d))
		case 15:
			// utilities follow the seasons: heating in winter
			base := 9000.0 + 6000*math.Cos(2*math.Pi*float64(int(t.Month())-1)/12)
			tx(d, int64(base)+int64(r.Intn(1500)), 9, "Elektroprivreda", "Utilities", "", "")
		case 20:
			if r.Intn(3) == 0 {
				txk("income", d, int64(40000+r.Intn(50000)), 8, "Side project client", "Freelance work", "", "")
			}
		}
		// everyday spending
		if r.Intn(3) == 0 {
			tx(d, int64(1500+r.Intn(6000)), 1, "Market", "Groceries", "", "")
		}
		if r.Intn(6) == 0 {
			p := restaurants[r.Intn(len(restaurants))]
			amt := int64(1200 + r.Intn(3500))
			id := tx(d, amt, 2, p.name, "Lunch", "", "")
			if r.Intn(3) == 0 {
				visitAt(p, d, amt, id, 60+r.Intn(60), "")
			}
		}
		if r.Intn(10) == 0 {
			visitAt(places[0], d, int64(400+r.Intn(400)), 0, 45, "") // coffee, cash, not in Money
		}
		// fill-ups: the car every ~9 days, the scooter every ~16
		if r.Intn(9) == 0 {
			cost("fuel", 1, d, "Fill-up", int64(5500+r.Intn(2500)), r.Intn(10) > 0, stations[r.Intn(len(stations))])
		}
		if r.Intn(16) == 0 {
			cost("fuel", 2, d, "Fill-up", int64(900+r.Intn(500)), true, stations[r.Intn(len(stations))])
		}
		if r.Intn(11) == 0 {
			tx(d, int64(200+r.Intn(600)), 5, "City parking", "Parking", "", "")
		}
	}
	// a yearly home insurance (a subscription Money books once a year)
	for _, ago := range []int{23, 11} {
		d := at(ago, 9)
		tx(d, 18600, 13, "Home insurer", "Home insurance", "subscription", "subscription:3:"+d)
	}
	// services and repairs
	cost("service", 1, at(24, 14), "Yearly service", 27500, true, "AutoServis")
	cost("service", 1, at(12, 14), "Yearly service", 28900, true, "AutoServis")
	cost("repair", 1, at(9, 3), "Brake pads, front", 16400, true, "AutoServis")
	cost("expense", 1, at(20, 21), "Registration and insurance", 39800, true, "Insurer")
	cost("expense", 1, at(8, 21), "Registration and insurance", 41250, true, "Insurer")
	cost("service", 2, at(7, 10), "Scooter service", 8900, false, "Moto Centar")
	cost("upgrade", 1, at(5, 18), "Winter tyres", 38000, true, "Tyre shop")
	cost("repair", 1, at(2, 6), "Wiper motor", 8000, true, "AutoServis")
	// possible duplicates with Garage: the same €80 again in Money on the day
	// of the wiper repair, and the scooter service typed into Money by hand
	tx(at(2, 6), 8000, 3, "AutoServis", "Car repair", "", "")
	tx(at(7, 10), 8900, 3, "Moto Centar", "Scooter service", "", "")
	// a toll abroad in another currency with no home amount: left out
	nextTx++
	m.Txs = append(m.Txs, intake.Tx{App: "money", RecordID: fmt.Sprintf("tx:%d", nextTx), Date: at(4, 12), Path: fmt.Sprintf("/transactions/%d", nextTx),
		Kind: "expense", Amount: 120000, Currency: "HUF", CategoryID: 3, Category: "Car", Payee: "Útdíj", Description: "Motorway vignette"})
	cost("service", 1, at(1, 9), "Oil and filters", 13500, true, "AutoServis")

	// the city break: four days in Vienna, four months ago
	trip := now.AddDate(0, -4, 0)
	tripDay := func(i int) string {
		return day(time.Date(trip.Year(), trip.Month(), 12+i, 12, 0, 0, 0, time.Local))
	}
	tx(tripDay(-20), 8900, 11, "ÖBB", "Train to Vienna and back", "", "")
	tx(tripDay(0), 42000, 11, "Hotel Am Stephansplatz", "Hotel, 3 nights", "", "")
	visitAt(places[6], tripDay(0), 1800, tx(tripDay(0), 1800, 2, "Café Central", "Coffee and cake", "", ""), 60, "Vienna")
	visitAt(places[5], tripDay(1), 6400, tx(tripDay(1), 6400, 2, "Figlmüller", "Dinner", "", ""), 90, "Vienna")
	visitAt(places[7], tripDay(2), 3600, tx(tripDay(2), 3600, 11, "Albertina", "Tickets", "", ""), 150, "Vienna")
	visitAt(places[8], tripDay(2), 9800, tx(tripDay(2), 9800, 2, "Plachutta", "Dinner", "", ""), 120, "Vienna")
	// the anniversary dinner, last month
	ann := at(1, 18)
	visitAt(places[2], ann, 18500, tx(ann, 18500, 2, "Dveri", "Anniversary dinner", "", ""), 150, "")
	// the new laptop, two months ago
	laptop := at(2, 22)
	tx(laptop, 134900, 12, "Tehno Shop", "Laptop", "", "")
	// the groceries typed twice, three weeks ago
	dup := day(now.AddDate(0, 0, -21))
	tx(dup, 4730, 1, "Market", "Groceries", "", "")
	tx(dup, 4730, 1, "Market", "Groceries", "", "")

	for i := range g.Costs {
		g.Costs[i].UpdatedAt = store.Now()
	}
	for _, c := range g.Costs {
		if c.Date < g.DateMin || g.DateMin == "" {
			g.DateMin = c.Date
		}
		if c.Date > g.DateMax {
			g.DateMax = c.Date
		}
	}
	for _, t := range m.Txs {
		if t.Date < m.DateMin || m.DateMin == "" {
			m.DateMin = t.Date
		}
		if t.Date > m.DateMax {
			m.DateMax = t.Date
		}
	}
	g.Records, m.Records = len(g.Costs), len(m.Txs)

	// Places, as Pocket Places exports it
	var plist []map[string]any
	for _, p := range places {
		plist = append(plist, map[string]any{"id": p.id, "name": p.name, "kind": p.kind, "city": p.city, "country": p.country, "status": "been",
			"address": "Somewhere 1", "phone": "+387 00 000", "notes": "invented", "currency": "EUR"})
	}
	plist = append(plist, map[string]any{"id": 10, "name": "Mostar old bridge", "kind": "sight", "city": "Mostar", "country": "BA", "status": "want"})
	visits = append(visits, visit{"id": nextVisit, "place_id": 10, "date": day(now.AddDate(0, 0, 10)), "planned": true, "spent": 0, "currency": "EUR",
		"place_name": "Mostar old bridge", "place_kind": "sight", "city": "Mostar"})
	pdoc, _ := json.Marshal(map[string]any{"app": "pocket-places", "version": "demo", "exported_at": store.Now(), "places": plist, "visits": visits, "lists": []any{}, "list_places": []any{}})

	// Weather: the diary at home every day, and Vienna during the trip
	wr := rand.New(rand.NewSource(11))
	var wdays []map[string]any
	diary := func(loc int64, t time.Time, warmer float64) {
		doy := float64(t.YearDay())
		tmax := 12 + 13*math.Sin(2*math.Pi*(doy-110)/365) + warmer + wr.Float64()*6 - 3
		tmin := tmax - 7 - wr.Float64()*3
		precip, snow, code := 0.0, 0.0, 1
		if wr.Intn(10) < 3 {
			precip = math.Round(1+wr.Float64()*14) * 1
			code = 61
			if tmax < 2 {
				snow, code = math.Round(precip/2), 71
			}
		}
		wdays = append(wdays, map[string]any{"location_id": loc, "date": day(t), "code": code, "t_min": math.Round(tmin*10) / 10, "t_max": math.Round(tmax*10) / 10,
			"precip": precip, "snow": snow, "wind": 10 + wr.Intn(20), "gust": 30, "uv": 3, "sunshine_h": 5, "aqi": 30, "pollen": map[string]any{}, "note": ""})
	}
	for t := start; !t.After(now); t = t.AddDate(0, 0, 1) {
		diary(1, t, 0)
	}
	for i := 0; i < 4; i++ {
		tr := time.Date(trip.Year(), trip.Month(), 12+i, 12, 0, 0, 0, time.Local)
		diary(2, tr, 1)
	}
	wdoc, _ := json.Marshal(map[string]any{"app": "pocket-weather", "version": "demo", "exported_at": store.Now(),
		"locations": []any{map[string]any{"id": 1, "name": "Sarajevo", "country": "Bosnia and Herzegovina", "is_home": true, "timezone": "Europe/Sarajevo"},
			map[string]any{"id": 2, "name": "Vienna", "country": "Austria", "is_home": false}},
		"days": wdays, "warnings": []any{}, "advice_marks": []any{}})

	// Calendar, as Pocket Calendar exports it (iCalendar)
	ics := func(t time.Time) string { return t.Format("20060102T150405") }
	dt := func(t time.Time) string { return t.Format("20060102") }
	var cal strings.Builder
	cal.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Pocket Homelab//Pocket Calendar//EN\r\nX-WR-CALNAME:Demo\r\n")
	ev := func(uid, summary, calName string, lines ...string) {
		cal.WriteString("BEGIN:VEVENT\r\nUID:" + uid + "@demo\r\nDTSTAMP:20260101T000000Z\r\nSUMMARY:" + summary + "\r\nX-WR-CALNAME:" + calName + "\r\n")
		for _, l := range lines {
			cal.WriteString(l + "\r\n")
		}
		cal.WriteString("BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT10M\r\nDESCRIPTION:" + summary + "\r\nEND:VALARM\r\nEND:VEVENT\r\n")
	}
	s0 := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.Local)
	for s0.Weekday() != time.Monday {
		s0 = s0.AddDate(0, 0, 1)
	}
	ev("standup", "Standup", "Work", "DTSTART;TZID=Europe/Sarajevo:"+ics(s0.Add(9*time.Hour+15*time.Minute)), "DTEND;TZID=Europe/Sarajevo:"+ics(s0.Add(9*time.Hour+30*time.Minute)),
		"RRULE:FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR", "DESCRIPTION:Daily sync, private notes")
	ev("gym", "Gym", "Personal", "DTSTART;TZID=Europe/Sarajevo:"+ics(s0.Add(18*time.Hour+30*time.Minute)), "DTEND;TZID=Europe/Sarajevo:"+ics(s0.Add(19*time.Hour+45*time.Minute)),
		"RRULE:FREQ=WEEKLY;BYDAY=MO,WE,FR")
	ev("bookclub", "Book club", "Personal", "DTSTART;TZID=Europe/Sarajevo:"+ics(s0.Add(19*time.Hour)), "DTEND;TZID=Europe/Sarajevo:"+ics(s0.Add(21*time.Hour)),
		"RRULE:FREQ=MONTHLY;BYDAY=2TH", "LOCATION:Library café")
	tripStart := time.Date(trip.Year(), trip.Month(), 12, 0, 0, 0, 0, time.Local)
	ev("vienna", "Vienna city break", "Personal", "DTSTART;VALUE=DATE:"+dt(tripStart), "DTEND;VALUE=DATE:"+dt(tripStart.AddDate(0, 0, 4)), "LOCATION:Vienna")
	annT, _ := time.ParseInLocation("2006-01-02", ann, time.Local)
	ev("anniversary", "Anniversary", "Personal", "DTSTART;VALUE=DATE:"+dt(annT), "DTEND;VALUE=DATE:"+dt(annT.AddDate(0, 0, 1)))
	ev("anniversary-dinner", "Dinner at Dveri", "Personal", "DTSTART;TZID=Europe/Sarajevo:"+ics(annT.Add(19*time.Hour+30*time.Minute)), "DTEND;TZID=Europe/Sarajevo:"+ics(annT.Add(22*time.Hour)), "LOCATION:Dveri")
	lapT, _ := time.ParseInLocation("2006-01-02", laptop, time.Local)
	ev("laptop", "Old laptop died: buy a new one", "Personal", "DTSTART;TZID=Europe/Sarajevo:"+ics(lapT.Add(11*time.Hour)), "DTEND;TZID=Europe/Sarajevo:"+ics(lapT.Add(12*time.Hour)))
	for i, c := range g.Costs {
		if c.Kind == "service" || c.Kind == "repair" {
			ct, _ := time.ParseInLocation("2006-01-02", c.Date, time.Local)
			ev(fmt.Sprintf("garage-%d", i), c.Vehicle+": "+c.Title, "Personal", "DTSTART;TZID=Europe/Sarajevo:"+ics(ct.Add(8*time.Hour)), "DTEND;TZID=Europe/Sarajevo:"+ics(ct.Add(9*time.Hour)), "LOCATION:AutoServis")
		}
	}
	ev("dentist", "Dentist", "Personal", "DTSTART;TZID=Europe/Sarajevo:"+ics(time.Date(now.Year(), now.Month(), now.Day(), 16, 0, 0, 0, time.Local).AddDate(0, 0, 3)),
		"DTEND;TZID=Europe/Sarajevo:"+ics(time.Date(now.Year(), now.Month(), now.Day(), 16, 45, 0, 0, time.Local).AddDate(0, 0, 3)))
	cal.WriteString("END:VCALENDAR\r\n")

	read := func(a intake.Adapter, doc string) *intake.Batch {
		b, _, err := a.Read(strings.NewReader(doc), 256<<20, nil)
		if err != nil {
			panic(fmt.Sprintf("demo %s: %v", a.App(), err))
		}
		b.AppVersion = "demo"
		return b
	}
	return life{garage: g, money: m, calendar: read(intake.Calendar{}, cal.String()), places: read(intake.Places{}, string(pdoc)), weather: read(intake.Weather{}, string(wdoc))}
}
