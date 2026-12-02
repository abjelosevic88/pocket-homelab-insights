package spend

import (
	"testing"
	"time"
)

// The home page's month, worked out by hand.
func TestSummarizeByHand(t *testing.T) {
	var fl []Flow
	// History starts 2026-01-15, so January is half-logged and not "usual".
	fl = append(fl, tx("2026-01-15", "expense", "Groceries", 99900, "Market"))
	groceries := map[string]int64{"02": 30000, "03": 32000, "04": 28000, "05": 50000}
	for _, m := range []string{"02", "03", "04", "05"} {
		fl = append(fl, tx("2026-"+m+"-01", "income", "Salary", 300000, "Employer"))
		fl = append(fl, tx("2026-"+m+"-02", "expense", "Rent", 80000, "Landlord"))
		fl = append(fl, tx("2026-"+m+"-10", "expense", "Groceries", groceries[m], "Market"))
	}
	fl = append(fl, tx("2026-05-20", "expense", "Travel", 40000, "Hotel"))
	c := Count(fl, nil, Links{})

	may := Summarize(c.Confirmed, "2026-05")
	// May: rent 800 + groceries 500 + travel 400 = 1700.00 out, 3000.00 in.
	if may.Spent != 170000 || may.Income != 300000 || may.Count != 4 {
		t.Fatalf("may %+v", may)
	}
	// Usual: Feb, Mar, Apr (January is half-logged): spent 1100, 1120, 1080 → 1100.00.
	if len(may.UsualMonths) != 3 || may.UsualMonths[0] != "2026-02" || may.UsualSpent != 110000 || may.UsualIncome != 300000 {
		t.Fatalf("usual %v %d %d", may.UsualMonths, may.UsualSpent, may.UsualIncome)
	}
	// Categories, largest first; groceries usual 300, 320, 280 → 300.00; travel new.
	want := []CatLine{{"Rent", 80000, 80000, 1}, {"Groceries", 50000, 30000, 1}, {"Travel", 40000, 0, 1}}
	if len(may.Categories) != len(want) {
		t.Fatalf("categories %+v", may.Categories)
	}
	for i, w := range want {
		if may.Categories[i] != w {
			t.Fatalf("category %d: %+v, want %+v", i, may.Categories[i], w)
		}
	}
	// A month with nothing, and the first (half-logged) month with no usual.
	if e := Summarize(c.Confirmed, "2026-08"); e.Count != 0 || e.Spent != 0 || len(e.Categories) != 0 {
		t.Fatalf("empty %+v", e)
	}
	if j := Summarize(c.Confirmed, "2026-01"); len(j.UsualMonths) != 0 || j.UsualSpent != 0 {
		t.Fatalf("january %+v", j)
	}
}

// What the person said is never unusual is not flagged, and is counted.
func TestUnusualSkip(t *testing.T) {
	var fl []Flow
	for d := 1; d <= 28; d++ {
		for _, m := range []string{"01", "02", "03", "04", "05"} {
			if d%4 == 0 {
				fl = append(fl, tx("2026-"+m+"-"+pad(d), "expense", "Other", 1000, "Kiosk"))
			}
		}
	}
	fl = append(fl, tx("2026-05-20", "expense", "Other", 200000, "Marija"))
	fl = append(fl, tx("2026-05-21", "expense", "Taxes", 300000, "Tax office"))
	for _, m := range []string{"01", "02", "03", "04"} {
		fl = append(fl, tx("2026-"+m+"-21", "expense", "Taxes", 20000, "Tax office "+m))
	}
	c := Count(fl, nil, Links{})
	now := time.Date(2026, 5, 31, 12, 0, 0, 0, time.Local)
	base := Find(c, "2026-05-01", "2026-05-31", nil, now, Links{})
	if len(base.Items) != 2 || base.Skipped != 0 {
		t.Fatalf("without skips: %d items, %d skipped", len(base.Items), base.Skipped)
	}
	got := Find(c, "2026-05-01", "2026-05-31", nil, now, Links{}, Skip{Categories: []string{" taxes "}, Payees: []string{"MARIJA"}})
	if len(got.Items) != 0 || got.Skipped != 2 {
		t.Fatalf("with skips: %+v items, %d skipped", got.Items, got.Skipped)
	}
	for _, m := range got.Months {
		if m.Category == "Taxes" {
			t.Fatalf("a skipped category ran high: %+v", m)
		}
	}
}

func pad(d int) string {
	if d < 10 {
		return "0" + string(rune('0'+d))
	}
	return string(rune('0'+d/10)) + string(rune('0'+d%10))
}
