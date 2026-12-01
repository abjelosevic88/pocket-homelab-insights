package server

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
)

// demoWorkDocs invents six months of one freelancer's work, as Pocket Time
// and Pocket Invoicing would export it, so the demo goes through the real
// adapters. It covers every case project economics knows: sessions Time
// wrote into Invoicing (shared id), sessions typed only in Invoicing,
// Time-only sessions in a project with no client chosen (a client with the
// same name is suggested), possible duplicates, a running timer, monthly
// invoices with several sessions each, a fixed-fee retainer in GBP, a draft
// and a cancelled invoice, payments, and one late invoice.
func demoWorkDocs(now time.Time) (timeDoc, invDoc string) {
	r := rand.New(rand.NewSource(7))
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	type obj = map[string]any
	var projects, entries []obj
	var clients, invoices, payments, times []obj
	projects = []obj{
		{"id": 1, "name": "Harbor mobile app", "client": "Harbor & Co", "billable": true, "rate": 85, "archived": false, "updated_at": "x"},
		{"id": 2, "name": "Northwind redesign", "client": "Northwind Traders", "billable": true, "rate": 70, "archived": false},
		{"id": 3, "name": "Internal", "client": "", "billable": false, "archived": false},
		{"id": 4, "name": "Guitar practice", "client": "", "billable": false, "archived": false},
	}
	clients = []obj{
		{"id": 1, "name": "Harbor & Co", "currency": "EUR", "archived": false, "email": "ap@harbor.example", "address1": "Quay 1"},
		{"id": 2, "name": "Northwind Traders", "currency": "EUR", "archived": false},
		{"id": 3, "name": "Initech Ltd", "currency": "GBP", "archived": false},
	}
	rates := map[int]float64{1: 85, 2: 70}
	nextEntry, nextTime, nextInv, nextLine, nextPay := 100, 500, 1, 1, 1
	at := func(d time.Time, h, m int) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, time.Local)
	}
	stamp := func(t time.Time) string { return t.Format(time.RFC3339) }
	addEntry := func(d time.Time, project int, title string, mins int, billable bool, sendTo int, remote int, source string) int {
		nextEntry++
		s := at(d, 9+r.Intn(4), 15*r.Intn(4))
		e := obj{"id": nextEntry, "title": title, "note": "private note", "project_id": project, "tags": "", "billable": billable, "started_at": stamp(s), "ended_at": stamp(s.Add(time.Duration(mins) * time.Minute)),
			"date": day(s), "duration_s": mins * 60, "running": false, "source": source, "app": "", "app_ref": "", "app_label": "", "collected": false, "remote_id": "", "delivered_at": ""}
		if sendTo > 0 {
			e["app"], e["app_ref"], e["remote_id"], e["delivered_at"] = "invoicing", fmt.Sprintf("client:%d", sendTo), fmt.Sprint(remote), stamp(s.Add(time.Duration(mins)*time.Minute+time.Second))
		}
		entries = append(entries, e)
		return nextEntry
	}
	addTime := func(d time.Time, client int, project, title string, mins int, source, ext string) int {
		nextTime++
		s := at(d, 9+r.Intn(4), 15*r.Intn(4))
		times = append(times, obj{"id": nextTime, "client_id": client, "client_name": clients[client-1]["name"], "project": project, "description": title,
			"started_at": stamp(s), "ended_at": stamp(s.Add(time.Duration(mins) * time.Minute)), "duration_minutes": mins, "billable": true, "rate": nil,
			"invoice_id": nil, "created_at": "x", "source": source, "external_id": ext})
		return nextTime
	}
	harborWork := []string{"Login flow", "Push notifications", "Offline sync", "App store build", "Payment screen", "Code review"}
	northWork := []string{"Wireframes", "Design system", "Checkout pages", "Client call", "Icons"}
	start := now.AddDate(0, -6, 0)
	for d := start; d.Before(now); d = d.AddDate(0, 0, 1) {
		if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
			if r.Intn(4) == 0 {
				addEntry(d, 4, "Scales and songs", 30+15*r.Intn(3), false, 0, 0, "guitar")
			}
			continue
		}
		// Harbor: tracked in Pocket Time and sent to Invoicing (shared id)
		if r.Intn(3) > 0 {
			mins := 60 + 15*r.Intn(12)
			title := harborWork[r.Intn(len(harborWork))]
			tid := addTime(d, 1, "Harbor mobile app", title, mins, "time", "")
			eid := addEntry(d, 1, title, mins, true, 1, tid, "time")
			times[len(times)-1]["external_id"] = fmt.Sprintf("time:%d", eid)
		}
		// Northwind: typed in Invoicing; some days also tracked in Time, not sent
		if r.Intn(3) == 0 {
			mins := 45 + 15*r.Intn(8)
			title := northWork[r.Intn(len(northWork))]
			addTime(d, 2, "Northwind redesign", title, mins, "app", "")
			if r.Intn(5) == 0 {
				addEntry(d, 2, title, mins, true, 0, 0, "time") // the same session, typed twice
			}
		} else if r.Intn(6) == 0 {
			addEntry(d, 2, northWork[r.Intn(len(northWork))], 30+15*r.Intn(4), true, 0, 0, "time") // only in Time: not billed yet
		}
		if r.Intn(4) == 0 {
			addEntry(d, 3, "Bookkeeping", 30, false, 0, 0, "time")
		}
	}
	// a timer still running
	nextEntry++
	run := at(now, 9, 0)
	entries = append(entries, obj{"id": nextEntry, "title": "Release checklist", "project_id": 1, "billable": true, "started_at": stamp(run), "ended_at": "", "date": day(run), "duration_s": 0, "running": true, "source": "time"})

	// monthly invoices, billed on the month's Invoicing sessions
	type key struct {
		client int
		month  string
	}
	billed := map[key][]int{}
	for i, t := range times {
		st, _ := time.Parse(time.RFC3339, t["started_at"].(string))
		m := st.Local().Format("2006-01")
		if m < now.Format("2006-01") {
			billed[key{t["client_id"].(int), m}] = append(billed[key{t["client_id"].(int), m}], i)
		}
	}
	addInvoice := func(client int, issue time.Time, cur string, rate float64, lines []obj, status string, paidShare float64) int {
		id := nextInv
		nextInv++
		var sub float64
		for _, l := range lines {
			l["id"], l["invoice_id"] = nextLine, id
			nextLine++
			sub += l["line_total"].(float64)
		}
		tax := 0.0
		if cur == "EUR" {
			tax = round2(sub * 0.2)
		}
		total := round2(sub + tax)
		paid := round2(total * paidShare)
		inv := obj{"id": id, "number": fmt.Sprintf("INV-2026-%04d", id), "client_id": client, "client_name": clients[client-1]["name"], "status": status,
			"issue_date": day(issue), "due_date": day(issue.AddDate(0, 0, 14)), "currency": cur, "exchange_rate": rate, "billing_mode": "hourly",
			"subtotal": round2(sub), "discount_total": 0.0, "tax_total": tax, "total": total, "amount_paid": paid, "balance": round2(total - paid),
			"notes": "Thank you", "terms": "14 days", "public_token": "demo", "items": lines, "attachments": []obj{{"id": 1, "filename": "signed.pdf", "size": 4096}}}
		invoices = append(invoices, inv)
		if paid > 0 {
			pd := issue.AddDate(0, 0, 9)
			if pd.After(now) {
				pd = now
			}
			payments = append(payments, obj{"id": nextPay, "invoice_id": id, "date": day(pd), "amount": paid, "currency": cur, "exchange_rate": rate, "applied_amount": paid, "method": "bank_transfer", "reference": "demo", "notes": ""})
			nextPay++
		}
		return id
	}
	var months []string
	for m := start; m.Before(now); m = m.AddDate(0, 1, 0) {
		if s := m.Format("2006-01"); s < now.Format("2006-01") {
			months = append(months, s)
		}
	}
	for mi, m := range months {
		mt, _ := time.ParseInLocation("2006-01", m, time.Local)
		issue := mt.AddDate(0, 1, 0)
		if issue.After(now) {
			issue = now
		}
		last := mi == len(months)-1
		for _, c := range []int{1, 2} {
			idx := billed[key{c, m}]
			if len(idx) == 0 {
				continue
			}
			mins := 0
			for _, i := range idx {
				mins += times[i]["duration_minutes"].(int)
			}
			hours := float64(mins) / 60
			status, share := "paid", 1.0
			if last {
				status, share = "sent", 0
			}
			if last && c == 2 {
				status, share = "overdue", 0.5
			}
			id := addInvoice(c, issue, "EUR", 1, []obj{{"description": "Development and design, " + m, "unit": "hours", "quantity": hours, "unit_price": rates[c], "line_total": round2(hours * rates[c])}}, status, share)
			if status == "overdue" {
				invoices[len(invoices)-1]["status"] = "partial"
			}
			for _, i := range idx {
				times[i]["invoice_id"] = id
			}
		}
		// Initech: a fixed monthly retainer in GBP, no sessions
		addInvoice(3, issue, "GBP", 1.17, []obj{{"description": "Hosting retainer " + m, "unit": "month", "quantity": 1.0, "unit_price": 900.0, "line_total": 900.0}}, map[bool]string{true: "sent", false: "paid"}[last], map[bool]float64{true: 0, false: 1}[last])
	}
	// a draft for this month and a cancelled one
	addInvoice(2, now, "EUR", 1, []obj{{"description": "Extra icons", "unit": "hours", "quantity": 4.0, "unit_price": 70.0, "line_total": 280.0}}, "draft", 0)
	addInvoice(1, start.AddDate(0, 1, 5), "EUR", 1, []obj{{"description": "Sent by mistake", "unit": "hours", "quantity": 1.0, "unit_price": 85.0, "line_total": 85.0}}, "cancelled", 0)

	tb, _ := json.Marshal(obj{"app": "pocket-time", "version": "demo", "exported_at": now.UTC().Format(time.RFC3339), "projects": projects, "entries": entries})
	ib, _ := json.Marshal(obj{"version": "demo", "exported_at": now.UTC().Format(time.RFC3339), "settings": obj{"base_currency": "EUR", "smtp_password": ""},
		"clients": clients, "invoices": invoices, "payments": payments, "time_entries": times, "templates": []obj{{"id": 1, "name": "Classic", "html": ""}},
		"expenses": []obj{}, "products": []obj{}, "recurring": []obj{}, "tax_rates": []obj{}, "currencies": []obj{}, "exchange_rates": []obj{}})
	return string(tb), string(ib)
}

func round2(x float64) float64 {
	v, _ := intake.Minor(x)
	return float64(v) / 100
}

// demoWorkBatches reads the invented exports through the real adapters.
func demoWorkBatches(now time.Time) (*intake.Batch, *intake.Batch, error) {
	td, id := demoWorkDocs(now)
	t, _, err := intake.Time{}.Read(strings.NewReader(td), 64<<20, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("demo time: %w", err)
	}
	i, _, err := intake.Invoicing{}.Read(strings.NewReader(id), 64<<20, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("demo invoicing: %w", err)
	}
	t.AppVersion, i.AppVersion = "demo", "demo"
	return t, i, nil
}
