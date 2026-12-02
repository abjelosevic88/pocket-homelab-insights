package server

import (
	"encoding/json"
	"testing"
	"time"
)

// The runway simulator end to end: Money with whole weeks of +200.00 (pay
// 500.00 on Mondays, 300.00 spent on Thursdays) and a transfer that is not
// cash flow. Three months are 13 weeks: 1000.00 + 13 × 200.00 = 3600.00 in
// every run.
func TestRunwaySimulate(t *testing.T) {
	h := newHarness(t)
	h.person(ana)
	h.core.set(ana, "money", true)
	moneyDoc := func(weeks int) string {
		var txs []map[string]any
		start := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC) // a Monday
		for w := 0; w < weeks; w++ {
			mon := start.AddDate(0, 0, 7*w)
			txs = append(txs,
				map[string]any{"id": 2*w + 1, "kind": "income", "date": mon.Format("2006-01-02"), "amount": 50000, "amount_home": 50000, "currency": "EUR"},
				map[string]any{"id": 2*w + 2, "kind": "expense", "date": mon.AddDate(0, 0, 3).Format("2006-01-02"), "amount": 30000, "amount_home": 30000, "currency": "EUR"})
		}
		// the newest record: the Monday after, so the last week is whole
		txs = append(txs, map[string]any{"id": 9000, "kind": "transfer", "date": start.AddDate(0, 0, 7*weeks).Format("2006-01-02"), "amount": 99999, "amount_home": 99999, "currency": "EUR"},
			map[string]any{"id": 9001, "kind": "expense", "date": start.AddDate(0, 0, 7*weeks).Format("2006-01-02"), "amount": 0, "amount_home": 0, "currency": "EUR"})
		b, _ := json.Marshal(map[string]any{"app": "pocket-money", "home_currency": "EUR", "transactions": txs, "categories": []any{}})
		return string(b)
	}

	// too little history: said plainly
	h.apps.raw["money"][ana] = moneyDoc(4)
	if p := h.pull(ana, "money"); p.State != "complete" {
		t.Fatalf("pull: %s %s", p.State, p.Reason)
	}
	code, out := h.do(ana, "GET", "/api/v1/analyses/runway/simulate?balance=100000", nil)
	if code != 200 || out["available"] != false || out["reason"] == "" {
		t.Fatalf("4 weeks: %d %v", code, out)
	}

	h.apps.raw["money"][ana] = moneyDoc(20)
	if p := h.pull(ana, "money"); p.State != "complete" {
		t.Fatalf("pull: %s %s", p.State, p.Reason)
	}
	code, out = h.do(ana, "GET", "/api/v1/analyses/runway/simulate?balance=100000&months=3&runs=300", nil)
	if code != 200 || out["available"] != true {
		t.Fatalf("simulate: %d %v", code, out)
	}
	sim := out["simulation"].(map[string]any)
	months := sim["months"].([]any)
	last := months[2].(map[string]any)
	if len(months) != 3 || num(last["p10"]) != 360000 || num(last["p50"]) != 360000 || num(last["p90"]) != 360000 ||
		num(sim["weeks"]) != 20 || sim["from"] != "2026-01-05" || sim["below_zero"].(float64) != 0 || num(sim["seed"]) == 0 {
		t.Fatalf("simulation %v", sim)
	}
	// the same inputs, the same seed
	_, again := h.do(ana, "GET", "/api/v1/analyses/runway/simulate?balance=100000&months=3&runs=300", nil)
	if num(again["simulation"].(map[string]any)["seed"]) != num(sim["seed"]) {
		t.Fatal("the seed moved")
	}
	if code, _ := h.do(ana, "GET", "/api/v1/analyses/runway/simulate?months=99", nil); code != 400 {
		t.Fatalf("months=99: %d", code)
	}
	// the generic page reads the weekly history
	code, out = h.do(ana, "GET", "/api/v1/analyses/runway", nil)
	if code != 200 || out["available"] != true || num(out["total"]) != 20 {
		t.Fatalf("runway page: %d %v", code, out["total"])
	}
}
