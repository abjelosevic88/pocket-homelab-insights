package admin

import (
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The homelab analyses of plan section 9.8, over the admin store only.

// Sources are the apps Insights reads for the box, in the order shown.
var Sources = []SourceInfo{
	{"core", "Pocket Core", "Deployments (which version of each app ran from when) and use per app: sign-ins, different people, calls from other apps, events"},
	{"monitoring", "Pocket Monitoring", "Uptime per check and day, and each outage"},
	{"errors", "Pocket Errors", "Error events, new issues and error lines in container logs, per app and day"},
	{"alerts", "Pocket Alerts", "Alerts in admins' inboxes per source and day, and how urgent"},
	{"backups", "Pocket Backups", "Backup runs, failures, size and time per job and day"},
}

// SourceInfo describes one source.
type SourceInfo struct {
	Slug, Name, What string
}

// ---- mapping a source's label to a Pocket app ----

var slugLike = regexp.MustCompile(`^[a-z][a-z0-9-]{0,40}$`)

// Resolver maps a row's target and name to an app slug ("box" for the host,
// "" when it is not a Pocket app the box knows).
type Resolver struct {
	apps   map[string]App
	byName map[string]string
	byHost map[string]string
}

// NewResolver builds the map from Core's list of registered apps.
func NewResolver(apps []App) *Resolver {
	r := &Resolver{apps: map[string]App{}, byName: map[string]string{}, byHost: map[string]string{}}
	for _, a := range apps {
		r.apps[a.Slug] = a
		r.byName[strings.ToLower(a.Name)] = a.Slug
		for _, u := range []string{a.URL, a.PublicURL} {
			if p, err := url.Parse(u); err == nil && p.Hostname() != "" {
				r.byHost[strings.ToLower(p.Hostname())] = a.Slug
			}
		}
	}
	return r
}

// Known reports whether slug is a registered app.
func (r *Resolver) Known(slug string) bool { _, ok := r.apps[slug]; return ok }

// Resolve maps a target and a name. A target the source named is trusted
// when Core knows it (or with no app list at all); then the name: an app's
// own name, "pocket-x", "Pocket X (…)", a host that is an app's address.
func (r *Resolver) Resolve(target, name string) string {
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "box" {
		return "box"
	}
	if t != "" {
		if len(r.apps) == 0 && slugLike.MatchString(t) {
			return t
		}
		if r.Known(t) {
			return t
		}
		// "watch-jellyfin" → "watch"
		for i := strings.LastIndex(t, "-"); i > 0; i = strings.LastIndex(t[:i], "-") {
			if r.Known(t[:i]) {
				return t[:i]
			}
		}
	}
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return ""
	}
	if s, ok := r.byName[n]; ok {
		return s
	}
	if i := strings.Index(n, " ("); i > 0 {
		if s, ok := r.byName[n[:i]]; ok {
			return s
		}
	}
	for _, p := range []string{"pocket-", "pocket "} {
		if strings.HasPrefix(n, p) {
			c := strings.ReplaceAll(strings.Fields(strings.TrimPrefix(n, p) + " ")[0], " ", "")
			if r.Known(c) || (len(r.apps) == 0 && slugLike.MatchString(c)) {
				return c
			}
		}
	}
	if p, err := url.Parse(n); err == nil && p.Hostname() != "" {
		if s, ok := r.byHost[p.Hostname()]; ok {
			return s
		}
	}
	if s, ok := r.byHost[n]; ok {
		return s
	}
	return ""
}

// ---- release scorecard ----

// Window is what one side of a release saw for its app.
type Window struct {
	From       string   `json:"from"`
	To         string   `json:"to"` // inclusive
	Days       int      `json:"days"`
	Errors     float64  `json:"errors"`      // error events + error lines in logs
	NewIssues  float64  `json:"new_issues"`  // new and returning issues
	Alerts     float64  `json:"alerts"`      // alerts about the app
	Urgent     float64  `json:"urgent"`      // urgent alerts
	DownMin    float64  `json:"down_min"`    // minutes down
	CheckedMin float64  `json:"checked_min"` // minutes an uptime check measured
	Uptime     *float64 `json:"uptime"`      // percent, when a check measured
	Sources    []string `json:"sources"`     // the sources that had something for the app in it
}

// Release is one app's new version on a day (several deploys of an app on
// one day are one release: the last version, from the first one's previous).
type Release struct {
	App     string   `json:"app"`
	Name    string   `json:"name"`
	Version string   `json:"version"`
	From    string   `json:"from"` // the version before
	At      string   `json:"at"`
	Day     string   `json:"day"`
	Deploys int      `json:"deploys"`
	Before  Window   `json:"before"`
	After   Window   `json:"after"`
	Verdict string   `json:"verdict"` // worse | better | same | too_early | no_signals
	Why     []string `json:"why"`
	URL     string   `json:"url,omitempty"`
}

// Scorecard is the release scorecard.
type Scorecard struct {
	From       string         `json:"from"`
	To         string         `json:"to"`
	WindowDays int            `json:"window_days"`
	Releases   []Release      `json:"releases"`
	Counts     map[string]int `json:"counts"`
	Measured   []string       `json:"measured"` // the signal sources whose data was used
	Rule       string         `json:"rule"`
	Unmatched  []Unmatched    `json:"unmatched"`
}

// Unmatched is a label no app could be found for.
type Unmatched struct {
	Source string  `json:"source"`
	Name   string  `json:"name"`
	Rows   int     `json:"rows"`
	Total  float64 `json:"total"`
}

// ScorecardRule says in words how a verdict is reached.
const ScorecardRule = "Each release is compared with the days before it (up to 7, never past the app's previous release) and the days from it on (up to 7, never past the next). " +
	"Worse: errors per day at least doubled and up by 2 or more, or new issues appeared where there were none, or downtime rose by 5 minutes a day or more. " +
	"Better: the same the other way round, with nothing worse. Too early: less than a full day since. No signals: no source had anything about that app in either window. " +
	"New app: its first version, with nothing before it to compare. Alerts are shown but not judged: an alert is counted for the app that sent it, which is often a notice to you or about another app, not a fault of its own."

func day(t time.Time) string { return t.UTC().Format("2006-01-02") }

func addDays(d string, n int) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.AddDate(0, 0, n).Format("2006-01-02")
}

func daysBetween(from, to string) int { // inclusive
	a, err1 := time.Parse("2006-01-02", from)
	b, err2 := time.Parse("2006-01-02", to)
	if err1 != nil || err2 != nil || b.Before(a) {
		return 0
	}
	return int(b.Sub(a).Hours()/24) + 1
}

// index sums rows by app, day and metric.
type index struct {
	sum     map[[3]string]float64 // app, day, metric
	sources map[[2]string]map[string]bool
}

func buildIndex(d *Data, r *Resolver) (*index, []Unmatched) {
	ix := &index{sum: map[[3]string]float64{}, sources: map[[2]string]map[string]bool{}}
	un := map[[2]string]*Unmatched{}
	for _, row := range d.Rows {
		app := r.Resolve(row.Target, row.Name)
		if app == "" {
			k := [2]string{row.Source, row.Name}
			if un[k] == nil {
				un[k] = &Unmatched{Source: row.Source, Name: row.Name}
			}
			un[k].Rows++
			un[k].Total += row.Value
			continue
		}
		ix.sum[[3]string{app, row.Day, row.Source + "/" + row.Metric}] += row.Value
		k := [2]string{app, row.Day}
		if ix.sources[k] == nil {
			ix.sources[k] = map[string]bool{}
		}
		ix.sources[k][row.Source] = true
	}
	out := []Unmatched{}
	for _, u := range un {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Total > out[j].Total
	})
	return ix, out
}

func (ix *index) window(app, from, to string) Window {
	w := Window{From: from, To: to, Days: daysBetween(from, to), Sources: []string{}}
	seen := map[string]bool{}
	for d := from; d <= to && w.Days > 0; d = addDays(d, 1) {
		g := func(m string) float64 { return ix.sum[[3]string{app, d, m}] }
		w.Errors += g("errors/error_events") + g("errors/log_errors")
		w.NewIssues += g("errors/issues_new") + g("errors/issues_returned")
		w.Alerts += g("alerts/alerts")
		w.Urgent += g("alerts/alerts_critical")
		w.DownMin += g("monitoring/down_min")
		w.CheckedMin += g("monitoring/checked_min")
		for s := range ix.sources[[2]string{app, d}] {
			if s != "core" && s != "backups" && !seen[s] {
				seen[s] = true
				w.Sources = append(w.Sources, s)
			}
		}
	}
	sort.Strings(w.Sources)
	if w.CheckedMin > 0 {
		u := math.Round(1000*(1-math.Min(w.DownMin, w.CheckedMin)/w.CheckedMin)) / 10
		w.Uptime = &u
	}
	return w
}

func perDay(v float64, days int) float64 {
	if days <= 0 {
		return 0
	}
	return v / float64(days)
}

func judge(b, a Window) (string, []string) {
	if a.Days < 1 {
		return "too_early", []string{"less than a full day since the release"}
	}
	if len(b.Sources) == 0 && len(a.Sources) == 0 {
		return "no_signals", []string{"no source had anything about this app around the release"}
	}
	var worse, better []string
	be, ae := perDay(b.Errors, b.Days), perDay(a.Errors, a.Days)
	switch {
	case ae >= 2*be && ae-be >= 2:
		worse = append(worse, fmtRate("errors", be, ae))
	case be >= 2*ae && be-ae >= 2:
		better = append(better, fmtRate("errors", be, ae))
	}
	if a.NewIssues > 0 && b.NewIssues == 0 {
		worse = append(worse, fmtCount("new issues", b.NewIssues, a.NewIssues))
	} else if b.NewIssues > 0 && a.NewIssues == 0 && b.Days > 0 {
		better = append(better, fmtCount("new issues", b.NewIssues, a.NewIssues))
	}
	bd, ad := perDay(b.DownMin, b.Days), perDay(a.DownMin, a.Days)
	switch {
	case ad-bd >= 5:
		worse = append(worse, fmtRate("minutes down", bd, ad))
	case bd-ad >= 5:
		better = append(better, fmtRate("minutes down", bd, ad))
	}
	if len(worse) > 0 {
		return "worse", worse
	}
	if len(better) > 0 {
		return "better", better
	}
	return "same", []string{"no measure moved past the thresholds"}
}

func fmtRate(what string, b, a float64) string {
	return what + " a day: " + num(b) + " → " + num(a)
}

func fmtCount(what string, b, a float64) string {
	return what + ": " + num(b) + " → " + num(a)
}

func num(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) }

// ComputeScorecard builds the scorecard of the releases since from (a day),
// as of now. window is the number of days on each side (7).
func ComputeScorecard(d *Data, from string, now time.Time, window int) *Scorecard {
	if window <= 0 {
		window = 7
	}
	r := NewResolver(d.Apps)
	ix, un := buildIndex(d, r)
	sc := &Scorecard{From: from, To: day(now), WindowDays: window, Releases: []Release{}, Counts: map[string]int{}, Measured: []string{}, Rule: ScorecardRule, Unmatched: un}
	measured := map[string]bool{}
	for _, row := range d.Rows {
		if row.Source != "core" && row.Source != "backups" {
			measured[row.Source] = true
		}
	}
	for m := range measured {
		sc.Measured = append(sc.Measured, m)
	}
	sort.Strings(sc.Measured)

	// releases: deploy events grouped by app and day
	type key struct{ app, day string }
	groups := map[key]*Release{}
	var keys []key
	names := map[string]string{}
	for _, a := range d.Apps {
		names[a.Slug] = a.Name
	}
	for _, e := range d.Events {
		if e.Source != "core" || e.Kind != "deploy" || len(e.At) < 10 {
			continue
		}
		k := key{e.Target, e.At[:10]}
		g := groups[k]
		if g == nil {
			from := strings.TrimPrefix(e.Detail, "from ")
			if e.Detail == "first seen" {
				from = ""
			}
			g = &Release{App: e.Target, Name: firstOf(names[e.Target], e.Target), From: from, Day: k.day}
			groups[k] = g
			keys = append(keys, k)
		}
		g.Version, g.At = e.Name, e.At
		g.Deploys++
		if a, ok := r.apps[e.Target]; ok && a.PublicURL != "" {
			g.URL = a.PublicURL
		}
	}
	byApp := map[string][]string{}
	for _, k := range keys {
		byApp[k.app] = append(byApp[k.app], k.day)
	}
	for _, ds := range byApp {
		sort.Strings(ds)
	}
	today := day(now)
	for _, k := range keys {
		g := groups[k]
		if g.Day < from {
			continue
		}
		ds := byApp[k.app]
		i := sort.SearchStrings(ds, k.day)
		bFrom := addDays(k.day, -window)
		if i > 0 && ds[i-1] >= bFrom {
			bFrom = addDays(ds[i-1], 1) // never past the app's previous release
		}
		bTo := addDays(k.day, -1)
		aTo := addDays(k.day, window-1)
		if i+1 < len(ds) && addDays(ds[i+1], -1) < aTo {
			aTo = addDays(ds[i+1], -1)
		}
		// only full days count after the release; the day itself is included
		last := addDays(today, -1)
		if aTo > last {
			aTo = last
		}
		g.Before = ix.window(k.app, bFrom, bTo)
		if aTo < k.day {
			g.After = Window{From: k.day, To: k.day, Sources: []string{}}
		} else {
			g.After = ix.window(k.app, k.day, aTo)
		}
		g.Verdict, g.Why = judge(g.Before, g.After)
		if g.From == "" && g.Verdict != "too_early" {
			g.Verdict, g.Why = "new_app", []string{"its first version: nothing before it to compare"}
		}
		sc.Counts[g.Verdict]++
		sc.Releases = append(sc.Releases, *g)
	}
	sort.Slice(sc.Releases, func(i, j int) bool { return sc.Releases[i].At > sc.Releases[j].At })
	return sc
}

func firstOf(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// ---- upkeep against use ----

// AppUpkeep is one app over the period.
type AppUpkeep struct {
	App     string `json:"app"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	URL     string `json:"url,omitempty"`
	// use (Pocket Core)
	Sessions   float64 `json:"sessions"`
	PeopleMax  float64 `json:"people_max"` // the most different people on one day
	PersonDays float64 `json:"person_days"`
	LinkCalls  float64 `json:"link_calls"`
	EventsOut  float64 `json:"events_published"`
	// upkeep
	Errors        float64 `json:"errors"`
	NewIssues     float64 `json:"new_issues"`
	Alerts        float64 `json:"alerts"`
	Urgent        float64 `json:"urgent"`
	DownMin       float64 `json:"down_min"`
	BackupRuns    float64 `json:"backup_runs"`
	BackupFailed  float64 `json:"backup_failed"`
	BackupBytes   float64 `json:"backup_bytes"`
	BackupSeconds float64 `json:"backup_seconds"`
	Releases      int     `json:"releases"`
	// derived
	Incidents float64 `json:"incidents"` // new and returning issues + failed backups + outages (alerts are the sender's, not counted)
	Outages   int     `json:"outages"`
	CostShare *int64  `json:"cost_share,omitempty"` // minor units, an even split of the shared cost
	Flag      string  `json:"flag"`                 // unused | noisy | ""
	FlagWhy   string  `json:"flag_why,omitempty"`
}

// Upkeep is the upkeep-against-use view.
type Upkeep struct {
	From      string      `json:"from"`
	To        string      `json:"to"`
	Days      int         `json:"days"`
	Apps      []AppUpkeep `json:"apps"`
	Box       AppUpkeep   `json:"box"` // the host itself (backups of /etc, kernel errors…)
	HaveUse   bool        `json:"have_use"`
	Cost      *CostSide   `json:"cost"`
	Unmatched []Unmatched `json:"unmatched"`
	Measured  []string    `json:"measured"`
}

// CostSide is the shared hosting cost over the period.
type CostSide struct {
	Total      int64    `json:"total"`
	Currency   string   `json:"currency"`
	Months     []Cost   `json:"months"`
	Labels     []string `json:"labels"`
	Split      int      `json:"split"` // how many apps it is split over (evenly)
	PerSession *float64 `json:"per_session"`
	Mixed      bool     `json:"mixed_currency"`
	Note       string   `json:"note"`
}

// ComputeUpkeep sums the period [from, to] per app. costs are the shared
// Money months (any month that overlaps the period counts in full).
func ComputeUpkeep(d *Data, costs []Cost, from, to string) *Upkeep {
	r := NewResolver(d.Apps)
	ix, un := buildIndex(d, r)
	up := &Upkeep{From: from, To: to, Days: daysBetween(from, to), Apps: []AppUpkeep{}, Unmatched: un, Measured: []string{}}
	apps := map[string]*AppUpkeep{}
	get := func(slug string) *AppUpkeep {
		if slug == "box" {
			return &up.Box
		}
		if apps[slug] == nil {
			a := &AppUpkeep{App: slug, Name: slug}
			if x, ok := r.apps[slug]; ok {
				a.Name, a.Version, a.URL = x.Name, x.Version, x.PublicURL
			}
			apps[slug] = a
		}
		return apps[slug]
	}
	up.Box = AppUpkeep{App: "box", Name: "The box itself"}
	for _, a := range d.Apps {
		get(a.Slug)
	}
	measured := map[string]bool{}
	for k, v := range ix.sum {
		app, dd, m := k[0], k[1], k[2]
		if dd < from || dd > to {
			continue
		}
		measured[strings.SplitN(m, "/", 2)[0]] = true
		a := get(app)
		switch m {
		case "core/sessions":
			a.Sessions += v
			up.HaveUse = true
		case "core/people":
			a.PersonDays += v
			a.PeopleMax = math.Max(a.PeopleMax, v)
		case "core/link_calls":
			a.LinkCalls += v
		case "core/events_published":
			a.EventsOut += v
		case "errors/error_events", "errors/log_errors":
			a.Errors += v
		case "errors/issues_new", "errors/issues_returned":
			a.NewIssues += v
		case "alerts/alerts":
			a.Alerts += v
		case "alerts/alerts_critical":
			a.Urgent += v
		case "monitoring/down_min":
			a.DownMin += v
		case "backups/backup_runs":
			a.BackupRuns += v
		case "backups/backup_failed":
			a.BackupFailed += v
		case "backups/backup_bytes":
			a.BackupBytes += v
		case "backups/backup_seconds":
			a.BackupSeconds += v
		}
	}
	for m := range measured {
		up.Measured = append(up.Measured, m)
	}
	sort.Strings(up.Measured)
	for _, e := range d.Events {
		if len(e.At) < 10 || e.At[:10] < from || e.At[:10] > to {
			continue
		}
		app := r.Resolve(e.Target, e.Name)
		if e.Source == "core" && e.Kind == "deploy" {
			app = e.Target
		}
		if app == "" {
			continue
		}
		a := get(app)
		switch {
		case e.Source == "core" && e.Kind == "deploy":
			a.Releases++
		case e.Source == "monitoring" && e.Kind == "outage":
			a.Outages++
		}
	}
	var totalSessions float64
	for _, a := range apps {
		totalSessions += a.Sessions
	}
	// cost side: only what an owner shared
	if len(costs) > 0 {
		cs := &CostSide{Months: []Cost{}, Labels: []string{}}
		fromM, toM := from[:7], to[:7]
		labels := map[string]bool{}
		for _, c := range costs {
			if c.Month < fromM || c.Month > toM {
				continue
			}
			if cs.Currency == "" {
				cs.Currency = c.Currency
			} else if c.Currency != cs.Currency {
				cs.Mixed = true
				continue
			}
			cs.Total += c.Amount
			cs.Months = append(cs.Months, c)
			if !labels[c.Label] {
				labels[c.Label] = true
				cs.Labels = append(cs.Labels, c.Label)
			}
		}
		if len(cs.Months) > 0 {
			up.Cost = cs
		}
	}
	running := 0
	for _, a := range apps {
		if a.App != "core" {
			running++
		}
	}
	if up.Cost != nil && running > 0 {
		up.Cost.Split = running + 1 // with Core
		share := up.Cost.Total / int64(up.Cost.Split)
		for _, a := range apps {
			s := share
			a.CostShare = &s
		}
		if totalSessions > 0 {
			v := float64(up.Cost.Total) / totalSessions
			up.Cost.PerSession = &v
		}
		up.Cost.Note = "Split evenly over the apps Core lists: Pocket cannot measure each app's share of the box. The per sign-in figure divides the whole cost by every app's sign-ins."
	}
	for _, a := range apps {
		a.Incidents = a.NewIssues + a.BackupFailed + float64(a.Outages)
		use := a.Sessions + a.LinkCalls
		switch {
		case up.HaveUse && use == 0 && a.EventsOut == 0 && a.App != "core":
			a.Flag, a.FlagWhy = "unused", "no sign-ins, no calls from other apps and no events in the period"
			if a.Incidents > 0 {
				a.FlagWhy += ", but it still needed looking after"
			}
		case up.HaveUse && a.Incidents >= 3 && a.Incidents > use/10:
			a.Flag, a.FlagWhy = "noisy", "more than one incident for every 10 sign-ins and calls"
		}
		up.Apps = append(up.Apps, *a)
	}
	up.Box.Incidents = up.Box.NewIssues + up.Box.BackupFailed + float64(up.Box.Outages)
	sort.Slice(up.Apps, func(i, j int) bool {
		fi, fj := flagRank(up.Apps[i].Flag), flagRank(up.Apps[j].Flag)
		if fi != fj {
			return fi < fj
		}
		if up.Apps[i].Incidents != up.Apps[j].Incidents {
			return up.Apps[i].Incidents > up.Apps[j].Incidents
		}
		return up.Apps[i].App < up.Apps[j].App
	})
	return up
}

func flagRank(f string) int {
	switch f {
	case "noisy":
		return 0
	case "unused":
		return 1
	}
	return 2
}
