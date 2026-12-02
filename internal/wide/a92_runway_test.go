package wide_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// The weekly history: only whole weeks, a week with nothing in it counts
// as zero, transfers and other left-out rows are not cash flow.
//
//	first transaction Wed 2026-01-07 (its week is not whole), newest Mon
//	2026-03-16 (nor is its): whole weeks 2026-01-12 … 2026-03-09 = 9
//	every Monday from 01-12: income 500.00; every Thursday: spending 200.00,
//	except the week of 02-02, which has nothing at all
func TestRunwayWeeks(t *testing.T) {
	_, conn := fixtureRun(t, map[string]string{"money.home_currency": "EUR"})
	var vals []string
	add := func(id, date, kind string, amount int, leftOut string) {
		vals = append(vals, fmt.Sprintf("('%s','%s','%s',%d,'%s')", id, date, kind, amount, leftOut))
	}
	add("tx:1", "2026-01-07", "expense", 9900, "")
	n := 2
	for _, mon := range []string{"2026-01-12", "2026-01-19", "2026-01-26", "2026-02-09", "2026-02-16", "2026-02-23", "2026-03-02", "2026-03-09"} {
		add(fmt.Sprintf("tx:%d", n), mon, "income", 50000, "")
		thu := mon[:8] + fmt.Sprintf("%02d", atoi(mon[8:])+3)
		add(fmt.Sprintf("tx:%d", n+1), thu, "expense", 20000, "")
		n += 2
	}
	add("tx:90", "2026-02-04", "transfer", 100000, "a transfer between your own accounts, not income or spending")
	add("tx:91", "2026-03-16", "expense", 1000, "")
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE money_flow AS SELECT * FROM (VALUES `+strings.Join(vals, ",")+`) v(record_id, date, kind, amount_home, left_out)`)
	rows := rerun(t, conn, "runway")
	if len(rows) != 9 {
		t.Fatalf("%d weeks: %v", len(rows), rows)
	}
	if rows[0]["week"] != "2026-01-12" || rows[8]["week"] != "2026-03-09" || rows[8]["week_end"] != "2026-03-15" {
		t.Fatalf("span %v … %v", rows[0], rows[8])
	}
	for _, r := range rows {
		want := int64(30000)
		if r["week"] == "2026-02-02" {
			want = 0
		}
		if wide.I(r["net"]) != want || r["section"] != "weeks" {
			t.Errorf("%v: net %v, want %d", r["week"], r["net"], want)
		}
	}
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func flatWeeks(n int, income, spent int64) []wide.RunwayWeek {
	out := make([]wide.RunwayWeek, n)
	for i := range out {
		out[i] = wide.RunwayWeek{Week: fmt.Sprintf("2026-W%02d", i+1), Income: income, Spent: spent}
	}
	return out
}

func TestRunwaySimulate(t *testing.T) {
	// too few weeks: a clear reason, nothing simulated
	r := wide.SimulateRunway(flatWeeks(7, 50000, 30000), wide.RunwayInput{Balance: 100000})
	if r.OK || !strings.Contains(r.Reason, "7 whole weeks") || len(r.Months) != 0 {
		t.Fatalf("7 weeks: %+v", r)
	}
	// every week +200.00: twelve months = 52 weeks → 1000.00 + 52 × 200.00, the same in every run
	r = wide.SimulateRunway(flatWeeks(10, 50000, 30000), wide.RunwayInput{Balance: 100000, Months: 12, Runs: 500})
	last := r.Months[11]
	if !r.OK || len(r.Months) != 12 || last.P10 != 1140000 || last.P50 != 1140000 || last.P90 != 1140000 || r.BelowZero != 0 || r.Weeks != 10 {
		t.Fatalf("flat: %+v", r)
	}
	// 520.00 less each month = 120.00 less each week → +80.00 a week
	r = wide.SimulateRunway(flatWeeks(10, 50000, 30000), wide.RunwayInput{Balance: 100000, ExtraMonthly: -52000, Months: 12, Runs: 200})
	if r.Months[11].P50 != 100000+52*8000 {
		t.Fatalf("extra: %+v", r.Months[11])
	}
	// no income at all: −300.00 a week from 1000.00 is below zero in week 4, in month 1, in every run
	r = wide.SimulateRunway(flatWeeks(10, 50000, 30000), wide.RunwayInput{Balance: 100000, IncomeChange: -100, Months: 6, Runs: 200})
	if r.BelowZero != 1 || r.BelowZeroRuns != 200 || r.FirstBelow != 1 || r.Months[0].P50 != 100000-4*30000 {
		t.Fatalf("no income: %+v", r)
	}
	// real variety: reproducible from its inputs, ordered percentiles, the newest 52 of 60 weeks
	var ws []wide.RunwayWeek
	for i := 0; i < 60; i++ {
		spent := int64(30000 + (i*7919)%40000)
		if i%4 == 0 {
			spent += 80000 // rent
		}
		ws = append(ws, wide.RunwayWeek{Week: fmt.Sprintf("2025-%03d", i), Income: 60000, Spent: spent})
	}
	in := wide.RunwayInput{Balance: 200000, Months: 12, Runs: 2000}
	a, b := wide.SimulateRunway(ws, in), wide.SimulateRunway(ws, in)
	if !reflect.DeepEqual(a, b) || a.Seed == 0 || a.Seed != wide.RunwaySeed(in, a.From, a.To, a.Weeks) {
		t.Fatalf("not reproducible: %d %d", a.Seed, b.Seed)
	}
	if a.Weeks != 52 || a.From != "2025-008" || a.To != "2025-059" {
		t.Fatalf("weeks %d %s … %s", a.Weeks, a.From, a.To)
	}
	for _, m := range a.Months {
		if m.P10 > m.P50 || m.P50 > m.P90 {
			t.Fatalf("percentiles out of order: %+v", m)
		}
	}
	if a.Months[11].P10 == a.Months[11].P90 {
		t.Fatalf("no spread: %+v", a.Months[11])
	}
	c := wide.SimulateRunway(ws, wide.RunwayInput{Balance: 200000, Months: 12, Runs: 2000, Seed: a.Seed + 1})
	if reflect.DeepEqual(a.Months, c.Months) {
		t.Fatal("another seed gave the very same runs")
	}
	if a.BelowZero < 0 || a.BelowZero > 1 {
		t.Fatalf("share %v", a.BelowZero)
	}
}
