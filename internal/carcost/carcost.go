// Package carcost is the first cross-app view: what the car costs, from
// Pocket Garage and Pocket Money, counted once.
//
// Counting rule (what one row stands for, which date counts, currency, how a
// total traces back):
//   - One row is one cost: a Garage service record, repair, upgrade, expense
//     or fill-up, or a Money expense in a car category. A Garage record and
//     the Money transaction it was booked as (they share an id: Garage's
//     money_tx_id, or Money's source "garage" + external_id) are ONE cost,
//     dated by Garage.
//   - The date is the day it happened (Garage's date; Money's booking date
//     for Money-only costs).
//   - Totals are in one currency (Money's home currency, else Garage's). A
//     row in another currency counts with Money's home amount when Money has
//     one; otherwise it is left out and listed.
//   - Every total splits into Confirmed (counted once), Unresolved (a Money
//     expense on the same day with the same amount as a Garage cost but no
//     shared id: maybe the same payment, maybe a second one; shown beside
//     the total, never added in and never dropped until the person decides)
//     and Left out (no date, other currency). Each part lists its records.
package carcost

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
)

// Outcomes of a review.
const (
	Same     = "same"
	Separate = "separate"
)

// Input is everything the view reads. Garage or Money may be absent (not
// connected, hidden or switched off); the view then says so.
type Input struct {
	From, To      string // inclusive YYYY-MM-DD; "" = open
	Costs         []intake.Cost
	Txs           []intake.Tx
	Categories    []intake.Category
	CarCategories []int64 // the person's choice; empty = by name
	HomeCurrency  string  // Money's
	GarageURL     string  // public base of Garage for this person
	MoneyURL      string
	Decisions     map[string]string // pair key → same | separate
	HaveGarage    bool
	HaveMoney     bool
}

// Line is one record as the view lists it.
type Line struct {
	Key      string `json:"key"` // "garage:record:12" | "money:tx:345"
	App      string `json:"app"`
	RecordID string `json:"record_id"`
	Date     string `json:"date"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Vehicle  string `json:"vehicle"`
	Kind     string `json:"kind"`
	Amount   int64  `json:"amount"` // in the view's currency (0 when left out)
	Original string `json:"original,omitempty"`
	URL      string `json:"url"`
	Note     string `json:"note,omitempty"`
	// With are the other records of the same cost (shared id or "same"),
	// counted once with this one.
	With []Line `json:"with,omitempty"`
}

// Pair is a possible duplicate waiting for the person.
type Pair struct {
	Key     string `json:"key"`
	Garage  Line   `json:"garage"`
	Money   Line   `json:"money"`
	Amount  int64  `json:"amount"`
	Outcome string `json:"outcome"` // "" while unresolved
}

// Month is one month's totals.
type Month struct {
	Month      string `json:"month"`
	Confirmed  int64  `json:"confirmed"`
	Unresolved int64  `json:"unresolved"`
}

// Group is a total by vehicle or kind.
type Group struct {
	Name   string `json:"name"`
	Amount int64  `json:"amount"`
	Count  int    `json:"count"`
}

// Result is the view.
type Result struct {
	Currency   string  `json:"currency"`
	From       string  `json:"from"`
	To         string  `json:"to"`
	Confirmed  int64   `json:"confirmed"`
	Unresolved int64   `json:"unresolved"`
	LeftOut    int     `json:"left_out"` // count (amounts may be in other currencies)
	Lines      []Line  `json:"lines"`    // confirmed, each cost once
	Pending    []Pair  `json:"pending"`  // unresolved
	Decided    []Pair  `json:"decided"`  // reviewed (same / separate)
	Excluded   []Line  `json:"excluded"` // left out, with Note = why
	Months     []Month `json:"months"`
	ByVehicle  []Group `json:"by_vehicle"`
	ByKind     []Group `json:"by_kind"`
	// What the confirmed total is made of.
	Parts struct {
		GarageAndMoney int `json:"garage_and_money"` // shared id
		GarageOnly     int `json:"garage_only"`
		MoneyOnly      int `json:"money_only"`
		SameByReview   int `json:"same_by_review"`
	} `json:"parts"`
	CarCategories []CategoryUse `json:"car_categories"`
}

// CategoryUse says which Money categories count as car costs and why.
type CategoryUse struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Chosen bool   `json:"chosen"` // the person's choice (else matched by name)
}

var (
	// as Garage picks categories when it books (pocket-homelab-garage money.go)
	carName  = regexp.MustCompile(`(?i)\bauto|\bcar\b|vozil|vehicle|automobil|garage|garaža`)
	fuelName = regexp.MustCompile(`(?i)gorivo|fuel|benzin|dizel|diesel|petrol|tank|punjenje|charging`)
)

// carCategories resolves the car categories (with their children).
func carCategories(in Input) (map[int64]bool, []CategoryUse) {
	byID := map[int64]intake.Category{}
	for _, c := range in.Categories {
		byID[c.ID] = c
	}
	set := map[int64]bool{}
	chosen := len(in.CarCategories) > 0
	if chosen {
		for _, id := range in.CarCategories {
			set[id] = true
		}
	} else {
		for _, c := range in.Categories {
			if c.Kind == "income" {
				continue
			}
			if carName.MatchString(c.Name) || fuelName.MatchString(c.Name) {
				set[c.ID] = true
			}
		}
	}
	// children of a car category are car categories
	for changed := true; changed; {
		changed = false
		for _, c := range in.Categories {
			if !set[c.ID] && c.ParentID != 0 && set[c.ParentID] {
				set[c.ID], changed = true, true
			}
		}
	}
	var use []CategoryUse
	for id := range set {
		c, ok := byID[id]
		if !ok {
			continue
		}
		name := c.Name
		if p, ok := byID[c.ParentID]; ok {
			name = p.Name + " › " + c.Name
		}
		use = append(use, CategoryUse{ID: id, Name: name, Chosen: chosen})
	}
	sort.Slice(use, func(i, j int) bool { return use[i].Name < use[j].Name })
	return set, use
}

func txID(t intake.Tx) int64 {
	n, _ := strconv.ParseInt(strings.TrimPrefix(t.RecordID, "tx:"), 10, 64)
	return n
}

// Compute builds the view.
func Compute(in Input) *Result {
	r := &Result{From: in.From, To: in.To, Lines: []Line{}, Pending: []Pair{}, Decided: []Pair{}, Excluded: []Line{}, Months: []Month{}, ByVehicle: []Group{}, ByKind: []Group{}}
	r.Currency = strings.ToUpper(in.HomeCurrency)
	if r.Currency == "" {
		count := map[string]int{}
		for _, c := range in.Costs {
			count[c.Currency]++
		}
		best := 0
		for cur, n := range count {
			if cur != "" && (n > best || (n == best && cur < r.Currency)) {
				r.Currency, best = cur, n
			}
		}
	}
	if r.Currency == "" {
		r.Currency = "EUR"
	}
	cats, use := carCategories(in)
	r.CarCategories = use
	if r.CarCategories == nil {
		r.CarCategories = []CategoryUse{}
	}
	inRange := func(d string) bool {
		return d != "" && (in.From == "" || d >= in.From) && (in.To == "" || d <= in.To)
	}

	// ---- lines ----
	gLine := func(c intake.Cost) (Line, bool, string) {
		l := Line{Key: "garage:" + c.RecordID, App: "garage", RecordID: c.RecordID, Date: c.Date, Title: c.Title, Vehicle: c.Vehicle, Kind: c.Kind,
			Detail: "Garage · " + c.Vehicle, URL: join(in.GarageURL, c.Path)}
		if c.Currency != r.Currency {
			l.Original = money(c.Amount, c.Currency)
		}
		switch {
		case c.Date == "":
			return l, false, "no date"
		case c.Currency != r.Currency:
			return l, false, fmt.Sprintf("in %s; totals are in %s and Garage gives no %s amount", orUnknown(c.Currency), r.Currency, r.Currency)
		}
		l.Amount = c.Amount
		return l, true, ""
	}
	tLine := func(t intake.Tx) (Line, bool, string) {
		title := firstNonEmpty(t.Description, t.Payee, "Transaction")
		l := Line{Key: "money:" + t.RecordID, App: "money", RecordID: t.RecordID, Date: t.Date, Title: title, Kind: "money",
			Detail: strings.TrimSpace("Money · " + firstNonEmpty(t.Category, "no category")), URL: join(in.MoneyURL, t.Path)}
		if t.Payee != "" && t.Payee != title {
			l.Detail += " · " + t.Payee
		}
		amt := t.Amount
		if t.Currency != r.Currency {
			l.Original = money(t.Amount, t.Currency)
			if in.HomeCurrency != "" && strings.EqualFold(in.HomeCurrency, r.Currency) && t.AmountHome != 0 {
				amt = t.AmountHome
			} else {
				return l, false, fmt.Sprintf("in %s; totals are in %s and Money has no %s amount for it", orUnknown(t.Currency), r.Currency, r.Currency)
			}
		}
		if t.Date == "" {
			return l, false, "no date"
		}
		l.Amount = amt
		return l, true, ""
	}

	// ---- shared ids ----
	txByID := map[int64]int{}
	for i, t := range in.Txs {
		txByID[txID(t)] = i
	}
	costByRec := map[string]int{}
	for i, c := range in.Costs {
		costByRec[c.RecordID] = i
	}
	linkedTx := map[int]int{} // tx index → cost index
	linkedCost := map[int]int{}
	for i, c := range in.Costs {
		if c.MoneyTxID != 0 {
			if j, ok := txByID[c.MoneyTxID]; ok {
				if _, taken := linkedTx[j]; !taken {
					linkedTx[j], linkedCost[i] = i, j
				}
			}
		}
	}
	for j, t := range in.Txs {
		if _, ok := linkedTx[j]; ok || t.Source != "garage" || t.ExternalID == "" {
			continue
		}
		if i, ok := costByRec[t.ExternalID]; ok {
			if _, taken := linkedCost[i]; !taken {
				linkedTx[j], linkedCost[i] = i, j
			}
		}
	}

	// ---- Garage costs (with their Money twin when they share an id) ----
	gLines := map[int]Line{}
	for i, c := range in.Costs {
		l, ok, why := gLine(c)
		if !ok {
			if c.Date == "" || inRange(c.Date) {
				l.Note = why
				r.Excluded = append(r.Excluded, l)
			}
			continue
		}
		if !inRange(c.Date) {
			continue
		}
		if j, ok := linkedCost[i]; ok {
			tw, _, _ := tLine(in.Txs[j])
			tw.Note = "same cost in Money (they share an id), counted once"
			l.With = []Line{tw}
			l.Note = "in Garage and Money"
			r.Parts.GarageAndMoney++
		} else {
			if c.MoneyTxID != 0 {
				l.Note = "Garage points to a Money transaction that is not in Money any more"
			}
			r.Parts.GarageOnly++
		}
		gLines[i] = l
	}

	// ---- Money expenses in car categories (or booked by Garage) ----
	byDayAmount := map[string][]int{} // "date|amount" → cost indexes with a line
	for i, l := range gLines {
		k := l.Date + "|" + strconv.FormatInt(l.Amount, 10)
		byDayAmount[k] = append(byDayAmount[k], i)
	}
	for k := range byDayAmount {
		sort.Ints(byDayAmount[k])
	}
	paired := map[int]bool{} // cost index already offered as someone's twin
	var extra []Line         // money lines confirmed on their own
	for j, t := range in.Txs {
		if _, ok := linkedTx[j]; ok {
			continue // counted with its Garage record
		}
		inScope := t.Source == "garage" || (t.Kind == "expense" && cats[t.CategoryID])
		if !inScope {
			continue
		}
		l, ok, why := tLine(t)
		if !ok {
			if t.Date == "" || inRange(t.Date) {
				l.Note = why
				r.Excluded = append(r.Excluded, l)
			}
			continue
		}
		if !inRange(t.Date) {
			continue
		}
		// same day and same amount as a Garage cost, but no shared id
		var twin = -1
		for _, i := range byDayAmount[l.Date+"|"+strconv.FormatInt(l.Amount, 10)] {
			if !paired[i] {
				twin = i
				break
			}
		}
		if twin < 0 {
			if t.Source == "garage" {
				l.Note = "booked by Garage, but the Garage record is gone"
			}
			extra = append(extra, l)
			r.Parts.MoneyOnly++
			continue
		}
		paired[twin] = true
		g := gLines[twin]
		g.With = nil
		key := PairKey(g.Key, l.Key)
		p := Pair{Key: key, Garage: g, Money: l, Amount: l.Amount, Outcome: in.Decisions[key]}
		switch p.Outcome {
		case Same:
			gl := gLines[twin]
			tw := l
			tw.Note = "you said this is the same cost as the Garage record, counted once"
			if len(gl.With) == 0 {
				gl.Note = "in Garage and Money (by your review)"
			} else {
				gl.Note = "in Garage and Money; one more Money transaction is the same cost (by your review)"
			}
			gl.With = append(gl.With, tw)
			gLines[twin] = gl
			r.Parts.SameByReview++
			r.Decided = append(r.Decided, p)
		case Separate:
			l.Note = "a separate cost (by your review)"
			extra = append(extra, l)
			r.Parts.MoneyOnly++
			r.Decided = append(r.Decided, p)
		default:
			p.Outcome = ""
			r.Pending = append(r.Pending, p)
			r.Unresolved += p.Amount
		}
	}

	// ---- totals ----
	for _, l := range gLines {
		r.Lines = append(r.Lines, l)
	}
	r.Lines = append(r.Lines, extra...)
	sort.Slice(r.Lines, func(i, j int) bool {
		if r.Lines[i].Date != r.Lines[j].Date {
			return r.Lines[i].Date > r.Lines[j].Date
		}
		return r.Lines[i].Key < r.Lines[j].Key
	})
	months := map[string]*Month{}
	month := func(d string) *Month {
		m := d[:7]
		if months[m] == nil {
			months[m] = &Month{Month: m}
		}
		return months[m]
	}
	veh := map[string]*Group{}
	kind := map[string]*Group{}
	for _, l := range r.Lines {
		r.Confirmed += l.Amount
		month(l.Date).Confirmed += l.Amount
		vn := l.Vehicle
		if vn == "" {
			vn = "Only in Money"
		}
		if veh[vn] == nil {
			veh[vn] = &Group{Name: vn}
		}
		veh[vn].Amount += l.Amount
		veh[vn].Count++
		kn := kindName(l.Kind)
		if kind[kn] == nil {
			kind[kn] = &Group{Name: kn}
		}
		kind[kn].Amount += l.Amount
		kind[kn].Count++
	}
	for _, p := range r.Pending {
		month(p.Money.Date).Unresolved += p.Amount
	}
	for _, m := range months {
		r.Months = append(r.Months, *m)
	}
	sort.Slice(r.Months, func(i, j int) bool { return r.Months[i].Month < r.Months[j].Month })
	for _, g := range veh {
		r.ByVehicle = append(r.ByVehicle, *g)
	}
	for _, g := range kind {
		r.ByKind = append(r.ByKind, *g)
	}
	byAmount := func(g []Group) {
		sort.Slice(g, func(i, j int) bool {
			if g[i].Amount != g[j].Amount {
				return g[i].Amount > g[j].Amount
			}
			return g[i].Name < g[j].Name
		})
	}
	byAmount(r.ByVehicle)
	byAmount(r.ByKind)
	sort.Slice(r.Pending, func(i, j int) bool { return r.Pending[i].Money.Date > r.Pending[j].Money.Date })
	sort.Slice(r.Decided, func(i, j int) bool { return r.Decided[i].Money.Date > r.Decided[j].Money.Date })
	sort.Slice(r.Excluded, func(i, j int) bool { return r.Excluded[i].Key < r.Excluded[j].Key })
	r.LeftOut = len(r.Excluded)
	return r
}

// PairKey is the order-independent key of a possible duplicate.
func PairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "|" + b
}

func kindName(k string) string {
	switch k {
	case "fuel":
		return "Fuel and charging"
	case "service":
		return "Service"
	case "repair":
		return "Repairs"
	case "upgrade":
		return "Upgrades"
	case "expense":
		return "Other car expenses"
	case "money":
		return "Only in Money"
	}
	return "Other"
}

func join(base, path string) string {
	if path == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + path
}

func money(amount int64, cur string) string {
	neg := amount < 0
	if neg {
		amount = -amount
	}
	s := fmt.Sprintf("%d.%02d %s", amount/100, amount%100, orUnknown(cur))
	if neg {
		s = "-" + s
	}
	return s
}

func orUnknown(c string) string {
	if c == "" {
		return "an unknown currency"
	}
	return c
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// KindName is the name a kind of cost is shown under.
func KindName(k string) string { return kindName(k) }
