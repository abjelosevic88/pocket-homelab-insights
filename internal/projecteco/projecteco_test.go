package projecteco

import "testing"

func base() Input {
	return Input{
		Currency: "EUR", InvoicingURL: "https://inv.test", TimeURL: "https://time.test",
		Clients: []Client{{RecordID: "client:1", Name: "Harbor & Co", Path: "/clients/1"}},
		Sessions: []Session{
			// three sessions billed on one invoice, one of them also in Time
			{Session: "invoicing:time:5", App: "invoicing", RecordID: "time:5", Date: "2026-11-03", ClientID: "client:1", Client: "Harbor & Co", Minutes: 60, Billable: true, InvoiceID: "invoice:100", AlsoIn: "time:entry:10", Source: "time"},
			{Session: "invoicing:time:6", App: "invoicing", RecordID: "time:6", Date: "2026-11-06", ClientID: "client:1", Client: "Harbor & Co", Minutes: 120, Billable: true, InvoiceID: "invoice:100", Source: "app"},
			{Session: "invoicing:time:8", App: "invoicing", RecordID: "time:8", Date: "2026-11-07", ClientID: "client:1", Client: "Harbor & Co", Minutes: 30, Billable: true, InvoiceID: "invoice:100", Source: "app"},
			// typed in Invoicing, and a Time entry that looks the same
			{Session: "invoicing:time:7", App: "invoicing", RecordID: "time:7", Date: "2026-11-05", ClientID: "client:1", Client: "Harbor & Co", Minutes: 45, Billable: true, Source: "app"},
			{Session: "time:entry:12", App: "time", RecordID: "entry:12", Date: "2026-11-05", ProjectID: 1, Project: "Harbor app", Minutes: 45, Billable: true, Source: "time"},
			// Time only, still running, and personal time
			{Session: "time:entry:11", App: "time", RecordID: "entry:11", Date: "2026-11-04", ProjectID: 1, Project: "Harbor app", Minutes: 90, Billable: true, Source: "time"},
			{Session: "time:entry:13", App: "time", RecordID: "entry:13", Date: "2026-11-30", ProjectID: 1, Project: "Harbor app", Billable: true, LeftOut: "still running"},
			{Session: "time:entry:14", App: "time", RecordID: "entry:14", Date: "2026-11-06", ProjectID: 2, Project: "Guitar", Minutes: 30},
		},
		Invoices: []Invoice{
			{RecordID: "invoice:100", Date: "2026-11-10", Number: "INV-100", ClientID: "client:1", Client: "Harbor & Co", Status: "paid", Currency: "EUR", ExchangeRate: 1,
				Net: 30000, Total: 36000, Paid: 36000, NetBase: 30000, TotalBase: 36000, PaidBase: 36000, Minutes: 210, Sessions: 3},
			{RecordID: "invoice:102", Date: "2026-11-29", Number: "INV-102", ClientID: "client:1", Status: "draft", Currency: "EUR", NetBase: 5000, LeftOut: "a draft, not sent yet"},
		},
	}
}

// The plan's grain rule: three work sessions linked to one invoice never
// count the invoice amount three times.
func TestInvoiceKeptWholeAcrossSessions(t *testing.T) {
	r := Compute(base())
	if r.Invoiced != 30000 || r.Gross != 36000 || r.Paid != 36000 || len(r.Invoices) != 1 {
		t.Fatalf("invoiced %d gross %d paid %d (%d invoices)", r.Invoiced, r.Gross, r.Paid, len(r.Invoices))
	}
	if inv := r.Invoices[0]; inv.Minutes != 210 || inv.Sessions != 3 || inv.Rate != 30000*60/210 {
		t.Fatalf("INV-100: %+v", inv)
	}
	if r.Rate != 30000*60/210 || r.RateMinutes != 210 {
		t.Fatalf("rate %d over %d", r.Rate, r.RateMinutes)
	}
	if r.ExclInv[0].Note != "a draft, not sent yet" || r.LeftOut != 2 {
		t.Fatalf("left out: %+v / %d", r.ExclInv, r.LeftOut)
	}
}

func TestSessionsCountedOnceAndReview(t *testing.T) {
	in := base()
	r := Compute(in)
	// confirmed: 60 (both apps, once) + 120 + 30 + 45 (Invoicing) + 90 (Time only) = 345
	if r.Minutes != 345 || r.UnresolvedMinutes != 45 || len(r.Pending) != 1 {
		t.Fatalf("minutes %d unresolved %d pending %d", r.Minutes, r.UnresolvedMinutes, len(r.Pending))
	}
	if r.OtherMinutes != 30 || r.Parts.InBoth != 1 || r.Parts.TimeOnly != 1 || r.Parts.InvoicingOnly != 3 {
		t.Fatalf("other %d parts %+v", r.OtherMinutes, r.Parts)
	}
	key := r.Pending[0].Key
	if key != "invoicing:time:7|time:entry:12" {
		t.Fatalf("pair key %q", key)
	}
	// reviewed as the same session: still 345, the Time entry listed with it
	in.Decisions = map[string]string{key: Same}
	r = Compute(in)
	if r.Minutes != 345 || r.UnresolvedMinutes != 0 || len(r.Decided) != 1 || r.Parts.SameByReview != 1 {
		t.Fatalf("same: minutes %d unresolved %d decided %d", r.Minutes, r.UnresolvedMinutes, len(r.Decided))
	}
	// reviewed as two sessions: both count
	in.Decisions = map[string]string{key: Separate}
	r = Compute(in)
	if r.Minutes != 390 || r.UnresolvedMinutes != 0 || r.Parts.TimeOnly != 2 {
		t.Fatalf("separate: minutes %d", r.Minutes)
	}
	// a Time project with no client chosen is its own row, never merged
	var noClient int
	for _, c := range r.Clients {
		if c.NoClient {
			noClient++
		}
	}
	if noClient != 1 {
		t.Fatalf("clients: %+v", r.Clients)
	}
}

func TestRange(t *testing.T) {
	in := base()
	in.From, in.To = "2026-11-06", "2026-11-09"
	r := Compute(in)
	if r.Minutes != 150 || r.Invoiced != 0 {
		t.Fatalf("minutes %d invoiced %d", r.Minutes, r.Invoiced)
	}
}
