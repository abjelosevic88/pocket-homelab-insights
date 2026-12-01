package server

import (
	"context"
	"fmt"
	"math/rand"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// seedDemo gives the owner an invented Garage and Money (DEMO_DATA), so the
// views can be tried without real data. The demo sources need no link and
// are never pulled. They cover every case the car-cost view knows: costs
// booked in both apps (shared id), Garage-only and Money-only costs, two
// possible duplicates waiting for review, and a payment abroad that is left
// out for its currency.
func (s *Server) seedDemo(ctx context.Context, uid int64) error {
	ctx = context.WithoutCancel(ctx)
	for _, a := range sourceApps {
		if src, err := s.store.GetSource(ctx, uid, a.slug); err == nil && src.State != store.StateNever && !src.Demo {
			return nil // real data: no demo
		}
	}
	u, err := s.store.GetUser(ctx, uid)
	if err != nil {
		return err
	}
	now := time.Now()
	g, m := demoBatches(now)
	t, i, err := demoWorkBatches(now)
	if err != nil {
		return err
	}
	// one key per set, so a box seeded before Time and Invoicing came gets them too
	sets := []struct {
		key     string
		batches []*intake.Batch
	}{
		{fmt.Sprintf("demo:seeded:%d", uid), []*intake.Batch{g, m}},
		{fmt.Sprintf("demo:seeded:work:%d", uid), []*intake.Batch{t, i}},
	}
	for _, set := range sets {
		if _, _, done := s.store.CacheGet(ctx, set.key); done {
			continue
		}
		for _, b := range set.batches {
			if err := s.seedOne(ctx, u, b); err != nil {
				return err
			}
		}
		if err := s.store.CachePut(ctx, set.key, "1"); err != nil {
			return err
		}
	}
	s.log.Info("demo data seeded", "user", uid)
	return nil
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

// demoBatches invents 14 months of one person's car life (deterministic).
func demoBatches(now time.Time) (*intake.Batch, *intake.Batch) {
	r := rand.New(rand.NewSource(42))
	g := &intake.Batch{App: "garage", Schema: "garage/1", AppVersion: "demo", ExportedAt: store.Now()}
	m := &intake.Batch{App: "money", Schema: "money/1", AppVersion: "demo", ExportedAt: store.Now(), HomeCurrency: "EUR"}
	m.Categories = []intake.Category{
		{ID: 1, Name: "Groceries", Kind: "expense"}, {ID: 2, Name: "Eating out", Kind: "expense"},
		{ID: 3, Name: "Car", Kind: "expense"}, {ID: 4, Name: "Fuel", Kind: "expense", ParentID: 3}, {ID: 5, Name: "Parking", Kind: "expense", ParentID: 3},
		{ID: 6, Name: "Home", Kind: "expense"}, {ID: 7, Name: "Salary", Kind: "income"},
	}
	cat := map[int64]string{}
	for _, c := range m.Categories {
		cat[c.ID] = c.Name
		if c.ParentID == 3 {
			cat[c.ID] = "Car › " + c.Name
		}
	}
	nextTx := int64(1000)
	tx := func(date string, amount int64, cid int64, payee, desc, source, ext string) int64 {
		nextTx++
		m.Txs = append(m.Txs, intake.Tx{App: "money", RecordID: fmt.Sprintf("tx:%d", nextTx), Date: date, Path: fmt.Sprintf("/transactions/%d", nextTx),
			Kind: "expense", Amount: amount, Currency: "EUR", AmountHome: amount, CategoryID: cid, Category: cat[cid], Payee: payee, Description: desc,
			Source: source, ExternalID: ext})
		return nextTx
	}
	vehicles := []struct {
		id   int64
		name string
	}{{1, "Octavia"}, {2, "Vespa"}}
	nextRec, nextFuel := int64(100), int64(500)
	cost := func(kind string, vid int64, date, title string, amount int64, linked bool, payee string) {
		var id string
		var tab string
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
	start := now.AddDate(0, -14, 0)
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	stations := []string{"OMV", "Shell", "MOL", "Eko"}
	for t := start; t.Before(now); t = t.AddDate(0, 0, 1) {
		d := day(t)
		// everyday spending (not car)
		if r.Intn(3) == 0 {
			tx(d, int64(1500+r.Intn(6000)), 1, "Market", "Groceries", "", "")
		}
		if r.Intn(6) == 0 {
			tx(d, int64(1200+r.Intn(3500)), 2, "Bistro", "Lunch", "", "")
		}
		// fill-ups: the car every ~9 days, the scooter every ~16
		if r.Intn(9) == 0 {
			cost("fuel", 1, d, "Fill-up", int64(5500+r.Intn(2500)), r.Intn(10) > 0, stations[r.Intn(len(stations))])
		}
		if r.Intn(16) == 0 {
			cost("fuel", 2, d, "Fill-up", int64(900+r.Intn(500)), true, stations[r.Intn(len(stations))])
		}
		// parking and the car wash: only in Money
		if r.Intn(11) == 0 {
			tx(d, int64(200+r.Intn(600)), 5, "City parking", "Parking", "", "")
		}
	}
	// services and repairs
	at := func(monthsAgo, d int) string {
		t := now.AddDate(0, -monthsAgo, 0)
		return day(time.Date(t.Year(), t.Month(), d, 12, 0, 0, 0, time.Local))
	}
	cost("service", 1, at(12, 14), "Yearly service", 28900, true, "AutoServis")
	cost("repair", 1, at(9, 3), "Brake pads, front", 16400, true, "AutoServis")
	cost("expense", 1, at(8, 21), "Registration and insurance", 41250, true, "Insurer")
	cost("service", 2, at(7, 10), "Scooter service", 8900, false, "Moto Centar")
	cost("upgrade", 1, at(5, 18), "Winter tyres", 38000, true, "Tyre shop")
	cost("repair", 1, at(2, 6), "Wiper motor", 8000, true, "AutoServis")
	// a possible duplicate: the same €80 again in Money on the day of the
	// wiper repair, not linked (paid twice, or entered twice?)
	tx(at(2, 6), 8000, 3, "AutoServis", "Car repair", "", "")
	// another: the scooter service was paid by card and typed into Money
	tx(at(7, 10), 8900, 3, "Moto Centar", "Scooter service", "", "")
	// a toll abroad in another currency with no home amount: left out
	nextTx++
	m.Txs = append(m.Txs, intake.Tx{App: "money", RecordID: fmt.Sprintf("tx:%d", nextTx), Date: at(4, 12), Path: fmt.Sprintf("/transactions/%d", nextTx),
		Kind: "expense", Amount: 120000, Currency: "HUF", CategoryID: 3, Category: "Car", Payee: "Útdíj", Description: "Motorway vignette"})
	cost("service", 1, at(1, 9), "Oil and filters", 13500, true, "AutoServis")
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
	return g, m
}
