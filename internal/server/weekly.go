package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-core/sdk/appkit"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/ai"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/spend"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
)

// ---- the weekly review ----
//
// An optional note written into Pocket Notes once a week. It is off until
// the person approves it, and the approval names the destination (Pocket
// Notes, through the Core link Insights → Notes with the one scope
// pocket:capture: it can add a new note, nothing else), the schedule (a
// day and a time) and the apps it may read, each at its tier then.
//
// Pocket Notes is Tier A (AI may read it in detail), so the note carries
// Tier A data only: an app at Tier B or C, a table built partly from one
// (its tier travels along the model graph), and an app the approval does
// not name are left out, and the note says so. A wider scope (a new app, a
// tier loosened since) is not written until the person approves again.
//
// It is made of the same fixed measures and counting rules as everything
// else (confirmed totals, with what waits for review and what is left out
// named beside them), plus the data quality loop: what waits in Review,
// what was reviewed that week and one field worth logging. Every note sent
// is logged with where it landed and which apps' data it carried, and a
// link switched off later lists those notes, so they can be deleted there.

const (
	outWeekly = "weekly_review"
	destNotes = "notes"
)

var weekdays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"} // index = time.Weekday

var hhmm = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)

// parseSchedule reads "sun 18:00".
func parseSchedule(sch string) (time.Weekday, int, int, error) {
	parts := strings.Fields(sch)
	if len(parts) != 2 {
		return 0, 0, 0, errors.New(`the schedule is a day and a time: "sun 18:00"`)
	}
	if parts[0] == "daily" {
		// every day (the outputs that are not the weekly review)
		if m := hhmm.FindStringSubmatch(parts[1]); m != nil {
			h, _ := strconv.Atoi(m[1])
			mi, _ := strconv.Atoi(m[2])
			return everyDay, h, mi, nil
		}
		return 0, 0, 0, errors.New(`the schedule is "daily" and a time (HH:MM)`)
	}
	day := -1
	for i, d := range weekdays {
		if d == parts[0] {
			day = i
		}
	}
	m := hhmm.FindStringSubmatch(parts[1])
	if day < 0 || m == nil {
		return 0, 0, 0, errors.New(`the schedule is a day (sun, mon…) and a time (HH:MM)`)
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	return time.Weekday(day), h, mi, nil
}

// nextRun is the first time after `after` (local) the schedule names.
func nextRun(sch string, after time.Time) time.Time {
	day, h, m, err := parseSchedule(sch)
	if err != nil {
		return time.Time{}
	}
	after = after.Local()
	t := time.Date(after.Year(), after.Month(), after.Day(), h, m, 0, 0, time.Local)
	for i := 0; i < 8; i++ {
		if (day == everyDay || t.Weekday() == day) && t.After(after) {
			return t
		}
		t = t.AddDate(0, 0, 1)
	}
	return t
}

// everyDay is the weekday of a "daily HH:MM" schedule.
const everyDay = time.Weekday(-1)

func utcStamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// destState asks Core whether the person's link to Notes (pocket:capture)
// is on right now.
func (s *Server) destState(ctx context.Context, u *store.User) (bool, string) {
	if !s.links.Configured() {
		return false, "there is no Pocket Core on this box; Insights writes into other apps only through it"
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list, err := s.links.LinkStatus(c, u.Email, destNotes)
	if err != nil {
		return false, "Pocket Core did not answer: " + err.Error()
	}
	for _, l := range list {
		if l.Scope == core.ScopeCapture {
			if l.On {
				return true, ""
			}
			return false, firstNonEmpty(appkit.LinkReason("Insights", "Pocket Notes", l.State), l.State)
		}
	}
	return false, firstNonEmpty(appkit.LinkReason("Insights", "Pocket Notes", "not_declared"), "not declared")
}

// ---- what goes in ----

type scopeApp struct {
	App      string `json:"app"`
	Name     string `json:"name"`
	Tier     string `json:"tier"`
	Readable bool   `json:"readable"`
	Approved string `json:"approved,omitempty"` // its tier when approved ("" = not approved)
	Included bool   `json:"included"`
	Why      string `json:"why,omitempty"`
}

// weeklyScope decides app by app what the review may read now.
func weeklyScope(ms *modelState, chosen map[string]string, o *store.Output) []scopeApp {
	out := []scopeApp{}
	for _, a := range sourceApps {
		sa := scopeApp{App: a.slug, Name: a.name, Tier: tier.Of(a.slug, chosen), Readable: ms.has(a.slug)}
		if o != nil {
			sa.Approved = o.Apps[a.slug]
		}
		switch {
		case !sa.Readable:
			sa.Why = "not readable now: " + firstNonEmpty(blockedWhy(ms, a.slug), "not linked")
		case sa.Tier != tier.A:
			sa.Why = "Tier " + sa.Tier + ": never written into Pocket Notes, which AI may read in detail"
		case o != nil && sa.Approved == "":
			sa.Why = "not in what you approved: approve again to include it"
		case o != nil && sa.Approved != tier.A:
			sa.Why = "it was Tier " + sa.Approved + " when you approved; approve again to include it"
		default:
			sa.Included = true
		}
		out = append(out, sa)
	}
	return out
}

type weeklyReview struct {
	Title    string     `json:"title"`
	Markdown string     `json:"markdown"`
	From     string     `json:"from"`
	To       string     `json:"to"`
	Apps     []string   `json:"apps"` // whose data it carries
	Tier     string     `json:"tier"`
	Sections []string   `json:"sections"`
	Scope    []scopeApp `json:"scope"`
}

// buildWeekly writes the review of the 7 days ending on `end` (YYYY-MM-DD).
// It returns the revocation epoch of every app it read: a link switched off
// before the note is sent stops it.
func (s *Server) buildWeekly(ctx context.Context, u *store.User, o *store.Output, end string) (*weeklyReview, map[string]int64, error) {
	// the quality loop reads the models itself: before holding them here
	// (a read lock taken twice can wait on a rebuild forever)
	q, qErr := s.quality(ctx, u)
	ms, err := s.models(ctx, u)
	if err != nil {
		return nil, nil, err
	}
	defer ms.release()
	chosen := s.tiers(ctx, u.ID)
	scope := weeklyScope(ms, chosen, o)
	inc := map[string]bool{}
	epochs := map[string]int64{}
	for _, sa := range scope {
		if sa.Included {
			inc[sa.App] = true
			epochs[sa.App] = s.epochOf(u.ID, sa.App)
		}
	}
	from := store.AddDays(end, -6)
	rv := &weeklyReview{From: from, To: end, Scope: scope, Apps: []string{}, Sections: []string{}}
	rv.Title = "Weekly review · " + dayRange(from, end)
	used := map[string]bool{}
	var skipped []string
	// a measure goes in only when its tier is A and every app it reads is
	// in (tables, not columns: Money's money_flow also reads Places)
	ok := func(id string) (ai.Measure, bool) {
		m, found := ai.ByID(id)
		if !found {
			return m, false
		}
		p := s.planFor(m, ms, chosen, nil)
		if p.mode == "" || p.tier != tier.A {
			return m, false
		}
		var out []string
		for _, a := range p.apps {
			if !inc[a] {
				out = append(out, appName(a))
			}
		}
		if len(out) > 0 {
			mine := false
			for _, a := range m.Apps {
				mine = mine || inc[a]
			}
			if mine {
				skipped = append(skipped, fmt.Sprintf("%s (it also reads %s, which is not in this note)", m.Name, strings.Join(out, " and ")))
			}
			return m, false
		}
		for _, a := range p.apps {
			used[a] = true
		}
		return m, true
	}
	facts := func(m ai.Measure) ([]ai.Fact, string) {
		f, cur, err := s.aiFacts(ctx, u, ms, m)
		if err != nil {
			s.log.Warn("weekly review", "measure", m.ID, "err", err)
			return nil, ""
		}
		return f, cur
	}
	in := func(f ai.Fact, a, b string) bool { return f.Date >= a && f.Date <= b }
	link := func(path, text string) string {
		if s.cfg.BaseURL == "" {
			return text
		}
		return "[" + text + "](" + s.cfg.BaseURL + path + ")"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", rv.Title)
	fmt.Fprintf(&b, "From Pocket Insights, for the 7 days %s. Each total counts a thing once; what waits for your review and what is left out are named beside it, never added in.\n", dayRange(from, end))
	section := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		rv.Sections = append(rv.Sections, title)
		fmt.Fprintf(&b, "\n## %s\n\n", title)
		for _, l := range lines {
			fmt.Fprintf(&b, "- %s\n", l)
		}
	}

	// Money
	if m, yes := ok("spend"); yes {
		f, cur := facts(m)
		var lines []string
		var spent, unres int64
		var n, nUnres, nLeft int
		cats := map[string]int64{}
		var before int64
		first := ""
		for _, x := range f {
			if x.Date != "" && (first == "" || x.Date < first) {
				first = x.Date
			}
			switch {
			case x.Part == ai.Confirmed && in(x, from, end):
				spent += x.Amount
				n++
				cats[x.Dims["category"]] += x.Amount
			case x.Part == ai.Confirmed && in(x, store.AddDays(from, -84), store.AddDays(from, -1)):
				before += x.Amount
			case x.Part == ai.Unresolved && in(x, from, end):
				unres += x.Amount
				nUnres++
			case x.Part == ai.LeftOut && in(x, from, end):
				nLeft++
			}
		}
		line := fmt.Sprintf("Spent **%s** in %d %s", money(spent, cur), n, plural(n, "expense", "expenses"))
		if first != "" && first <= store.AddDays(from, -84) {
			line += fmt.Sprintf(" (a usual week, over the 12 before: %s)", money(before/12, cur))
		}
		lines = append(lines, line+".")
		if top := topOf(cats, 3); len(top) > 0 {
			var parts []string
			for _, c := range top {
				parts = append(parts, fmt.Sprintf("%s %s", c.k, money(c.v, cur)))
			}
			lines = append(lines, "Most on: "+strings.Join(parts, " · ")+".")
		}
		if mi, yes := ok("income"); yes {
			fi, _ := facts(mi)
			var inc int64
			var k int
			for _, x := range fi {
				if x.Part == ai.Confirmed && in(x, from, end) {
					inc += x.Amount
					k++
				}
			}
			lines = append(lines, fmt.Sprintf("Income: **%s** (%d).", money(inc, cur), k))
		}
		if nUnres > 0 {
			lines = append(lines, fmt.Sprintf("Waiting for your review, not in these totals: %d possible %s (%s).", nUnres, plural(nUnres, "duplicate", "duplicates"), money(unres, cur)))
		}
		if nLeft > 0 {
			lines = append(lines, fmt.Sprintf("Left out: %d (no date, or another currency with no home amount).", nLeft))
		}
		lines = append(lines, link("/cash-flow", "Cash flow in Insights"))
		section("Money", lines)
	}
	// Unusual spending (single records: Tier A only, with their links)
	if _, yes := ok("unusual"); yes {
		c, _, err := s.counted(ctx, u, ms)
		if err == nil {
			days := map[string]spend.DayContext{}
			if file := ms.file("day_context"); file != "" {
				if rows, err := readModel[spend.DayContext](ctx, s, file, ""); err == nil {
					for _, d := range rows {
						days[d.Date] = d
					}
				}
			}
			res := spend.Find(c, from, end, days, s.now(), spendLinks(ms), s.unusualSkip(ctx, u.ID))
			cur := ms.meta["money"].HomeCurrency
			var lines []string
			for i, it := range res.Items {
				if i == 5 {
					lines = append(lines, fmt.Sprintf("…and %d more: %s", len(res.Items)-5, link("/spending", "Unusual spending in Insights")))
					break
				}
				l := fmt.Sprintf("%s · %s: **%s**", shortDay(it.Date), it.Title, money(it.Amount, cur))
				if it.Category != "" {
					l += " (" + it.Category + ")"
				}
				if it.Why != "" {
					l += ". " + strings.TrimSuffix(it.Why, ".") + "."
				}
				if it.URL != "" && strings.HasPrefix(it.URL, "http") {
					l += " [Open](" + it.URL + ")"
				}
				lines = append(lines, l)
			}
			section("Unusual spending", lines)
		}
	}
	// Car costs
	if m, yes := ok("car_cost"); yes {
		f, cur := facts(m)
		var sum, unres int64
		var n, nu int
		for _, x := range f {
			if !in(x, from, end) {
				continue
			}
			switch x.Part {
			case ai.Confirmed:
				sum += x.Amount
				n++
			case ai.Unresolved:
				unres += x.Amount
				nu++
			}
		}
		if n > 0 || nu > 0 {
			lines := []string{fmt.Sprintf("**%s** in %d %s, each counted once.", money(sum, cur), n, plural(n, "cost", "costs"))}
			if nu > 0 {
				lines = append(lines, fmt.Sprintf("Waiting for your review: %d (%s), not in the total.", nu, money(unres, cur)))
			}
			lines = append(lines, link("/car-costs", "Car costs in Insights"))
			section("Car costs", lines)
		}
	}
	// Work
	{
		var lines []string
		if m, yes := ok("hours"); yes {
			f, _ := facts(m)
			var mins, unres int64
			var n int
			for _, x := range f {
				if !in(x, from, end) {
					continue
				}
				switch x.Part {
				case ai.Confirmed:
					mins += x.Minutes
					n++
				case ai.Unresolved:
					unres += x.Minutes
				}
			}
			if n > 0 || unres > 0 {
				l := fmt.Sprintf("Worked **%s** in %d %s.", hm(mins), n, plural(n, "session", "sessions"))
				if unres > 0 {
					l += fmt.Sprintf(" Waiting for your review: %s.", hm(unres))
				}
				lines = append(lines, l)
			}
		}
		if m, yes := ok("invoiced"); yes {
			f, cur := facts(m)
			var net int64
			var n int
			for _, x := range f {
				if x.Part == ai.Confirmed && in(x, from, end) {
					net += x.Amount
					n++
				}
			}
			if n > 0 {
				lines = append(lines, fmt.Sprintf("Invoiced **%s** on %d %s (before tax).", money(net, cur), n, plural(n, "invoice", "invoices")))
			}
		}
		if len(lines) > 0 {
			lines = append(lines, link("/projects", "Project economics in Insights"))
		}
		section("Work", lines)
	}
	// Calendar and places
	{
		var lines []string
		if m, yes := ok("events"); yes {
			f, _ := facts(m)
			var n, allDay int
			var mins int64
			for _, x := range f {
				if x.Part != ai.Confirmed || !in(x, from, end) {
					continue
				}
				if x.Dims["kind"] == "all day" {
					allDay++
					continue
				}
				n++
				mins += x.Minutes
			}
			if n > 0 || allDay > 0 {
				lines = append(lines, fmt.Sprintf("Calendar: %d %s (%s)%s.", n, plural(n, "event", "events"), hm(mins), map[bool]string{true: fmt.Sprintf(", %d all day", allDay), false: ""}[allDay > 0]))
			}
		}
		if m, yes := ok("visits"); yes {
			f, cur := facts(m)
			var n int
			var spent int64
			for _, x := range f {
				if x.Part == ai.Confirmed && in(x, from, end) {
					n++
					spent += x.Amount
				}
			}
			if n > 0 {
				l := fmt.Sprintf("Places: %d %s", n, plural(n, "visit", "visits"))
				if spent > 0 && cur != "" {
					l += ", " + money(spent, cur) + " spent there"
				}
				lines = append(lines, l+".")
			}
		}
		section("Days", lines)
	}
	// The data quality loop, of the included apps only
	{
		var lines []string
		if qErr == nil {
			need := map[string][]string{"car": {"garage", "money"}, "money": {"money"}, "work": {"invoicing", "time"}, "project_client": {"invoicing", "time"}}
			waiting := 0
			for _, it := range q.Cleanup {
				all := true
				for _, a := range need[it.Kind] {
					all = all && inc[a]
				}
				if all {
					waiting++
				}
			}
			if waiting > 0 {
				lines = append(lines, fmt.Sprintf("This week's cleanup: %d %s waiting for a decision. %s", waiting, plural(waiting, "thing", "things"), link("/review", "Review in Insights")))
			} else {
				lines = append(lines, "Nothing waits for review.")
			}
			if q.Resolved > 0 {
				lines = append(lines, fmt.Sprintf("Reviewed in the last 7 days: %d.", q.Resolved))
			}
			if q.Field != nil && inc[q.Field.App] {
				lines = append(lines, "One field worth logging: "+q.Field.Text)
				used[q.Field.App] = true
			}
		}
		var pulls []string
		for _, st := range ms.stamps {
			if !inc[st.App] {
				continue
			}
			p := fmt.Sprintf("%s %s", strings.TrimPrefix(st.Name, "Pocket "), shortDay(localDay(st.AsOf, "")))
			if st.Stale {
				p += " (the last pull failed; this is the one before)"
			}
			pulls = append(pulls, p)
		}
		if len(pulls) > 0 {
			sort.Strings(pulls)
			lines = append(lines, "Data as of: "+strings.Join(pulls, " · ")+".")
		}
		section("Data quality", lines)
	}
	var left []string
	for _, sa := range scope {
		if sa.Readable && !sa.Included {
			left = append(left, sa.Name+" ("+sa.Why+")")
		}
	}
	if len(left) > 0 {
		fmt.Fprintf(&b, "\nNot in this note: %s.\n", strings.Join(left, "; "))
	}
	if len(skipped) > 0 {
		fmt.Fprintf(&b, "\nLeft out with them: %s.\n", strings.Join(skipped, "; "))
	}
	for a := range used {
		rv.Apps = append(rv.Apps, a)
	}
	sort.Strings(rv.Apps)
	if len(rv.Apps) > 0 {
		rv.Tier = tier.A
	}
	rv.Markdown = b.String()
	return rv, epochs, nil
}

// ---- sending ----

// sendWeekly writes the review of the 7 days ending on end into Notes and
// logs it. A destination link that is off, or nothing to write, is a
// skipped send; a failure of Notes is a failed one.
func (s *Server) sendWeekly(ctx context.Context, u *store.User, o *store.Output, end, trigger string) (*store.Send, error) {
	rec := &store.Send{OutputID: o.ID, Kind: o.Kind, DestApp: o.DestApp, Period: end, Trigger: trigger, Apps: []string{}}
	if on, why := s.destState(ctx, u); !on {
		rec.State, rec.Detail = "skipped", "the link to Pocket Notes is not on: "+why
		return rec, s.store.AddSend(ctx, u.ID, rec)
	}
	rv, epochs, err := s.buildWeekly(ctx, u, o, end)
	if err != nil {
		return nil, err
	}
	rec.Title = rv.Title
	if len(rv.Apps) == 0 {
		rec.State, rec.Detail = "skipped", "nothing to write: no approved app is readable at Tier A"
		return rec, s.store.AddSend(ctx, u.ID, rec)
	}
	// a link switched off while it was written: it may not be sent
	for a, e := range epochs {
		if s.epochOf(u.ID, a) != e {
			rec.State, rec.Detail = "skipped", appName(a)+" was switched off while the review was written"
			return rec, s.store.AddSend(ctx, u.ID, rec)
		}
	}
	reqID := fmt.Sprintf("pis-weekly-%d-%d-%s", u.ID, o.ID, strings.ReplaceAll(end, "-", ""))
	if trigger != "schedule" {
		reqID += "-m" + store.RandomToken(6)
	}
	rec.Apps, rec.Tier = rv.Apps, rv.Tier
	res, err := s.links.CaptureIn(ctx, u.Email, destNotes, core.CaptureInput{RequestID: reqID, Kind: "note", Title: rv.Title, Text: rv.Markdown})
	var ce *core.CapabilityError
	switch {
	case err == nil:
		rec.State, rec.ItemID, rec.URL = "sent", res.ID, res.URL
	case errors.As(err, &ce) && ce.Status == http.StatusBadRequest && strings.Contains(ce.Message, "already kept"):
		rec.State, rec.Detail = "sent", "Pocket Notes already had this week's review (an earlier attempt landed)"
	case linkReasonOf(err) != "" && isOffReason(linkReasonOf(err)):
		rec.State, rec.Detail = "skipped", "the link to Pocket Notes is not on: "+err.Error()
	default:
		rec.State, rec.Detail = "failed", err.Error()
	}
	return rec, s.store.AddSend(ctx, u.ID, rec)
}

// runOutputs (every minute) sends the reviews that are due. A failed send
// is tried again every 30 minutes for a day, then given up with a notice.
func (s *Server) runOutputs(ctx context.Context) {
	due, err := s.store.DueOutputs(ctx, utcStamp(s.now()))
	if err != nil {
		s.log.Warn("outputs", "err", err)
		return
	}
	for _, o := range due {
		o := o
		u, err := s.store.GetUser(ctx, o.UserID)
		if err != nil {
			continue
		}
		at, err := time.Parse(time.RFC3339, o.NextAt)
		if err != nil {
			_ = s.store.SetOutputNext(ctx, o.ID, utcStamp(nextRun(o.Schedule, s.now())))
			continue
		}
		// the scheduled moment (a retry keeps the day it was for)
		key := fmt.Sprintf("output:%d:due", o.ID)
		sched := at
		if v, _, ok := s.store.CacheGet(ctx, key); ok {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				sched = t
			}
		}
		end := sched.Local().Format("2006-01-02")
		next := utcStamp(nextRun(o.Schedule, sched))
		if done, _ := s.store.SentFor(ctx, u.ID, o.ID, end); done {
			_ = s.store.SetOutputNext(ctx, o.ID, next)
			_ = s.store.CacheDelete(ctx, key)
			continue
		}
		c, cancel := context.WithTimeout(ctx, 10*time.Minute)
		var rec *store.Send
		switch o.Kind {
		case outTables:
			rec, err = s.sendTables(c, u, &o, end, "schedule")
		case outWeekly:
			rec, err = s.sendWeekly(c, u, &o, end, "schedule")
		default:
			rec, err = s.sendOther(c, u, &o, end, "schedule")
		}
		cancel()
		if err == nil && rec.State != "failed" {
			if rec.State == "skipped" {
				s.notice(ctx, u.ID, "", "output", "This week's review was not written into Pocket Notes: "+rec.Detail+".")
			}
			_ = s.store.SetOutputNext(ctx, o.ID, next)
			_ = s.store.CacheDelete(ctx, key)
			continue
		}
		why := "it could not be written"
		if err != nil {
			why = err.Error()
		} else {
			why = rec.Detail
		}
		if s.now().Sub(sched) < 24*time.Hour {
			_ = s.store.CachePut(ctx, key, utcStamp(sched))
			_ = s.store.SetOutputNext(ctx, o.ID, utcStamp(s.now().Add(30*time.Minute)))
			s.log.Warn("weekly review: will try again", "user", u.ID, "err", why)
			continue
		}
		s.notice(ctx, u.ID, "", "output", "This week's review could not be written into Pocket Notes in a day of trying: "+why+".")
		_ = s.store.SetOutputNext(ctx, o.ID, next)
		_ = s.store.CacheDelete(ctx, key)
	}
}

// ---- the person's side ----

// GET /weekly: the approval, the destination's link, what the review may
// read app by app, and what was sent.
func (s *Server) handleWeekly(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	o, err := s.store.GetOutput(ctx, u.ID, outWeekly, destNotes)
	if err != nil {
		s.fail(w, err, "weekly review")
		return
	}
	on, why := s.destState(ctx, u)
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "weekly review")
		return
	}
	scope := weeklyScope(ms, s.tiers(ctx, u.ID), o)
	ms.release()
	sends, err := s.store.Sends(ctx, u.ID, 30)
	if err != nil {
		s.fail(w, err, "weekly review")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"output": o, "destination": map[string]any{"app": destNotes, "name": "Pocket Notes", "on": on, "why": why, "tier": tier.Of(destNotes, s.tiers(ctx, u.ID))},
		"scope": scope, "sends": sends, "days": weekdays})
}

// PUT /weekly {day, time, apps, enabled}: approve (or approve again). Only
// {enabled} switches an approved review on or off without widening it.
func (s *Server) handleWeeklySave(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		Day     string   `json:"day"`
		Time    string   `json:"time"`
		Apps    []string `json:"apps"`
		Enabled bool     `json:"enabled"`
	}
	keys, err := decodeKeys(r, &in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	cur, err := s.store.GetOutput(ctx, u.ID, outWeekly, destNotes)
	if err != nil {
		s.fail(w, err, "weekly review")
		return
	}
	if len(keys) == 1 && keys["enabled"] {
		if cur == nil {
			writeErr(w, http.StatusConflict, "approve the weekly review first")
			return
		}
		next := ""
		if in.Enabled {
			next = utcStamp(nextRun(cur.Schedule, s.now()))
		}
		if err := s.store.SetOutputEnabled(ctx, u.ID, cur.ID, in.Enabled, next); err != nil {
			s.fail(w, err, "weekly review")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	sch := strings.ToLower(strings.TrimSpace(in.Day)) + " " + strings.TrimSpace(in.Time)
	if day, _, _, err := parseSchedule(sch); err != nil || day == everyDay {
		if err == nil {
			err = errors.New("the weekly review is written once a week: choose a day")
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	chosen := s.tiers(ctx, u.ID)
	apps := map[string]string{}
	for _, a := range in.Apps {
		if _, ok := sourceBySlug(a); !ok {
			writeErr(w, http.StatusBadRequest, "unknown app: "+a)
			return
		}
		if t := tier.Of(a, chosen); t != tier.A {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("%s is Tier %s: only Tier A apps are written into Pocket Notes", appName(a), t))
			return
		}
		apps[a] = tier.A
	}
	if len(apps) == 0 {
		writeErr(w, http.StatusBadRequest, "choose at least one app the review may read")
		return
	}
	o := &store.Output{Kind: outWeekly, DestApp: destNotes, Schedule: sch, Apps: apps, Enabled: !keys["enabled"] || in.Enabled}
	if o.Enabled {
		o.NextAt = utcStamp(nextRun(sch, s.now()))
	}
	if err := s.store.SaveOutput(ctx, u.ID, o); err != nil {
		s.fail(w, err, "weekly review")
		return
	}
	_ = s.store.CacheDelete(ctx, fmt.Sprintf("output:%d:due", o.ID))
	writeJSON(w, http.StatusOK, o)
}

// DELETE /weekly: withdraw the approval (nothing more is sent; what was
// sent stays listed).
func (s *Server) handleWeeklyDelete(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	o, err := s.store.GetOutput(ctx, u.ID, outWeekly, destNotes)
	if err != nil {
		s.fail(w, err, "weekly review")
		return
	}
	if o != nil {
		if err := s.store.DeleteOutput(ctx, u.ID, o.ID); err != nil {
			s.fail(w, err, "weekly review")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// GET /weekly/preview?end=YYYY-MM-DD: the note as it would be written
// (with the approval, else with every Tier A app that is readable).
func (s *Server) handleWeeklyPreview(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	end := r.URL.Query().Get("end")
	if end == "" {
		end = s.now().Format("2006-01-02")
	}
	if !validDate(end) {
		writeErr(w, http.StatusBadRequest, "end is a date (YYYY-MM-DD)")
		return
	}
	o, err := s.store.GetOutput(ctx, u.ID, outWeekly, destNotes)
	if err != nil {
		s.fail(w, err, "weekly review")
		return
	}
	rv, _, err := s.buildWeekly(ctx, u, o, end)
	if err != nil {
		s.fail(w, err, "weekly review")
		return
	}
	writeJSON(w, http.StatusOK, rv)
}

// POST /weekly/send: write this week's review now (needs the approval).
func (s *Server) handleWeeklySend(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	o, err := s.store.GetOutput(ctx, u.ID, outWeekly, destNotes)
	if err != nil {
		s.fail(w, err, "weekly review")
		return
	}
	if o == nil {
		writeErr(w, http.StatusConflict, "approve the weekly review first: where it goes, when, and which apps it may read")
		return
	}
	rec, err := s.sendWeekly(ctx, u, o, s.now().Format("2006-01-02"), "manual")
	if err != nil {
		s.fail(w, err, "weekly review")
		return
	}
	code := http.StatusOK
	if rec.State != "sent" {
		code = http.StatusConflict
	}
	writeJSON(w, code, map[string]any{"send": rec, "error": map[bool]string{true: "", false: rec.Detail}[rec.State == "sent"]})
}

// ---- words ----

func money(amount int64, cur string) string {
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	whole, cents := amount/100, amount%100
	s := strconv.FormatInt(whole, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	out := fmt.Sprintf("%s%s.%02d", sign, s, cents)
	if cur != "" {
		out += " " + cur
	}
	return out
}

func hm(minutes int64) string {
	h, m := minutes/60, minutes%60
	switch {
	case h == 0:
		return fmt.Sprintf("%d min", m)
	case m == 0:
		return fmt.Sprintf("%d h", h)
	}
	return fmt.Sprintf("%d h %d min", h, m)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func shortDay(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.Format("Mon 2 Jan")
}

// dayRange is "23–29 Nov 2026", "28 Nov – 4 Dec 2026" or with both years.
func dayRange(from, to string) string {
	a, err1 := time.Parse("2006-01-02", from)
	b, err2 := time.Parse("2006-01-02", to)
	if err1 != nil || err2 != nil {
		return from + " – " + to
	}
	switch {
	case a.Year() != b.Year():
		return a.Format("2 Jan 2006") + " – " + b.Format("2 Jan 2006")
	case a.Month() != b.Month():
		return a.Format("2 Jan") + " – " + b.Format("2 Jan 2006")
	}
	return fmt.Sprintf("%d–%s", a.Day(), b.Format("2 Jan 2006"))
}

type kv struct {
	k string
	v int64
}

func topOf(m map[string]int64, n int) []kv {
	out := make([]kv, 0, len(m))
	for k, v := range m {
		if v > 0 {
			out = append(out, kv{firstNonEmpty(k, "No category"), v})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].v != out[j].v {
			return out[i].v > out[j].v
		}
		return out[i].k < out[j].k
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}
