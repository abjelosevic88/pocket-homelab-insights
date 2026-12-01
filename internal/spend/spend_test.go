package spend

import (
	"fmt"
	"testing"
	"time"
)

// Every expected number here was worked out on paper first; the working is
// in the comments and in docs/stage-3.md.

var nextID = 100

func tx(date, kind, cat string, amount int64, payee string) Flow {
	nextID++
	a := amount
	return Flow{RecordID: fmt.Sprintf("tx:%d", nextID), Date: date, Month: date[:7], Kind: kind, Path: fmt.Sprintf("/transactions/%d", nextID),
		Category: cat, CategoryTop: cat, Payee: payee, Amount: amount, Currency: "EUR", AmountHome: &a}
}

func TestForecastByHand(t *testing.T) {
	var fl []Flow
	groceries := map[string]int64{"01": 30000, "02": 32000, "03": 28000, "04": 31000, "05": 29000, "06": 90000}
	for _, m := range []string{"01", "02", "03", "04", "05", "06"} {
		fl = append(fl, tx("2026-"+m+"-01", "income", "Salary", 300000, "Employer"))
		fl = append(fl, tx("2026-"+m+"-02", "expense", "Rent", 80000, "Landlord"))
		fl = append(fl, tx("2026-"+m+"-10", "expense", "Groceries", groceries[m], "Market"))
	}
	fl = append(fl, tx("2026-03-15", "expense", "Car", 45000, "Tyre shop"), tx("2026-05-20", "expense", "Car", 6000, "Car wash"))
	ins := tx("2025-08-15", "expense", "Insurance", 24000, "Insurer")
	ins.Subscription = true
	fl = append(fl, ins)
	c := Count(fl, nil, Links{})
	fc := Make(c.Confirmed, "2026-07", Links{Money: "https://money.test"})
	if !fc.Available {
		t.Fatal(fc.Why)
	}
	// Salary median 3000.00. Rent 800.00. Groceries 280,290,300,310,320,900 →
	// (300+310)/2 = 305.00. Car 0,0,0,0,60,450 → 0. Insurance: not in the
	// window → its median is not there; it is a yearly subscription in August.
	want := map[string]int64{"income/Salary": 300000, "expense/Rent": 80000, "expense/Groceries": 30500, "expense/Car": 0}
	for _, cl := range fc.Categories {
		if w, ok := want[cl.Kind+"/"+cl.Category]; !ok || w != cl.Median {
			t.Fatalf("%s/%s median %d (want %d)", cl.Kind, cl.Category, cl.Median, w)
		}
	}
	if fc.Income != 300000 || fc.Expense != 110500 {
		t.Fatalf("income %d expense %d", fc.Income, fc.Expense)
	}
	jul, aug, sep := fc.Months[0], fc.Months[1], fc.Months[2]
	if jul.Net != 189500 || sep.Net != 189500 {
		t.Fatalf("jul %d sep %d", jul.Net, sep.Net)
	}
	// August: + the 240.00 insurance from August 2025
	if aug.Expense != 134500 || aug.Net != 165500 || len(aug.Yearly) != 1 || aug.Yearly[0].URL == "" {
		t.Fatalf("aug %+v", aug)
	}
	// baselines: last month (June) 3000 − (800 + 900) = 1300.00; last year:
	// July 2025 is before the history starts (2025-08-15 → September 2025)
	if jul.LastMonth == nil || jul.LastMonth.Net != 130000 || jul.LastYear != nil {
		t.Fatalf("baselines %+v %+v", jul.LastMonth, jul.LastYear)
	}
	// too little history
	if fc := Make(c.Confirmed, "2025-11", Links{}); fc.Available {
		t.Fatal("forecast from two months")
	}
}

func TestBacktestOnlyUsesSnapshotsThatExisted(t *testing.T) {
	var all []Flow
	for _, m := range []string{"01", "02", "03", "04", "05", "06", "07", "08"} {
		all = append(all, tx("2026-"+m+"-01", "income", "Salary", 300000, "Employer"), tx("2026-"+m+"-05", "expense", "Rent", 80000, "Landlord"))
	}
	// a bonus in July, typed into Money only on 20 July
	all = append(all, tx("2026-07-03", "income", "Salary", 100000, "Bonus"))
	upTo := func(day string, skipBonus bool) []Flow {
		var out []Flow
		for _, f := range all {
			if f.Date < day && !(skipBonus && f.Payee == "Bonus") {
				out = append(out, f)
			}
		}
		return out
	}
	at := func(s string) time.Time { v, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local); return v }
	snaps := []Snapshot{
		{ID: 1, PublishedAt: at("2026-06-30 02:00"), Confirmed: upTo("2026-06-30", true)},
		{ID: 2, PublishedAt: at("2026-07-31 02:00"), Confirmed: upTo("2026-07-31", false)},
	}
	bt := Test(all, snaps, at("2026-08-20 12:00"), Links{})
	if !bt.Available || len(bt.Rows) != 1 {
		t.Fatalf("%+v", bt)
	}
	// July (from snapshot 1, which had Jan–Jun): forecast 3000 − 800 = 2200;
	// actual 3000 + 1000 − 800 = 3200; error 1000. Last month (June) 2200 →
	// error 1000. August is not over: not tested.
	r := bt.Rows[0]
	if r.Month != "2026-07" || r.Snapshot != 1 || r.Forecast.Net != 220000 || r.Actual.Net != 320000 || r.ErrForecast != 100000 || *r.ErrLast != 100000 {
		t.Fatalf("%+v", r)
	}
	// no snapshot before the first month: not available, with the date it will be
	bt = Test(all, []Snapshot{{ID: 3, PublishedAt: at("2026-12-01 10:00"), Confirmed: all}}, at("2026-12-01 12:00"), Links{})
	if bt.Available || bt.FirstOn != "2027-02-01" {
		t.Fatalf("%+v", bt)
	}
}

func TestDuplicatesWaitBesideTheTotal(t *testing.T) {
	a := tx("2026-11-10", "expense", "Groceries", 2000, "Bistro")
	b := tx("2026-11-10", "expense", "Groceries", 2000, "Bistro")
	c := Count([]Flow{a, b}, nil, Links{})
	if len(c.Confirmed) != 1 || len(c.Pending) != 1 || c.Pending[0].Second.Key != "money:"+b.RecordID {
		t.Fatalf("%+v", c)
	}
	key := c.Pending[0].Key
	if c := Count([]Flow{a, b}, map[string]string{key: "separate"}, Links{}); len(c.Confirmed) != 2 || len(c.Pending) != 0 {
		t.Fatal("separate")
	}
	if c := Count([]Flow{a, b}, map[string]string{key: "same"}, Links{}); len(c.Confirmed) != 1 || len(c.Decided) != 1 {
		t.Fatal("same")
	}
}

func TestUnusualByHand(t *testing.T) {
	var fl []Flow
	eat := []int64{2000, 2200, 2500, 1800, 3000, 2400, 2100, 2600, 1900, 2300} // Jan..Oct
	for i, v := range eat {
		m := fmt.Sprintf("2026-%02d", i+1)
		fl = append(fl, tx(m+"-12", "expense", "Eating out", v, "Bistro "+m), tx(m+"-01", "expense", "Home", 80000, "Landlord"))
	}
	fl = append(fl, tx("2026-11-01", "expense", "Home", 80000, "Landlord"))
	fl = append(fl, tx("2026-11-03", "expense", "Eating out", 4500, "Pizzeria"))
	dinner := tx("2026-11-14", "expense", "Eating out", 12000, "Kibe Mahala")
	dinner.Place, dinner.City, dinner.VisitPath = "Kibe Mahala", "Sarajevo", "/places/3"
	fl = append(fl, dinner)
	g1, g2 := tx("2026-11-10", "expense", "Groceries", 2000, "Market"), tx("2026-11-10", "expense", "Groceries", 2000, "Market")
	fl = append(fl, g1, g2)
	fl = append(fl, tx("2026-11-20", "expense", "Electronics", 150000, "Laptop shop"))
	huf := tx("2026-11-21", "expense", "Travel", 120000, "Útdíj")
	huf.Currency, huf.AmountHome, huf.LeftOut = "HUF", nil, "in HUF with no amount in EUR"
	fl = append(fl, huf)
	c := Count(fl, nil, Links{})
	t3, t8, mm := 3.0, 8.0, 12.0
	days := map[string]DayContext{"2026-11-14": {Date: "2026-11-14", AllDay: "Anniversary", WeatherAt: "Sarajevo", TMin: &t3, TMax: &t8, Precip: &mm}}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	u := Find(c, "2026-11-01", "2026-11-30", days, now, Links{Money: "https://money.test", Places: "https://places.test"})

	// spent: 800 + 45 + 120 + 20 (one grocery; the other waits) + 1500 = 2485.00
	if u.Spent != 248500 || u.Count != 5 || u.Unresolved != 2000 || len(u.Pending) != 1 || len(u.LeftOut) != 1 {
		t.Fatalf("spent %d count %d unresolved %d pending %d left %d", u.Spent, u.Count, u.Unresolved, len(u.Pending), len(u.LeftOut))
	}
	// floor: monthly spending May–Oct 830, 824, 821, 826, 819, 823 →
	// (823 + 824)/2 = 823.50 → 5 % = 41.17
	if u.Floor != 4117 {
		t.Fatalf("floor %d", u.Floor)
	}
	if len(u.Items) != 2 {
		t.Fatalf("items %+v", u.Items)
	}
	laptop, din := u.Items[0], u.Items[1]
	// laptop: Electronics has no history → rare. 24 expenses in the year
	// before; the 90th percentile by nearest rank is the 22nd smallest of
	// them = 800.00 (13 below 800, then 11 rents)
	if laptop.Rule != "rare" || laptop.Threshold != 80000 || laptop.Excess != 70000 {
		t.Fatalf("laptop %+v", laptop)
	}
	// dinner: 10 eating-out expenses before it (the 45.00 one is 3 November,
	// also before: 11). Median of 18,19,20,21,22,23,24,25,26,30,45 = 23.00;
	// distances 5,4,3,2,1,0,1,2,3,7,22 → MAD 3.00; m/4 = 5.75 → spread 5.75;
	// threshold 23.00 + 4 × 5.75 = 46.00; excess 74.00
	if din.Rule != "category" || din.History != 11 || din.Median != 2300 || din.Spread != 575 || din.Threshold != 4600 || din.Excess != 7400 {
		t.Fatalf("dinner %+v", din)
	}
	if din.PlaceURL != "https://places.test/places/3" || din.Context == nil || len(din.Signals) != 3 {
		t.Fatalf("context %+v %v", din.Context, din.Signals)
	}
	// the 45.00 pizza: history 10 (Jan–Oct), median 22.50, MAD 2.50,
	// m/4 = 5.63 → threshold 22.50 + 22.52 = 45.02 → not unusual
	for _, it := range u.Items {
		if it.Payee() == "Pizzeria" {
			t.Fatal("the pizza is not unusual")
		}
	}
	// months: Eating out in November 165.00 vs the median of May–Oct
	// (30,24,21,26,19,23 → 23.50); Electronics 1500 vs 0
	if len(u.Months) != 2 || u.Months[0].Category != "Electronics" || u.Months[1].Category != "Eating out" || u.Months[1].Total != 16500 || u.Months[1].Median != 2350 {
		t.Fatalf("months %+v", u.Months)
	}
}

// Payee is the title of an item's line (for the test).
func (it Item) Payee() string { return it.Title }

// A regular payment (rent among small bills) is not unusual; an expense too
// early in the history is not judged at all.
func TestUnusualRegularAndTooEarly(t *testing.T) {
	var fl []Flow
	// history from 1 March: small bills every month, rent 700.00 every month
	for i, m := range []string{"03", "04", "05", "06", "07"} {
		for _, d := range []string{"05", "12", "19", "26"} {
			fl = append(fl, tx("2026-"+m+"-"+d, "expense", "Bills", int64(2000+100*i), "Utility "+d))
		}
		fl = append(fl, tx("2026-"+m+"-01", "expense", "Bills", 70000, "Kirija"))
	}
	// in July (4 complete months before it: March–June): rent again, and a
	// 700.00 one-off to someone new, also in Bills
	odd := tx("2026-07-20", "expense", "Bills", 70000, "Plumber")
	fl = append(fl, odd)
	// April: only one complete month before it (March) → not judged
	early := tx("2026-04-20", "expense", "Bills", 90000, "Roof")
	fl = append(fl, early)
	c := Count(fl, nil, Links{})
	u := Find(c, "2026-04-01", "2026-07-31", nil, time.Date(2026, 8, 1, 0, 0, 0, 0, time.Local), Links{})
	got := map[string]Item{}
	for _, it := range u.Items {
		got[it.Title] = it
	}
	// July's rent: Kirija paid 700.00 in March–June → regular, not flagged.
	// The plumber: Bills in the year before = 19 utilities (4 × 20.00, 21.00,
	// 22.00, 23.00 and 3 × 24.00), 5 rents and the roof: 25 values, median
	// (13th) 23.00; distances 0 ×4, 1.00 ×7, 2.00 ×4, 3.00 ×4, … → MAD 2.00;
	// m/4 = 5.75 → threshold 23.00 + 23.00 = 46.00 → unusual.
	if _, ok := got["Kirija"]; ok {
		t.Fatal("the rent is regular")
	}
	if p, ok := got["Plumber"]; !ok || p.Threshold != 4600 || p.Median != 2300 {
		t.Fatalf("plumber %+v", p)
	}
	if _, ok := got["Roof"]; ok {
		t.Fatal("April is too early to judge")
	}
	// judged: June and July (3+ complete months before: from March, which
	// starts on the 1st). Regular: each month the rent and the 4 utilities
	// within 10 % of two earlier ones (2300 vs 2100, 2200; 2400 vs 2200,
	// 2300) = 5 + 5. Too early: April's 4 utilities, rent and the roof (6),
	// May's 5 (only March and April before it) = 11.
	if u.Regular != 10 || u.TooEarly != 11 {
		t.Fatalf("regular %d too early %d", u.Regular, u.TooEarly)
	}
}
