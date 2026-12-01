package ai

import (
	"fmt"
	"testing"
	"time"
)

var today = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func spendM() Measure { m, _ := ByID("spend"); return m }

// facts: three months of spending; in October one laptop (a category of one)
// and Groceries from one payee only.
func sample() []Fact {
	var out []Fact
	n := 0
	add := func(date, cat, payee string, amount int64, part string) {
		n++
		out = append(out, Fact{Key: fmt.Sprintf("money:tx:%d", n), Date: date, Part: part, Amount: amount, Who: payee, Title: payee,
			URL: fmt.Sprintf("https://money.example/transactions/%d", n), Dims: map[string]string{"category": cat, "payee": payee}})
	}
	for _, m := range []string{"2026-08", "2026-09", "2026-10"} {
		for i := 0; i < 6; i++ {
			add(fmt.Sprintf("%s-%02d", m, 3+i), "Eating out", fmt.Sprintf("Restaurant %d", i), 2000+int64(i)*100, Confirmed)
			add(fmt.Sprintf("%s-%02d", m, 10+i), "Groceries", "Market", 3000, Confirmed)
		}
	}
	add("2026-10-22", "Electronics", "Tehno Shop", 134900, Confirmed)
	add("2026-10-11", "Groceries", "Market", 3000, Unresolved)
	return out
}

func TestTierAAnswersDetails(t *testing.T) {
	res, err := Answer(spendM(), sample(), Query{From: "2026-10", To: "2026-10", Group: "category", Records: true, Limit: 5}, Policy{Mode: ModeDetails, Today: today})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total.Confirmed.Amount != 6*2000+1500+6*3000+134900 || res.Total.Unresolved.Amount != 3000 {
		t.Fatalf("totals %+v", res.Total)
	}
	if res.Groups[0].Key != "Electronics" || res.Range.Text != "October 2026" || res.Range.FirstRecord != "2026-10-03" {
		t.Fatalf("groups %+v range %+v", res.Groups, res.Range)
	}
	if len(res.Records) != 5 || res.More != 9 || res.Records[0].URL == "" {
		t.Fatalf("records %d more %d", len(res.Records), res.More)
	}
	// a filter and a day range
	res, err = Answer(spendM(), sample(), Query{From: "2026-10-01", To: "2026-10-12", Filter: "category:groceries"}, Policy{Mode: ModeDetails, Today: today})
	if err != nil || res.Total.Confirmed.Count != 3 || res.Total.Unresolved.Count != 1 {
		t.Fatalf("filtered: %v %+v", err, res)
	}
}

func TestTierBRefusesWhatCouldShowOneRecord(t *testing.T) {
	p := Policy{Mode: ModeTotals, MinGroup: 5, Today: today}
	for _, q := range []Query{
		{From: "2026-10-01", To: "2026-10-30"},  // not a whole month
		{From: "2026-10-02", To: "2026-10-31"},  // not a whole month
		{From: "2026-10", To: "2026-11"},        // November is not finished
		{From: "2026-10", Group: "payee"},       // a person
		{From: "2026-10", Filter: "category:x"}, // a filter
		{From: "2026-10", Records: true},        // records
	} {
		if _, err := Answer(spendM(), sample(), q, p); !IsRefusal(err) {
			t.Fatalf("%+v answered at Tier B", q)
		}
	}
}

func TestTierBSuppressesSmallGroups(t *testing.T) {
	p := Policy{Mode: ModeTotals, MinGroup: 5, Today: today}
	byCat, err := Answer(spendM(), sample(), Query{From: "2026-10", To: "2026-10", Group: "category"}, p)
	if err != nil {
		t.Fatal(err)
	}
	// Eating out: 6 records, 6 restaurants. Groceries: 6 records but one payee.
	// Electronics: one record. Only Eating out may be shown.
	if len(byCat.Groups) != 1 || byCat.Groups[0].Key != "Eating out" || byCat.Suppressed == "" {
		t.Fatalf("groups %+v", byCat.Groups)
	}
	// The paired-query case: the month's total and the sum of its categories
	// are the same number. Their difference is never the laptop.
	total, err := Answer(spendM(), sample(), Query{From: "2026-10", To: "2026-10"}, p)
	if err != nil {
		t.Fatal(err)
	}
	if total.Total.Confirmed.Amount != byCat.Groups[0].Confirmed.Amount || total.Total.Unresolved.Count != 0 {
		t.Fatalf("total %+v vs categories %+v", total.Total, byCat.Groups)
	}
	// Two ranges, one inside the other: they differ by whole months that
	// each passed on their own.
	three, _ := Answer(spendM(), sample(), Query{From: "2026-08", To: "2026-10"}, p)
	two, _ := Answer(spendM(), sample(), Query{From: "2026-08", To: "2026-09"}, p)
	if three.Total.Confirmed.Amount-two.Total.Confirmed.Amount != total.Total.Confirmed.Amount {
		t.Fatal("ranges do not differ by a whole month")
	}
}

// TestPairedQueries asks every Tier B question there is over the sample and
// checks that no two answers can be subtracted to show fewer than MinGroup
// records or people.
func TestPairedQueries(t *testing.T) {
	pairs, err := CheckPaired(spendM(), sample(), 5, today, []string{"2026-08", "2026-09", "2026-10"})
	if err != nil || pairs == 0 {
		t.Fatalf("%d pairs: %v", pairs, err)
	}
}

