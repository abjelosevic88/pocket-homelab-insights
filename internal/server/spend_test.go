package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The first analyses end to end, through the fake Core: Money with eight
// months of history, Calendar, Places and Weather as context. Worked out by
// hand (m = this month):
//
//	every month m-8 … m-1: salary 3000.00 (1st), rent 800.00 (2nd),
//	groceries 300.00 (10th); eating out 25.00 (15th) in m-8 … m-2
//	m-1: a 250.00 dinner on the 14th, paid at a Places visit (shared id),
//	on an all-day "Anniversary", 12 mm of rain at home; and the groceries
//	typed twice (a possible duplicate)
//
//	forecast for m: salary 3000 − rent 800 − groceries 300 − eating 25 = 1875.00
//	backtest of m-1, from the snapshot held before m-1 began (m-8 … m-2):
//	  forecast 1875.00; actual 3000 − 800 − 300 − 250 = 1650.00 → error 225.00;
//	  last month (m-2) 1875.00 → error 225.00
//	the dinner: eating out in the year before = 7 × 25.00 → median 25.00,
//	spread max(0, 6.25) = 6.25 → threshold 50.00 → unusual, excess 200.00
func TestFirstAnalyses(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	u := h.person(ana)
	for _, app := range []string{"money", "calendar", "places", "weather"} {
		h.core.set(ana, app, true)
	}
	now := time.Now()
	m := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	month := func(k int) time.Time { return m.AddDate(0, k, 0) }
	day := func(k, d int) string { return month(k).AddDate(0, 0, d-1).Format("2006-01-02") }

	type txr struct {
		id           int
		kind, date   string
		amount, cat  int
		payee, src   string
		upToSnapshot bool
	}
	var txs []txr
	id := 0
	add := func(kind, date string, amount, cat int, payee string) {
		id++
		txs = append(txs, txr{id: id, kind: kind, date: date, amount: amount, cat: cat, payee: payee})
	}
	for k := -8; k <= -1; k++ {
		add("income", day(k, 1), 300000, 7, "Employer")
		add("expense", day(k, 2), 80000, 6, "Landlord")
		add("expense", day(k, 10), 30000, 1, "Market")
		if k <= -2 {
			add("expense", day(k, 15), 2500, 2, "Bistro")
		}
	}
	add("expense", day(-1, 10), 30000, 1, "Market") // typed twice
	add("expense", day(-1, 14), 25000, 2, "Kibe Mahala")
	dinner := id
	add("transfer", day(-1, 20), 50000, 0, "Savings")
	moneyDoc := func(before string) string {
		var list []map[string]any
		for _, x := range txs {
			if before != "" && x.date >= before {
				continue
			}
			tx := map[string]any{"id": x.id, "kind": x.kind, "date": x.date, "amount": x.amount, "amount_home": x.amount, "currency": "EUR", "payee": x.payee}
			if x.cat != 0 {
				tx["category_id"] = x.cat
			}
			list = append(list, tx)
		}
		doc := map[string]any{"app": "pocket-money", "home_currency": "EUR", "transactions": list, "categories": []any{
			map[string]any{"id": 1, "name": "Groceries", "kind": "expense"}, map[string]any{"id": 2, "name": "Eating out", "kind": "expense"},
			map[string]any{"id": 6, "name": "Home", "kind": "expense"}, map[string]any{"id": 7, "name": "Salary", "kind": "income"}}}
		b, _ := json.Marshal(doc)
		return string(b)
	}
	h.apps.raw["places"][ana] = fmt.Sprintf(`{"app":"pocket-places","places":[{"id":3,"name":"Kibe Mahala","kind":"restaurant","city":"Sarajevo","country":"BA"}],
		"visits":[{"id":9,"place_id":3,"date":%q,"spent":25000,"currency":"EUR","money_tx_id":%d,"with_whom":"Ana","notes":"lovely","place_name":"Kibe Mahala","city":"Sarajevo"}]}`, day(-1, 14), dinner)
	h.apps.raw["weather"][ana] = fmt.Sprintf(`{"app":"pocket-weather","locations":[{"id":1,"name":"Sarajevo","is_home":true}],
		"days":[{"location_id":1,"date":%q,"code":63,"t_min":3,"t_max":8,"precip":12,"snow":0,"note":"wet"}]}`, day(-1, 14))
	d14 := strings.ReplaceAll(day(-1, 14), "-", "")
	d15 := strings.ReplaceAll(day(-1, 15), "-", "")
	h.apps.raw["calendar"][ana] = "BEGIN:VCALENDAR\r\nPRODID:-//Pocket Homelab//Pocket Calendar//EN\r\nBEGIN:VEVENT\r\nUID:ann\r\nSUMMARY:Anniversary\r\nDESCRIPTION:private\r\nDTSTART;VALUE=DATE:" + d14 + "\r\nDTEND;VALUE=DATE:" + d15 + "\r\nX-WR-CALNAME:Personal\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

	// 1. the snapshot Insights held before m-1 began
	h.apps.raw["money"][ana] = moneyDoc(day(-1, 1))
	if p := h.pull(ana, "money"); p.State != "complete" {
		t.Fatalf("money pull: %s %s", p.State, p.Reason)
	}
	old := month(-1).Add(-time.Hour)
	if _, err := h.st.DB.ExecContext(ctx, `UPDATE snapshots SET day = ?, published_at = ? WHERE user_id = ? AND app = 'money'`,
		old.Format("2006-01-02"), old.UTC().Format(time.RFC3339Nano), u.ID); err != nil {
		t.Fatal(err)
	}
	// 2. today's data
	h.apps.raw["money"][ana] = moneyDoc("")
	for _, app := range []string{"money", "calendar", "places", "weather"} {
		if p := h.pull(ana, app); p.State != "complete" {
			t.Fatalf("%s pull: %s %s", app, p.State, p.Reason)
		}
	}

	code, out := h.do(ana, "GET", "/api/v1/views/cash-flow", nil)
	if code != 200 {
		t.Fatalf("cash flow %d %v", code, out)
	}
	v := viewOf(t, out)
	fc := v["forecast"].(map[string]any)
	if fc["available"] != true || num(fc["months"].([]any)[0].(map[string]any)["net"]) != 187500 {
		t.Fatalf("forecast %v", fc)
	}
	bt := v["backtest"].(map[string]any)
	rows := bt["rows"].([]any)
	if bt["available"] != true || len(rows) != 1 {
		t.Fatalf("backtest %v", bt)
	}
	r := rows[0].(map[string]any)
	if r["month"] != month(-1).Format("2006-01") || num(r["forecast"].(map[string]any)["net"]) != 187500 || num(r["actual"].(map[string]any)["net"]) != 165000 ||
		num(r["err_forecast"]) != 22500 || num(r["err_last_month"]) != 22500 {
		t.Fatalf("backtest row %v", r)
	}
	pend := v["pending"].([]any)
	if len(pend) != 1 || num(v["transfers"]) != 1 {
		t.Fatalf("pending %v transfers %v", pend, v["transfers"])
	}

	from, to := day(-1, 1), month(0).AddDate(0, 0, -1).Format("2006-01-02")
	code, out = h.do(ana, "GET", "/api/v1/views/spending?from="+from+"&to="+to, nil)
	if code != 200 {
		t.Fatalf("spending %d %v", code, out)
	}
	sv := viewOf(t, out)
	items := sv["items"].([]any)
	if len(items) != 1 || num(sv["unresolved"]) != 30000 {
		t.Fatalf("items %v unresolved %v", items, sv["unresolved"])
	}
	it := items[0].(map[string]any)
	sig := fmt.Sprint(it["signals"])
	if num(it["threshold"]) != 5000 || num(it["excess"]) != 20000 || !strings.Contains(sig, "Kibe Mahala") || !strings.Contains(sig, "Anniversary") || !strings.Contains(sig, "12 mm rain") {
		t.Fatalf("item %v", it)
	}
	if !strings.HasPrefix(fmt.Sprint(it["place_url"]), "https://places.test/places/3") || !strings.HasSuffix(fmt.Sprint(it["day_url"]), "/day/"+day(-1, 14)) {
		t.Fatalf("links %v %v", it["place_url"], it["day_url"])
	}

	// the review: separate → both groceries count, nothing waits
	pair := pend[0].(map[string]any)["key"].(string)
	if code, out := h.do(ana, "PUT", "/api/v1/views/spending/review", map[string]any{"pair": pair, "outcome": "separate"}); code != 200 {
		t.Fatalf("review %d %v", code, out)
	}
	_, out = h.do(ana, "GET", "/api/v1/views/spending?from="+from+"&to="+to, nil)
	if sv := viewOf(t, out); num(sv["unresolved"]) != 0 || len(sv["pending"].([]any)) != 0 {
		t.Fatalf("after review %v", sv["pending"])
	}

	// ready-made views: Money in m-1 after the review (both groceries count):
	// spent 800 + 300 + 300 + 250 = 1650.00, income 3000.00, the transfer left out
	code, out = h.do(ana, "GET", "/api/v1/views/app/money?from="+from+"&to="+to, nil)
	mv := viewOf(t, out)
	parts := mv["parts"].(map[string]any)
	if code != 200 || num(parts["confirmed"].(map[string]any)["value"]) != 165000 || num(mv["income"]) != 300000 || num(parts["left_out"].(map[string]any)["count"]) != 1 {
		t.Fatalf("money view %v income %v", parts, mv["income"])
	}
	_, out = h.do(ana, "GET", "/api/v1/views/app/weather", nil)
	if wv := viewOf(t, out); !strings.Contains(fmt.Sprint(wv["stats"]), "label:Days with rain value:1") {
		t.Fatalf("weather stats %v", wv["stats"])
	}
	_, out = h.do(ana, "GET", "/api/v1/views", nil)
	if len(out["apps"].([]any)) != len(sourceApps) || len(out["combined"].([]any)) == 0 {
		t.Fatalf("views %v", out)
	}

	// export cost: measured on every pull of real (here: fake) data
	_, out = h.do(ana, "GET", "/api/v1/export-cost", nil)
	for _, c := range out["apps"].([]any) {
		c := c.(map[string]any)
		switch c["app"] {
		case "money":
			if num(c["pulls"]) != 2 || num(c["bytes"]) == 0 || num(c["stored_bytes"]) == 0 || c["verdict"] != "fine" {
				t.Fatalf("money cost %v", c)
			}
		case "garage":
			if c["verdict"] != "unmeasured" {
				t.Fatalf("garage cost %v", c)
			}
		}
	}

	// Places switched off: its context is gone at once, the view still works
	h.core.set(ana, "places", false)
	_, out = h.do(ana, "GET", "/api/v1/views/spending?from="+from+"&to="+to, nil)
	sv = viewOf(t, out)
	it = sv["items"].([]any)[0].(map[string]any)
	if strings.Contains(fmt.Sprint(it["signals"]), "Kibe Mahala") || sv["context"].(map[string]any)["places"] != false {
		t.Fatalf("places still there: %v", it["signals"])
	}
	_, out = h.do(ana, "GET", "/api/v1/views/app/places", nil)
	if out["available"] != false {
		t.Fatal("the Places view is still shown")
	}
}
