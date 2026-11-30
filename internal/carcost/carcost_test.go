package carcost

import (
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
)

var cats = []intake.Category{{ID: 1, Name: "Groceries", Kind: "expense"}, {ID: 3, Name: "Auto", Kind: "expense"}, {ID: 4, Name: "Gorivo", Kind: "expense", ParentID: 3}, {ID: 9, Name: "Salary", Kind: "income"}}

func base() Input {
	return Input{HomeCurrency: "EUR", Categories: cats, HaveGarage: true, HaveMoney: true, Decisions: map[string]string{},
		Costs: []intake.Cost{{App: "garage", RecordID: "record:12", Date: "2026-03-04", Kind: "repair", Title: "Wiper", Vehicle: "Octavia", Amount: 8000, Currency: "EUR", MoneyTxID: 345, Path: "/vehicles/1/service"}},
		Txs: []intake.Tx{
			{App: "money", RecordID: "tx:345", Date: "2026-03-04", Kind: "expense", Amount: 8000, Currency: "EUR", AmountHome: 8000, CategoryID: 3},
			{App: "money", RecordID: "tx:400", Date: "2026-03-04", Kind: "expense", Amount: 8000, Currency: "EUR", AmountHome: 8000, CategoryID: 1},
		}}
}

func TestSharedIDCountsOnce(t *testing.T) {
	r := Compute(base())
	if r.Confirmed != 8000 || r.Unresolved != 0 || len(r.Lines) != 1 || r.Parts.GarageAndMoney != 1 {
		t.Fatalf("%+v", r)
	}
}

// Money's own source/external_id link works when Garage lost money_tx_id.
func TestLinkFromMoneySide(t *testing.T) {
	in := base()
	in.Costs[0].MoneyTxID = 0
	in.Txs[0].Source, in.Txs[0].ExternalID = "garage", "record:12"
	if r := Compute(in); r.Confirmed != 8000 || r.Parts.GarageAndMoney != 1 {
		t.Fatalf("confirmed %d parts %+v", r.Confirmed, r.Parts)
	}
}

func TestPossibleDuplicateAndReview(t *testing.T) {
	in := base()
	in.Txs = append(in.Txs, intake.Tx{App: "money", RecordID: "tx:346", Date: "2026-03-04", Kind: "expense", Amount: 8000, Currency: "EUR", CategoryID: 4})
	r := Compute(in)
	if r.Confirmed != 8000 || r.Unresolved != 8000 || len(r.Pending) != 1 {
		t.Fatalf("pending: confirmed %d unresolved %d pending %d", r.Confirmed, r.Unresolved, len(r.Pending))
	}
	key := r.Pending[0].Key
	in.Decisions[key] = Same
	if r = Compute(in); r.Confirmed != 8000 || r.Unresolved != 0 || len(r.Lines[0].With) != 2 || r.Parts.SameByReview != 1 {
		t.Fatalf("same: %+v", r)
	}
	in.Decisions[key] = Separate
	if r = Compute(in); r.Confirmed != 16000 || r.Unresolved != 0 || len(r.Lines) != 2 {
		t.Fatalf("separate: %+v", r)
	}
}

func TestLeftOutAndScope(t *testing.T) {
	in := base()
	in.Txs = append(in.Txs,
		intake.Tx{App: "money", RecordID: "tx:500", Date: "2026-04-01", Kind: "expense", Amount: 120000, Currency: "HUF", CategoryID: 3},                 // no home amount
		intake.Tx{App: "money", RecordID: "tx:501", Date: "2026-04-02", Kind: "expense", Amount: 5000, Currency: "HUF", AmountHome: 1300, CategoryID: 3}, // converted by Money
		intake.Tx{App: "money", RecordID: "tx:502", Date: "", Kind: "expense", Amount: 999, Currency: "EUR", CategoryID: 3},                              // no date
		intake.Tx{App: "money", RecordID: "tx:503", Date: "2026-04-03", Kind: "income", Amount: 5000, Currency: "EUR", CategoryID: 3},                    // income: not a cost
	)
	in.Costs = append(in.Costs, intake.Cost{App: "garage", RecordID: "fuel:1", Date: "2026-04-04", Kind: "fuel", Amount: 900, Currency: "USD", Vehicle: "Octavia"})
	r := Compute(in)
	if r.Confirmed != 8000+1300 || r.LeftOut != 3 {
		t.Fatalf("confirmed %d left out %d %+v", r.Confirmed, r.LeftOut, r.Excluded)
	}
}

func TestDateRange(t *testing.T) {
	in := base()
	in.From, in.To = "2026-04-01", "2026-04-30"
	if r := Compute(in); r.Confirmed != 0 || len(r.Lines) != 0 {
		t.Fatalf("out of range counted: %d", r.Confirmed)
	}
}

func TestChosenCategories(t *testing.T) {
	in := base()
	in.CarCategories = []int64{1} // the person says groceries are car costs (odd, but theirs)
	r := Compute(in)
	// tx:400 is in scope now, same day and amount as the Garage repair: pending
	if r.Unresolved != 8000 || len(r.CarCategories) != 1 || !r.CarCategories[0].Chosen {
		t.Fatalf("%+v", r)
	}
}
