package server

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/carcost"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/match"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/projecteco"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/spend"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- the data quality loop ----
//
//	1. The confirm queue (Review): possible duplicates, one decision each.
//	2. The weekly cleanup: of everything waiting, the ten that move the
//	   totals most, a few of each kind, so a week's cleanup is minutes.
//	3. One field worth logging: the single missing field that would most
//	   improve the answers, with how much it would change and where to log it.
//	4. Every decision and correction is kept in SQLite and applied again on
//	   every rebuild (decisions, project_clients), and the weekly review says
//	   how many were made that week.

// cleanItem is one thing waiting for the person.
type cleanItem struct {
	Kind     string `json:"kind"` // car | money | work | project_client | match
	Key      string `json:"key"`  // the pair, or the project id
	Date     string `json:"date,omitempty"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Amount   int64  `json:"amount,omitempty"` // minor units of Currency
	Currency string `json:"currency,omitempty"`
	Minutes  int64  `json:"minutes,omitempty"`
	// what deciding it does to the totals, in words
	Stake string `json:"stake"`
	// links to the two records (pairs) or to the project
	URLs []string `json:"urls,omitempty"`
	// project_client: the suggestion to confirm
	ProjectID int64  `json:"project_id,omitempty"`
	ClientID  int64  `json:"client_id,omitempty"`
	Client    string `json:"client,omitempty"`
	weight    float64
}

// fieldTip is one missing field and what logging it would change.
type fieldTip struct {
	ID      string  `json:"id"`
	App     string  `json:"app"`
	AppName string  `json:"app_name"`
	Field   string  `json:"field"`
	Text    string  `json:"text"`
	Missing int     `json:"missing"`
	Of      int     `json:"of"`
	Share   float64 `json:"share"` // of the measure it affects (amount, minutes or records)
	Helps   string  `json:"helps"`
	URL     string  `json:"url,omitempty"` // the app
	score   float64
}

type quality struct {
	Cleanup  []cleanItem `json:"cleanup"`
	Waiting  int         `json:"waiting"`  // everything waiting, not only the ten
	Resolved int         `json:"resolved"` // decisions in the last 7 days
	Field    *fieldTip   `json:"field"`
	Also     []fieldTip  `json:"also"`
}

// GET /quality
func (s *Server) handleQuality(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	q, err := s.quality(ctx, u)
	if err != nil {
		s.fail(w, err, "quality")
		return
	}
	writeJSON(w, http.StatusOK, q)
}

func (s *Server) quality(ctx context.Context, u *store.User) (*quality, error) {
	q := &quality{Cleanup: []cleanItem{}, Also: []fieldTip{}}
	since := s.now().AddDate(0, 0, -7).UTC().Format(time.RFC3339Nano)
	q.Resolved, _ = s.store.DecisionsSince(ctx, u.ID, since)
	byKind := map[string][]cleanItem{}

	// car costs (Garage ↔ Money)
	if in, block, _, err := s.carInput(ctx, u, "", ""); err == nil && len(block) == 0 {
		res := carcost.Compute(*in)
		monthly := monthlyMedian(res.Months, func(m carcost.Month) int64 { return m.Confirmed })
		for _, p := range res.Pending {
			byKind["car"] = append(byKind["car"], cleanItem{Kind: "car", Key: p.Key, Date: p.Money.Date, Title: p.Garage.Title + " and " + p.Money.Title,
				Detail: "Garage and Money, the same day and amount, no shared id", Amount: p.Amount, Currency: res.Currency,
				Stake: "same: car costs stay as they are · separate: car costs go up by this amount", URLs: nonEmpty(p.Garage.URL, p.Money.URL),
				weight: share(p.Amount, monthly)})
		}
	} else if err != nil {
		return nil, err
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		return nil, err
	}
	defer ms.release()
	// Money with itself
	if ms.has("money") && ms.file("money_flow") != "" {
		c, _, err := s.counted(ctx, u, ms)
		if err != nil {
			return nil, err
		}
		cur := ms.meta["money"].HomeCurrency
		var vals []int64
		for _, t := range spend.MonthTotals(c.Confirmed) {
			if t.Expense > 0 {
				vals = append(vals, t.Expense)
			}
		}
		monthly := medianOf(vals)
		for _, p := range c.Pending {
			byKind["money"] = append(byKind["money"], cleanItem{Kind: "money", Key: p.Key, Date: p.Date, Title: p.First.Title,
				Detail: "two Money transactions, the same day, amount and payee", Amount: p.Amount, Currency: cur,
				Stake: "same: counted once (as now) · separate: " + p.Kind + " goes up by this amount", URLs: nonEmpty(p.First.URL, p.Second.URL),
				weight: share(p.Amount, monthly)})
		}
	}
	// work sessions and which client a project is for
	if ms.has("invoicing") && ms.file("work_sessions") != "" {
		if pin, err := s.projectInput(ctx, u, ms, "", ""); err == nil {
			res := projecteco.Compute(*pin)
			monthly := monthlyMedian(res.Months, func(m projecteco.Month) int64 { return m.Minutes })
			for _, p := range res.Pending {
				byKind["work"] = append(byKind["work"], cleanItem{Kind: "work", Key: p.Key, Date: p.Invoicing.Date, Title: firstNonEmpty(p.Invoicing.Title, p.Invoicing.Project, "Work session"),
					Detail: "Pocket Time and Invoicing, the same day and length, no shared id", Minutes: p.Minutes,
					Stake: "same: hours stay as they are · separate: hours go up by this much", URLs: nonEmpty(p.Time.URL, p.Invoicing.URL),
					weight: share(p.Minutes, monthly)})
			}
			minutes := map[int64]int64{}
			var total int64
			for _, l := range res.Lines {
				total += l.Minutes
			}
			for _, pr := range res.Projects {
				minutes[pr.ProjectID] = pr.Minutes
			}
			names := map[string]string{}
			for _, c := range pin.Clients {
				names[c.RecordID] = c.Name
			}
			for _, pr := range pin.Projects {
				if pr.Chosen != "" || pr.Suggested == "" || pr.Archived {
					continue
				}
				cid, _ := strconv.ParseInt(strings.TrimPrefix(pr.Suggested, "client:"), 10, 64)
				byKind["project_client"] = append(byKind["project_client"], cleanItem{Kind: "project_client", Key: "project:" + strconv.FormatInt(pr.ProjectID, 10),
					Title: pr.Name, Detail: "Is it for " + firstNonEmpty(names[pr.Suggested], pr.Suggested) + "? Suggested: " + pr.SuggestedWhy + ".",
					Minutes: minutes[pr.ProjectID], ProjectID: pr.ProjectID, ClientID: cid, Client: names[pr.Suggested],
					Stake: "its hours count for that client's rate once you confirm", weight: share(minutes[pr.ProjectID], maxI(total, 1)) + 0.01})
			}
		}
	}
	// the same place, person or thing in two apps? (fuzzy links)
	if dec, err := s.matchDecisions(ctx, u.ID); err == nil {
		for _, class := range match.Classes {
			mc := s.matchesOf(ctx, u, ms, class, dec)
			for _, it := range mc.Pending {
				n := it.A.Records + it.B.Records
				byKind["match"] = append(byKind["match"], cleanItem{Kind: "match", Key: it.Pair, Title: it.A.Name + " and " + it.B.Name,
					Detail: "the same " + class + "? In " + firstNonEmpty(it.A.AppName, it.A.App) + " and " + firstNonEmpty(it.B.AppName, it.B.App) + ": " + it.Reason,
					Stake:  fmt.Sprintf("same: their %d records count as one %s · different: they stay apart", n, class), URLs: nonEmpty(it.A.URL, it.B.URL),
					// the least certain first, then the ones that name the most records
					weight: 0.02*math.Min(1, float64(n)/20) + 0.01*(1-math.Abs(it.Score-0.8))})
			}
		}
	}
	for k := range byKind {
		sort.SliceStable(byKind[k], func(i, j int) bool { return byKind[k][i].weight > byKind[k][j].weight })
		q.Waiting += len(byKind[k])
	}
	q.Cleanup = pickCleanup(byKind, 10)

	tips := s.fieldTips(ctx, ms)
	if len(tips) > 0 {
		q.Field = &tips[0]
		if len(tips) > 1 {
			q.Also = tips[1:min(len(tips), 4)]
		}
	}
	return q, nil
}

// pickCleanup takes up to n items, the heaviest of each kind in turn, so a
// week's cleanup has a few of every kind waiting.
func pickCleanup(byKind map[string][]cleanItem, n int) []cleanItem {
	out := []cleanItem{}
	kinds := []string{"car", "money", "work", "project_client", "match"}
	for i := 0; len(out) < n; i++ {
		added := false
		for _, k := range kinds {
			if i < len(byKind[k]) && len(out) < n {
				out = append(out, byKind[k][i])
				added = true
			}
		}
		if !added {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].weight > out[j].weight })
	return out
}

// fieldTips are the missing fields worth logging, the one that would help
// most first. Each looks at the last six months of one app, and only a
// field missing from at least 3 records and 5 % of what it affects counts.
func (s *Server) fieldTips(ctx context.Context, ms *modelState) []fieldTip {
	since := s.now().AddDate(0, -6, 0).Format("2006-01-02")
	var out []fieldTip
	q := func(file, sql string, args ...any) (int, int, float64) {
		if file == "" {
			return 0, 0, 0
		}
		var missing, of int
		var sh float64
		row := s.lake.DB().QueryRowContext(ctx, strings.ReplaceAll(sql, "$F", "read_parquet("+lake.Lit(file)+")"), args...)
		if err := row.Scan(&missing, &of, &sh); err != nil {
			s.log.Debug("field tip", "err", err)
			return 0, 0, 0
		}
		return missing, of, sh
	}
	add := func(id, app, field, helps, text string, weight float64, missing, of int, sh float64) {
		if missing < 3 || of == 0 || sh < 0.05 {
			return
		}
		out = append(out, fieldTip{ID: id, App: app, AppName: appName(app), Field: field, Missing: missing, Of: of, Share: math.Round(sh*1000) / 1000,
			Helps: helps, Text: text, URL: ms.meta[app].PublicURL, score: sh * weight})
	}
	pct := func(v float64) string { return strconv.Itoa(int(math.Round(v*100))) + " %" }
	if ms.has("money") {
		m, of, sh := q(ms.file("money_flow"), `SELECT count(*) FILTER (WHERE category_id = 0 OR category = ''), count(*),
			coalesce(sum(amount_home) FILTER (WHERE category_id = 0 OR category = '') / nullif(sum(amount_home), 0), 0)
			FROM $F WHERE kind = 'expense' AND left_out = '' AND date >= ?`, since)
		add("money_category", "money", "category", "the cash-flow forecast and unusual spending",
			fmt.Sprintf("Give Money expenses a category: %d of %d expenses in the last six months (%s of the spending) have none, so the forecast and unusual spending can only file them under \"No category\".", m, of, pct(sh)), 1, m, of, sh)
		m, of, sh = q(ms.file("money_flow"), `SELECT count(*) FILTER (WHERE left_out LIKE 'in % with no amount in %'), count(*),
			count(*) FILTER (WHERE left_out LIKE 'in % with no amount in %') / nullif(count(*), 0)
			FROM $F WHERE kind IN ('income', 'expense') AND date >= ?`, since)
		add("money_home_amount", "money", "amount in the home currency", "every Money total",
			fmt.Sprintf("Give Money transactions in another currency their amount in your home currency: %d of %d transactions in the last six months (%s) have none, so they are left out of every total.", m, of, pct(sh)), 1, m, of, sh)
		m, of, sh = q(ms.file("money_flow"), `SELECT count(*) FILTER (WHERE payee = ''), count(*), count(*) FILTER (WHERE payee = '') / nullif(count(*), 0)
			FROM $F WHERE kind = 'expense' AND left_out = '' AND date >= ?`, since)
		add("money_payee", "money", "payee", "unusual spending (a regular payment is told by its payee) and possible duplicates",
			fmt.Sprintf("Give Money expenses a payee: %d of %d expenses in the last six months (%s) have none, so a regular payment cannot be told from an unusual one.", m, of, pct(sh)), 0.4, m, of, sh)
	}
	if ms.has("invoicing") && ms.has("time") {
		m, of, sh := q(ms.file("work_sessions"), `SELECT count(*) FILTER (WHERE client_id = ''), count(*),
			coalesce(sum(minutes) FILTER (WHERE client_id = '') / nullif(sum(minutes), 0), 0)
			FROM $F WHERE left_out = '' AND date >= ? AND (billable OR client_id <> '')`, since)
		add("work_client", "time", "project with a client", "project economics (hours and the rate per client)",
			fmt.Sprintf("Give billable Pocket Time entries a project with a client: %d of %d sessions in the last six months (%s of the hours) have no client, so their hours are in no client's rate.", m, of, pct(sh)), 0.9, m, of, sh)
	}
	if ms.has("invoicing") {
		m, of, sh := q(ms.file("invoices_base"), `SELECT count(*) FILTER (WHERE left_out LIKE 'in % with no exchange rate%'), count(*),
			count(*) FILTER (WHERE left_out LIKE 'in % with no exchange rate%') / nullif(count(*), 0)
			FROM $F WHERE status NOT IN ('draft', 'cancelled') AND date >= ?`, since)
		add("invoice_rate", "invoicing", "exchange rate", "invoiced, paid and the rate",
			fmt.Sprintf("Give invoices in another currency their exchange rate: %d of %d invoices in the last six months (%s) have none, so they are left out of what you invoiced.", m, of, pct(sh)), 1, m, of, sh)
	}
	if ms.has("places") {
		m, of, sh := q(ms.file("app_places"), `SELECT count(*) FILTER (WHERE grp2 = ''), count(*), count(*) FILTER (WHERE grp2 = '') / nullif(count(*), 0)
			FROM $F WHERE left_out = '' AND date >= ?`, since)
		add("places_city", "places", "city", "the weather on a day away and the cities in unusual spending",
			fmt.Sprintf("Give Places visits a city: %d of %d visits in the last six months (%s) have none, so a day away cannot be told and its weather is the weather at home.", m, of, pct(sh)), 0.5, m, of, sh)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	return out
}

// ---- small helpers ----

func monthlyMedian[T any](months []T, v func(T) int64) int64 {
	var vals []int64
	for _, m := range months {
		if x := v(m); x > 0 {
			vals = append(vals, x)
		}
	}
	return medianOf(vals)
}

func medianOf(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]int64(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// share is a against a typical month (1 when there is no month to compare).
func share(a, monthly int64) float64 {
	if monthly <= 0 {
		return 1
	}
	return float64(a) / float64(monthly)
}

func maxI(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func nonEmpty(v ...string) []string {
	out := []string{}
	for _, s := range v {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
