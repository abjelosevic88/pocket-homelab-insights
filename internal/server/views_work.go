package server

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/carcost"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/measure"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/projecteco"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
)

// ---- project economics (Time + Invoicing) ----

// projectInput reads the model outputs the view needs (the caller holds ms).
func (s *Server) projectInput(ctx context.Context, u *store.User, ms *modelState, from, to string) (*projecteco.Input, error) {
	in := &projecteco.Input{From: from, To: to, HaveTime: ms.has("time"), HaveInvoicing: ms.has("invoicing")}
	var err error
	if in.Sessions, err = readModel[projecteco.Session](ctx, s, ms.file("work_sessions"), ""); err != nil {
		return nil, err
	}
	if in.Invoices, err = readModel[projecteco.Invoice](ctx, s, ms.file("invoices_base"), ""); err != nil {
		return nil, err
	}
	if in.Clients, err = readModel[projecteco.Client](ctx, s, ms.file("clients"), ""); err != nil {
		return nil, err
	}
	if in.Projects, err = readModel[projecteco.Project](ctx, s, ms.file("projects"), ""); err != nil {
		return nil, err
	}
	in.Currency = ms.meta["invoicing"].HomeCurrency
	in.TimeURL, in.InvoicingURL = ms.meta["time"].PublicURL, ms.meta["invoicing"].PublicURL
	dec, err := s.store.Decisions(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	in.Decisions = map[string]string{}
	for k, d := range dec {
		in.Decisions[k] = d.Outcome
	}
	return in, nil
}

// facts are what the readiness check needs to know about a person's apps.
func (s *Server) facts(ctx context.Context, u *store.User, ms *modelState) measure.Facts {
	f := measure.Facts{Apps: map[string]measure.AppFact{}, Rows: ms.rows(), Failed: ms.failed(), Now: time.Now()}
	why := map[string]string{}
	for _, b := range ms.blocked {
		why[b.App] = b.Why
	}
	for _, a := range sourceApps {
		af := measure.AppFact{App: a.slug, Name: a.name, Readable: ms.has(a.slug), Why: why[a.slug]}
		if src, err := s.store.GetSource(ctx, u.ID, a.slug); err == nil {
			af.LastComplete, af.Demo = src.LastCompleteAt, src.Demo
			af.Stale = af.Readable && src.State != store.StateComplete
		}
		if m, ok := ms.meta[a.slug]; ok {
			af.DateMin, af.DateMax = m.DateMin, m.DateMax
		}
		f.Apps[a.slug] = af
	}
	// counted rows, not left-out ones
	if file := ms.file("invoices_base"); file != "" {
		var n int64
		_ = s.lake.DB().QueryRowContext(ctx, `SELECT count(*) FROM read_parquet('`+strings.ReplaceAll(file, "'", "''")+`') WHERE left_out = ''`).Scan(&n)
		f.Rows["invoices_base"] = n
	}
	if file := ms.file("money_flow"); file != "" {
		var n int64
		_ = s.lake.DB().QueryRowContext(ctx, `SELECT count(*) FROM read_parquet('`+strings.ReplaceAll(file, "'", "''")+`') WHERE left_out = ''`).Scan(&n)
		f.Rows["money_flow"] = n
	}
	if file := ms.file("work_sessions"); file != "" {
		var n int64
		_ = s.lake.DB().QueryRowContext(ctx, `SELECT count(*) FROM read_parquet('`+strings.ReplaceAll(file, "'", "''")+`') WHERE left_out = ''`).Scan(&n)
		f.Rows["work_sessions"] = n
	}
	return f
}

func (s *Server) tiers(ctx context.Context, uid int64) map[string]string {
	t, _ := s.store.AppTiers(ctx, uid)
	return t
}

// tierOf is the strictest tier of the tables a view reads.
func tierOf(chosen map[string]string, tables ...string) string {
	var ts []string
	for _, t := range tables {
		ts = append(ts, model.Tier(t, chosen))
	}
	return tier.Strictest(ts...)
}

// GET /views/projects?from&to
func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if !validDate(from) || !validDate(to) {
		writeErr(w, http.StatusBadRequest, "from and to are dates (YYYY-MM-DD)")
		return
	}
	if from != "" && to != "" && from > to {
		from, to = to, from
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	a, _ := measure.AnalysisByID("projects")
	f := s.facts(ctx, u, ms)
	out := map[string]any{"sources": workStamps(ms), "rules": measure.RulesFor("projects"), "tier": tierOf(s.tiers(ctx, u.ID), "work_sessions", "invoices_base", "projects")}
	pre := measure.Evaluate(a, f)
	if pre.State == "not_ready" {
		out["available"], out["readiness"], out["blocked"] = false, pre, workBlocked(ms)
		writeJSON(w, http.StatusOK, out)
		return
	}
	in, err := s.projectInput(ctx, u, ms, from, to)
	if err != nil {
		s.fail(w, err, "project economics")
		return
	}
	res := projecteco.Compute(*in)
	all := res
	if from != "" || to != "" {
		all = projecteco.Compute(projecteco.Input{Sessions: in.Sessions, Invoices: in.Invoices, Clients: in.Clients, Projects: in.Projects, Currency: in.Currency, Decisions: in.Decisions})
	}
	f.Pending = len(all.Pending)
	f.Advice = append(f.Advice, workAdvice(all)...)
	out["available"], out["readiness"], out["view"], out["all_clients"] = true, measure.Evaluate(a, f), res, in.Clients
	writeJSON(w, http.StatusOK, out)
}

func workStamps(ms *modelState) []sourceStamp {
	out := []sourceStamp{}
	for _, st := range ms.stamps {
		if st.App == "time" || st.App == "invoicing" {
			out = append(out, st)
		}
	}
	return out
}

func workBlocked(ms *modelState) []blocked {
	out := []blocked{}
	for _, b := range ms.blocked {
		if b.App == "time" || b.App == "invoicing" {
			out = append(out, b)
		}
	}
	return out
}

var projectPair = regexp.MustCompile(`^invoicing:time:\d+\|time:entry:\d+$`)

// PUT /views/projects/review {pair, outcome}: same | separate | "" (undo).
func (s *Server) handleProjectReview(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		Pair    string `json:"pair"`
		Outcome string `json:"outcome"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if in.Outcome != "" && in.Outcome != projecteco.Same && in.Outcome != projecteco.Separate {
		writeErr(w, http.StatusBadRequest, "outcome is same, separate or empty")
		return
	}
	if !projectPair.MatchString(in.Pair) {
		writeErr(w, http.StatusBadRequest, `pair is "invoicing:time:<id>|time:entry:<id>"`)
		return
	}
	if err := s.store.SetDecision(ctx, u.ID, in.Pair, in.Outcome); err != nil {
		s.fail(w, err, "review")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// PUT /views/projects/clients {project_id, client_id}: which Invoicing client
// a Pocket Time project is for (0 = not client work, -1 = undo).
func (s *Server) handleProjectClient(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		ProjectID int64 `json:"project_id"`
		ClientID  int64 `json:"client_id"`
	}
	if err := decode(r, &in); err != nil || in.ProjectID <= 0 || in.ClientID < -1 {
		writeErr(w, http.StatusBadRequest, "project_id is a Pocket Time project; client_id an Invoicing client, 0 (not client work) or -1 (undo)")
		return
	}
	if err := s.store.SetProjectClient(ctx, u.ID, in.ProjectID, in.ClientID); err != nil {
		s.fail(w, err, "project client")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- the timeline ----

type timelineRow struct {
	Key      string `json:"key"`
	App      string `json:"app"`
	RecordID string `json:"record_id"`
	Date     string `json:"date"`
	TS       string `json:"ts"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Kind     string `json:"kind"`
	Amount   *int64 `json:"amount"`
	Currency string `json:"currency"`
	Minutes  *int64 `json:"minutes"`
	Path     string `json:"path"`
	Group    string `json:"group_key"`
}

type timelineItem struct {
	timelineRow
	URL  string         `json:"url"`
	With []timelineItem `json:"with,omitempty"`
}

// GET /timeline?from&to&app=&q=
func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	from, to := dateRange(r, 31)
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	a, _ := measure.AnalysisByID("timeline")
	ready := measure.Evaluate(a, s.facts(ctx, u, ms))
	out := map[string]any{"from": from, "to": to, "readiness": ready, "tier": tierOf(s.tiers(ctx, u.ID), "timeline"), "sources": ms.stamps, "blocked": ms.blocked}
	if ready.State == "not_ready" {
		out["available"] = false
		writeJSON(w, http.StatusOK, out)
		return
	}
	where, args := `date >= ? AND date <= ?`, []any{from, to}
	if app := r.URL.Query().Get("app"); app != "" {
		where += ` AND group_key IN (SELECT group_key FROM read_parquet('` + strings.ReplaceAll(ms.file("timeline"), "'", "''") + `') WHERE app = ?)`
		args = append(args, app)
	}
	rows, err := readModel[timelineRow](ctx, s, ms.file("timeline"), where, args...)
	if err != nil {
		s.fail(w, err, "timeline")
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	groups := map[string]*timelineItem{}
	var order []string
	for _, row := range rows {
		if q != "" && !strings.Contains(strings.ToLower(row.Title+" "+row.Detail), q) {
			continue
		}
		it := timelineItem{timelineRow: row, URL: joinURL(ms.meta[row.App].PublicURL, row.Path)}
		if g, ok := groups[row.Group]; ok {
			// the record that names the group leads; the other is "the same thing in another app"
			if row.Key == row.Group {
				it.With = append(g.With, timelineItem{timelineRow: g.timelineRow, URL: g.URL})
				groups[row.Group] = &it
			} else {
				g.With = append(g.With, it)
			}
			continue
		}
		groups[row.Group] = &it
		order = append(order, row.Group)
	}
	items := make([]timelineItem, 0, len(order))
	for _, k := range order {
		items = append(items, *groups[k])
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Date != items[j].Date {
			return items[i].Date > items[j].Date
		}
		return items[i].TS > items[j].TS
	})
	type day struct {
		Date  string         `json:"date"`
		Items []timelineItem `json:"items"`
	}
	days := []day{}
	for _, it := range items {
		if len(days) == 0 || days[len(days)-1].Date != it.Date {
			days = append(days, day{Date: it.Date})
		}
		days[len(days)-1].Items = append(days[len(days)-1].Items, it)
	}
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.App]++
	}
	out["available"], out["days"], out["counts"], out["things"] = true, days, counts, len(items)
	writeJSON(w, http.StatusOK, out)
}

func joinURL(base, path string) string {
	if path == "" || base == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + path
}

// ---- readiness, counting rules, models, privacy ----

// GET /readiness: every analysis, whether it can be trusted and why not.
func (s *Server) handleReadiness(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	list, err := s.readiness(ctx, u)
	if err != nil {
		s.fail(w, err, "readiness")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) readiness(ctx context.Context, u *store.User) ([]measure.Readiness, error) {
	ms, err := s.models(ctx, u)
	if err != nil {
		return nil, err
	}
	defer ms.release()
	base := s.facts(ctx, u, ms)
	out := []measure.Readiness{}
	for _, a := range measure.Analyses {
		f := base
		f.Advice = nil
		switch a.ID {
		case "car-costs":
			if ms.has("garage") && ms.has("money") {
				if in, block, _, err := s.carInput(ctx, u, "", ""); err == nil && len(block) == 0 {
					f.Pending = len(carcost.Compute(*in).Pending)
				}
			}
		case "projects":
			if file := ms.file("money_flow"); file != "" {
				var n int64
				_ = s.lake.DB().QueryRowContext(ctx, `SELECT count(*) FROM read_parquet('`+strings.ReplaceAll(file, "'", "''")+`') WHERE left_out = ''`).Scan(&n)
				f.Rows["money_flow"] = n
			}
			if file := ms.file("work_sessions"); file != "" {
				if in, err := s.projectInput(ctx, u, ms, "", ""); err == nil {
					res := projecteco.Compute(*in)
					f.Pending = len(res.Pending)
					f.Advice = append(f.Advice, workAdvice(res)...)
				}
			}
		default:
			f.Pending = 0
		}
		out = append(out, measure.Evaluate(a, f))
	}
	return out, nil
}

// GET /measures: the counting rules and the analyses' needs.
func (s *Server) handleMeasures(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"rules": measure.Rules, "analyses": measure.Analyses})
}

// GET /models: the person's current model run: every source table and
// step, its rows, its checks and its privacy tier.
func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	if queryBool(r, "rebuild") {
		s.dropModels(ctx, u.ID)
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	chosen := s.tiers(ctx, u.ID)
	type tableTier struct {
		model.StepResult
		Tier string   `json:"tier"`
		Apps []string `json:"apps"`
	}
	var sources, steps []tableTier
	for _, x := range ms.rep.Sources {
		sources = append(sources, tableTier{x, model.Tier(x.Name, chosen), model.Apps(x.Name)})
	}
	for _, x := range ms.rep.Steps {
		steps = append(steps, tableTier{x, model.Tier(x.Name, chosen), model.Apps(x.Name)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": map[string]any{"id": ms.run.ID, "state": ms.run.State, "started_at": ms.run.StartedAt, "finished_at": ms.run.FinishedAt, "fingerprint": ms.run.Fingerprint},
		"version": model.Version, "ok": ms.rep.OK, "ms": ms.rep.Ms, "sources": sources, "steps": steps, "failures": ms.rep.Failures(), "apps": ms.apps})
}

// GET /privacy, PUT /privacy {app, tier}: the tier of each app.
func (s *Server) handlePrivacy(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	if r.Method == http.MethodPut {
		var in struct {
			App  string `json:"app"`
			Tier string `json:"tier"`
		}
		if err := decode(r, &in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		if tier.IsNever(in.App) {
			writeErr(w, http.StatusBadRequest, "Vault and Wallet are never pulled; that cannot be changed")
			return
		}
		if _, ok := intake.Adapters[in.App]; !ok {
			writeErr(w, http.StatusBadRequest, "unknown app")
			return
		}
		if in.Tier != "" && !tier.Valid(in.Tier) {
			writeErr(w, http.StatusBadRequest, "tier is A, B, C or empty (the default)")
			return
		}
		if in.Tier == tier.Default(in.App) {
			in.Tier = ""
		}
		if err := s.store.SetAppTier(ctx, u.ID, in.App, in.Tier); err != nil {
			s.fail(w, err, "privacy")
			return
		}
	}
	chosen := s.tiers(ctx, u.ID)
	type appTier struct {
		App     string `json:"app"`
		Name    string `json:"name"`
		Tier    string `json:"tier"`
		Default string `json:"default"`
	}
	apps := []appTier{}
	for _, a := range sourceApps {
		apps = append(apps, appTier{a.slug, a.name, tier.Of(a.slug, chosen), tier.Default(a.slug)})
	}
	views := []map[string]string{
		{"name": "Car costs", "tier": tierOf(chosen, "garage_costs", "money_transactions", "money_categories", "links_car")},
		{"name": "Project economics", "tier": tierOf(chosen, "work_sessions", "invoices_base", "projects")},
		{"name": "Timeline", "tier": tierOf(chosen, "timeline")},
		{"name": "Coverage calendar", "tier": tierOf(chosen, "days")},
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": apps, "views": views, "never": tier.Never, "meaning": tier.Meaning,
		"note": "The tiers decide what an AI connection you allow in Insights → AI may see (Tier A: details; Tier B: approved totals only; Tier C: nothing), and what may be sent to other apps. With AI off, nothing leaves this box."})
}

// workAdvice are the notes project economics adds to its readiness: hours
// and the rate need work sessions; invoices alone still count.
func workAdvice(all *projecteco.Result) []string {
	if all.Minutes == 0 && all.UnresolvedMinutes == 0 && len(all.Excluded) == 0 {
		return []string{"There are no work sessions in Invoicing or Pocket Time, so hours and the effective hourly rate are empty; invoiced and paid are complete."}
	}
	if all.RateMinutes == 0 && len(all.Invoices) > 0 {
		return []string{"No counted invoice has sessions billed on it, so there is no effective hourly rate yet."}
	}
	return nil
}
