// Package projecteco is the second cross-app analysis: what client work
// earns, from Pocket Time and Pocket Invoicing. It reads the built-in models'
// work_sessions (one row per session, counted once across both apps) and
// invoices_base (one row per invoice, in the base currency, with the hours
// billed on it summed first), applies the person's reviews and the date
// range, and splits every total into confirmed, unresolved and left out.
// The counting rules are declared in package measure (hours_worked,
// invoiced, paid, effective_rate).
package projecteco

import (
	"fmt"
	"sort"
	"strings"
)

// Outcomes of a review.
const (
	Same     = "same"
	Separate = "separate"
)

// Session is one row of work_sessions.
type Session struct {
	Session    string `json:"session"` // "invoicing:time:7" | "time:entry:12"
	App        string `json:"app"`
	RecordID   string `json:"record_id"`
	Date       string `json:"date"`
	Path       string `json:"path"`
	Title      string `json:"title"`
	Project    string `json:"project"`
	ProjectID  int64  `json:"project_id"`
	ClientID   string `json:"client_id"`
	Client     string `json:"client"`
	TimeClient string `json:"time_client"`
	Minutes    int64  `json:"minutes"`
	Billable   bool   `json:"billable"`
	InvoiceID  string `json:"invoice_id"`
	AlsoIn     string `json:"also_in"`
	Source     string `json:"source"`
	LeftOut    string `json:"left_out"`
}

// Invoice is one row of invoices_base.
type Invoice struct {
	RecordID     string  `json:"record_id"`
	Date         string  `json:"date"`
	Path         string  `json:"path"`
	Number       string  `json:"number"`
	ClientID     string  `json:"client_id"`
	Client       string  `json:"client"`
	Status       string  `json:"status"`
	Currency     string  `json:"currency"`
	ExchangeRate float64 `json:"exchange_rate"`
	Net          int64   `json:"net"`
	Total        int64   `json:"total"`
	Paid         int64   `json:"paid"`
	NetBase      int64   `json:"net_base"`
	TotalBase    int64   `json:"total_base"`
	PaidBase     int64   `json:"paid_base"`
	Minutes      int64   `json:"minutes"`
	Sessions     int64   `json:"sessions"`
	LineHours    float64 `json:"line_hours"`
	LeftOut      string  `json:"left_out"`
}

// Client is one Invoicing client.
type Client struct {
	RecordID string `json:"record_id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Archived bool   `json:"archived"`
	Path     string `json:"path"`
}

// Project is one Pocket Time project with the person's choice of client.
type Project struct {
	RecordID     string `json:"record_id"`
	ProjectID    int64  `json:"project_id"`
	Name         string `json:"name"`
	TimeClient   string `json:"time_client"`
	Billable     bool   `json:"billable"`
	Archived     bool   `json:"archived"`
	Path         string `json:"path"`
	Chosen       string `json:"chosen"` // "" | "none" | "client:3"
	Suggested    string `json:"suggested"`
	SuggestedWhy string `json:"suggested_why"`
}

// Input is everything the view reads.
type Input struct {
	From, To      string
	Sessions      []Session
	Invoices      []Invoice
	Clients       []Client
	Projects      []Project
	Currency      string // Invoicing's base currency
	TimeURL       string
	InvoicingURL  string
	Decisions     map[string]string
	HaveTime      bool
	HaveInvoicing bool
}

// Line is a session as the view lists it.
type Line struct {
	Key     string `json:"key"`
	App     string `json:"app"`
	Date    string `json:"date"`
	Title   string `json:"title"`
	Detail  string `json:"detail"`
	Client  string `json:"client"`
	Project string `json:"project"`
	Minutes int64  `json:"minutes"`
	Billed  string `json:"billed,omitempty"` // invoice number it was billed on
	URL     string `json:"url"`
	Note    string `json:"note,omitempty"`
	With    []Line `json:"with,omitempty"`
}

// InvoiceLine is an invoice as the view lists it.
type InvoiceLine struct {
	Key      string `json:"key"`
	Number   string `json:"number"`
	Date     string `json:"date"`
	Client   string `json:"client"`
	Status   string `json:"status"`
	Net      int64  `json:"net"`   // base currency
	Gross    int64  `json:"gross"` // with tax, base currency
	Paid     int64  `json:"paid"`
	Original string `json:"original,omitempty"` // in its own currency when not the base
	Minutes  int64  `json:"minutes"`            // of the sessions billed on it (all of them, whatever their date)
	Sessions int64  `json:"sessions"`
	Rate     int64  `json:"rate"` // net per hour billed (0 = no sessions billed on it)
	URL      string `json:"url"`
	Note     string `json:"note,omitempty"`
}

// Pair is a possible duplicate session waiting for the person.
type Pair struct {
	Key       string `json:"key"`
	Time      Line   `json:"time"`
	Invoicing Line   `json:"invoicing"`
	Minutes   int64  `json:"minutes"`
	Outcome   string `json:"outcome"`
}

// ClientRow is one client's (or one client-less Time project's) totals.
type ClientRow struct {
	Key       string  `json:"key"`
	Name      string  `json:"name"`
	URL       string  `json:"url"`
	NoClient  bool    `json:"no_client,omitempty"` // a Time project with no client chosen
	Minutes   int64   `json:"minutes"`
	Billed    int64   `json:"billed_minutes"`
	Unbilled  int64   `json:"unbilled_minutes"` // billable, not on an invoice yet
	Invoiced  int64   `json:"invoiced"`
	Gross     int64   `json:"gross"`
	Paid      int64   `json:"paid"`
	Invoices  int     `json:"invoices"`
	Sessions  int     `json:"sessions"`
	Rate      int64   `json:"rate"`
	RateBasis int64   `json:"rate_minutes"` // the billed minutes the rate is over
	Projects  []Group `json:"projects"`
	rateNet   int64
}

// Group is a named sum of minutes.
type Group struct {
	Name    string `json:"name"`
	Minutes int64  `json:"minutes"`
}

// Month is one month's totals.
type Month struct {
	Month      string `json:"month"`
	Minutes    int64  `json:"minutes"`
	Unresolved int64  `json:"unresolved"`
	Invoiced   int64  `json:"invoiced"`
	Paid       int64  `json:"paid"`
}

// ProjectRow is a Time project for the client picker.
type ProjectRow struct {
	Project
	Minutes  int64  `json:"minutes"`
	Sessions int    `json:"sessions"`
	Client   string `json:"client"` // the chosen client's name
}

// Result is the view.
type Result struct {
	Currency string `json:"currency"`
	From     string `json:"from"`
	To       string `json:"to"`

	Minutes           int64 `json:"minutes"`            // confirmed, each session once
	UnresolvedMinutes int64 `json:"unresolved_minutes"` // possible duplicates, not in Minutes
	BilledMinutes     int64 `json:"billed_minutes"`
	UnbilledMinutes   int64 `json:"unbilled_minutes"`
	Invoiced          int64 `json:"invoiced"` // net, base currency
	Gross             int64 `json:"gross"`
	Paid              int64 `json:"paid"`
	Outstanding       int64 `json:"outstanding"`
	Rate              int64 `json:"rate"`         // per hour billed
	RateMinutes       int64 `json:"rate_minutes"` // the minutes it is over
	RateInvoiced      int64 `json:"rate_invoiced"`
	LeftOut           int   `json:"left_out"`
	OtherMinutes      int64 `json:"other_minutes"` // Time with no client and not billable: not client work
	OtherSessions     int   `json:"other_sessions"`

	Clients  []ClientRow   `json:"clients"`
	Invoices []InvoiceLine `json:"invoices"`
	Lines    []Line        `json:"lines"`
	Pending  []Pair        `json:"pending"`
	Decided  []Pair        `json:"decided"`
	Excluded []Line        `json:"excluded"`
	ExclInv  []InvoiceLine `json:"excluded_invoices"`
	Months   []Month       `json:"months"`
	Projects []ProjectRow  `json:"projects"`
	Parts    struct {
		InBoth        int `json:"in_both"`
		InvoicingOnly int `json:"invoicing_only"`
		TimeOnly      int `json:"time_only"`
		SameByReview  int `json:"same_by_review"`
	} `json:"parts"`
}

// PairKey is the order-independent key of a possible duplicate.
func PairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "|" + b
}

// Compute builds the view.
func Compute(in Input) *Result {
	r := &Result{Currency: strings.ToUpper(in.Currency), From: in.From, To: in.To, Clients: []ClientRow{}, Invoices: []InvoiceLine{}, Lines: []Line{},
		Pending: []Pair{}, Decided: []Pair{}, Excluded: []Line{}, ExclInv: []InvoiceLine{}, Months: []Month{}, Projects: []ProjectRow{}}
	if r.Currency == "" {
		r.Currency = "EUR"
	}
	inRange := func(d string) bool {
		return d != "" && (in.From == "" || d >= in.From) && (in.To == "" || d <= in.To)
	}
	clientName := map[string]Client{}
	for _, c := range in.Clients {
		clientName[c.RecordID] = c
	}
	invByID := map[string]Invoice{}
	for _, v := range in.Invoices {
		invByID[v.RecordID] = v
	}
	projByID := map[int64]Project{}
	for _, p := range in.Projects {
		projByID[p.ProjectID] = p
	}
	url := func(app, path string) string {
		base := in.InvoicingURL
		if app == "time" {
			base = in.TimeURL
		}
		if path == "" {
			return ""
		}
		return strings.TrimRight(base, "/") + path
	}
	line := func(s Session) Line {
		l := Line{Key: s.Session, App: s.App, Date: s.Date, Title: s.Title, Client: s.Client, Project: s.Project, Minutes: s.Minutes, URL: url(s.App, s.Path)}
		if s.App == "time" {
			l.Detail = "Pocket Time"
		} else {
			l.Detail = "Invoicing"
		}
		if s.Project != "" {
			l.Detail += " · " + s.Project
		}
		if s.InvoiceID != "" {
			if v, ok := invByID[s.InvoiceID]; ok {
				l.Billed = v.Number
			}
		}
		return l
	}

	// ---- possible duplicates: a Time entry and an Invoicing entry on the
	// same day with the same length and no shared id ----
	byDay := map[string][]int{}
	for i, s := range in.Sessions {
		if s.App == "invoicing" && s.AlsoIn == "" && s.LeftOut == "" {
			byDay[s.Date] = append(byDay[s.Date], i)
		}
	}
	for k := range byDay {
		sort.Slice(byDay[k], func(a, b int) bool { return in.Sessions[byDay[k][a]].Session < in.Sessions[byDay[k][b]].Session })
	}
	taken := map[int]bool{}
	twinOf := map[int]int{} // time session index → invoicing session index
	order := make([]int, 0, len(in.Sessions))
	for i := range in.Sessions {
		order = append(order, i)
	}
	sort.Slice(order, func(a, b int) bool { return in.Sessions[order[a]].Session < in.Sessions[order[b]].Session })
	for _, i := range order {
		s := in.Sessions[i]
		if s.App != "time" || s.LeftOut != "" || (s.ClientID == "" && !s.Billable) {
			continue
		}
		for _, j := range byDay[s.Date] {
			v := in.Sessions[j]
			if taken[j] || abs(v.Minutes-s.Minutes) > 1 || (s.ClientID != "" && s.ClientID != v.ClientID) {
				continue
			}
			taken[j], twinOf[i] = true, j
			break
		}
	}

	// ---- sessions ----
	clients := map[string]*ClientRow{}
	row := func(s Session) *ClientRow {
		key, name, link, none := s.ClientID, s.Client, "", false
		if key != "" {
			if c, ok := clientName[key]; ok {
				name, link = c.Name, url("invoicing", c.Path)
			}
		} else {
			key, none = fmt.Sprintf("project:%d", s.ProjectID), true
			name = strings.TrimSpace(s.Project)
			if name == "" {
				name = "No project"
			}
			name += " (Pocket Time, no client chosen)"
			if p, ok := projByID[s.ProjectID]; ok {
				link = url("time", p.Path)
			}
		}
		if clients[key] == nil {
			clients[key] = &ClientRow{Key: key, Name: firstNonEmpty(name, key), URL: link, NoClient: none}
		}
		return clients[key]
	}
	months := map[string]*Month{}
	month := func(d string) *Month {
		m := d[:7]
		if months[m] == nil {
			months[m] = &Month{Month: m}
		}
		return months[m]
	}
	projMin := map[int64]int64{}
	projN := map[int64]int{}
	sameWith := map[int][]Line{} // invoicing index → Time lines counted with it
	count := func(i int, l Line) {
		s := in.Sessions[i]
		c := row(s)
		c.Minutes += s.Minutes
		c.Sessions++
		if s.InvoiceID != "" {
			c.Billed += s.Minutes
			r.BilledMinutes += s.Minutes
		} else if s.Billable {
			c.Unbilled += s.Minutes
			r.UnbilledMinutes += s.Minutes
		}
		pn := firstNonEmpty(s.Project, "No project")
		found := false
		for k := range c.Projects {
			if c.Projects[k].Name == pn {
				c.Projects[k].Minutes += s.Minutes
				found = true
			}
		}
		if !found {
			c.Projects = append(c.Projects, Group{Name: pn, Minutes: s.Minutes})
		}
		r.Minutes += s.Minutes
		month(s.Date).Minutes += s.Minutes
		r.Lines = append(r.Lines, l)
	}
	// decisions first: a "same" Time session is counted with its twin
	for i, j := range twinOf {
		ts, vs := in.Sessions[i], in.Sessions[j]
		if in.Decisions[PairKey(ts.Session, vs.Session)] == Same {
			tl := line(ts)
			tl.Note = "you said this is the same session as the Invoicing entry, counted once"
			sameWith[j] = append(sameWith[j], tl)
		}
	}
	for i, s := range in.Sessions {
		if s.App == "time" && s.ProjectID != 0 && inRange(s.Date) && s.LeftOut == "" {
			projMin[s.ProjectID] += s.Minutes
			projN[s.ProjectID]++
		}
		if s.LeftOut != "" {
			if s.Date == "" || inRange(s.Date) {
				l := line(s)
				l.Note = s.LeftOut
				r.Excluded = append(r.Excluded, l)
			}
			continue
		}
		if !inRange(s.Date) {
			continue
		}
		if s.ClientID == "" && !s.Billable {
			r.OtherMinutes += s.Minutes
			r.OtherSessions++
			continue
		}
		l := line(s)
		if j, ok := twinOf[i]; ok {
			vs := in.Sessions[j]
			key := PairKey(s.Session, vs.Session)
			p := Pair{Key: key, Time: line(s), Invoicing: line(vs), Minutes: s.Minutes, Outcome: in.Decisions[key]}
			switch p.Outcome {
			case Same:
				r.Decided = append(r.Decided, p)
				continue // counted with its Invoicing twin
			case Separate:
				l.Note = "a separate session (by your review)"
				r.Decided = append(r.Decided, p)
			default:
				p.Outcome = ""
				r.Pending = append(r.Pending, p)
				r.UnresolvedMinutes += s.Minutes
				month(s.Date).Unresolved += s.Minutes
				continue
			}
		}
		switch {
		case s.AlsoIn != "":
			l.Note = "in Invoicing and Pocket Time (they share an id), counted once"
			l.With = []Line{{Key: s.AlsoIn, App: "time", Date: s.Date, Title: s.Title, Detail: "Pocket Time", Minutes: s.Minutes, URL: url("time", timePath(s.Date))}}
			r.Parts.InBoth++
		case s.App == "invoicing":
			r.Parts.InvoicingOnly++
		default:
			r.Parts.TimeOnly++
		}
		if w := sameWith[i]; len(w) > 0 {
			l.With = append(l.With, w...)
			r.Parts.SameByReview += len(w)
			if l.Note == "" {
				l.Note = "in Invoicing and Pocket Time (by your review)"
			}
		}
		count(i, l)
	}

	// ---- invoices ----
	rateNet, rateMin := int64(0), int64(0)
	for _, v := range in.Invoices {
		il := InvoiceLine{Key: "invoicing:" + v.RecordID, Number: v.Number, Date: v.Date, Client: v.Client, Status: v.Status, Net: v.NetBase, Gross: v.TotalBase,
			Paid: v.PaidBase, Minutes: v.Minutes, Sessions: v.Sessions, URL: url("invoicing", v.Path)}
		if !strings.EqualFold(v.Currency, r.Currency) {
			il.Original = money(v.Net, v.Currency)
			if v.ExchangeRate > 0 {
				il.Note = fmt.Sprintf("converted at %g (Invoicing's rate)", v.ExchangeRate)
			}
		}
		if v.LeftOut != "" {
			if v.Date == "" || inRange(v.Date) {
				il.Note = v.LeftOut
				r.ExclInv = append(r.ExclInv, il)
			}
			continue
		}
		if !inRange(v.Date) {
			continue
		}
		if v.Minutes > 0 {
			il.Rate = v.NetBase * 60 / v.Minutes
			rateNet += v.NetBase
			rateMin += v.Minutes
		}
		r.Invoices = append(r.Invoices, il)
		r.Invoiced += v.NetBase
		r.Gross += v.TotalBase
		r.Paid += v.PaidBase
		month(v.Date).Invoiced += v.NetBase
		month(v.Date).Paid += v.PaidBase
		c := clients[v.ClientID]
		if c == nil {
			name, link := v.Client, ""
			if cl, ok := clientName[v.ClientID]; ok {
				name, link = cl.Name, url("invoicing", cl.Path)
			}
			c = &ClientRow{Key: v.ClientID, Name: firstNonEmpty(name, v.ClientID), URL: link}
			clients[v.ClientID] = c
		}
		c.Invoiced += v.NetBase
		c.Gross += v.TotalBase
		c.Paid += v.PaidBase
		c.Invoices++
		if v.Minutes > 0 {
			c.rateNet += v.NetBase
			c.RateBasis += v.Minutes
		}
	}
	r.Outstanding = r.Gross - r.Paid
	r.RateMinutes, r.RateInvoiced = rateMin, rateNet
	if rateMin > 0 {
		r.Rate = rateNet * 60 / rateMin
	}

	// ---- groups, months, projects ----
	for _, c := range clients {
		if c.RateBasis > 0 {
			c.Rate = c.rateNet * 60 / c.RateBasis
		}
		sort.Slice(c.Projects, func(i, j int) bool { return c.Projects[i].Minutes > c.Projects[j].Minutes })
		if c.Projects == nil {
			c.Projects = []Group{}
		}
		r.Clients = append(r.Clients, *c)
	}
	sort.Slice(r.Clients, func(i, j int) bool {
		a, b := r.Clients[i], r.Clients[j]
		if a.NoClient != b.NoClient {
			return !a.NoClient
		}
		if a.Invoiced != b.Invoiced {
			return a.Invoiced > b.Invoiced
		}
		if a.Minutes != b.Minutes {
			return a.Minutes > b.Minutes
		}
		return a.Name < b.Name
	})
	for _, m := range months {
		r.Months = append(r.Months, *m)
	}
	sort.Slice(r.Months, func(i, j int) bool { return r.Months[i].Month < r.Months[j].Month })
	for _, p := range in.Projects {
		pr := ProjectRow{Project: p, Minutes: projMin[p.ProjectID], Sessions: projN[p.ProjectID]}
		if c, ok := clientName[p.Chosen]; ok {
			pr.Client = c.Name
		}
		if pr.Sessions == 0 && p.Chosen == "" && !p.Billable {
			continue
		}
		r.Projects = append(r.Projects, pr)
	}
	sort.Slice(r.Projects, func(i, j int) bool {
		if r.Projects[i].Minutes != r.Projects[j].Minutes {
			return r.Projects[i].Minutes > r.Projects[j].Minutes
		}
		return r.Projects[i].Name < r.Projects[j].Name
	})
	sort.Slice(r.Lines, func(i, j int) bool {
		if r.Lines[i].Date != r.Lines[j].Date {
			return r.Lines[i].Date > r.Lines[j].Date
		}
		return r.Lines[i].Key < r.Lines[j].Key
	})
	sort.Slice(r.Invoices, func(i, j int) bool {
		if r.Invoices[i].Date != r.Invoices[j].Date {
			return r.Invoices[i].Date > r.Invoices[j].Date
		}
		return r.Invoices[i].Key < r.Invoices[j].Key
	})
	sort.Slice(r.Pending, func(i, j int) bool { return r.Pending[i].Time.Date > r.Pending[j].Time.Date })
	sort.Slice(r.Decided, func(i, j int) bool { return r.Decided[i].Time.Date > r.Decided[j].Time.Date })
	sort.Slice(r.Excluded, func(i, j int) bool { return r.Excluded[i].Key < r.Excluded[j].Key })
	sort.Slice(r.ExclInv, func(i, j int) bool { return r.ExclInv[i].Key < r.ExclInv[j].Key })
	r.LeftOut = len(r.Excluded) + len(r.ExclInv)
	return r
}

func timePath(date string) string {
	if date == "" {
		return "/entries"
	}
	return "/entries?week=" + date
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func money(amount int64, cur string) string {
	neg := amount < 0
	if neg {
		amount = -amount
	}
	s := fmt.Sprintf("%d.%02d %s", amount/100, amount%100, cur)
	if neg {
		s = "-" + s
	}
	return s
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
