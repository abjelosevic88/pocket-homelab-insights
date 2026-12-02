package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-core/sdk/appkit"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/ai"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/appview"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/carcost"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/measure"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/projecteco"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/spend"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
)

// ---- Pocket AI tools ----
//
// Pocket AI reaches Insights only through Pocket Core's AI tools
// (pocket_insights_status and pocket_insights_measure in Core's reviewed
// catalog). Core calls with a one-minute pcu_mcp_ token for one person and
// names the AI connection that is asking. Insights then answers only when:
//
//   - the person switched AI on (it is off until they do),
//   - they allowed that connection, naming the provider and where it runs,
//     for a scope: which tiers and which apps (each at its tier then), and
//   - everything the measure reads is inside that scope: no app outside it,
//     no app whose tier has loosened since, nothing at Tier C.
//
// A connection whose name changed, a new connection, a loosened tier or a
// scope that would widen is refused with a link to Insights → AI, and the
// connection waits there for the person. A measure at Tier A is answered
// with details and record links; at Tier B with approved totals only
// (package ai). An AI token reaches nothing else in Insights.

const aiTokenPrefix = "pcu_mcp_"

type aiClient struct{ ID, Name string }

type aiKey int

const aiClientKey aiKey = 1

func clientFrom(ctx context.Context) aiClient {
	c, _ := ctx.Value(aiClientKey).(aiClient)
	return c
}

// noAITokens keeps an AI connection's token off every route but the AI
// tools (Core's catalog only calls those; this holds even if it did not).
func noAITokens(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(appkit.BearerToken(r), aiTokenPrefix) {
			writeErr(w, http.StatusForbidden, "an AI connection reaches Insights only through its AI tools")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireAI admits Core's AI-tool calls only: a pcu_mcp_ token Core says is
// active for a person, naming the connection that is asking.
func (s *Server) requireAI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := appkit.BearerToken(r)
		if !strings.HasPrefix(tok, aiTokenPrefix) {
			writeErr(w, http.StatusForbidden, "only Pocket AI, through Pocket Core's AI tools, asks here; open Insights → AI to see what it would be told")
			return
		}
		in, err := s.introspect(r.Context(), tok)
		if err != nil || in == nil || !in.Active || in.Delegated() || in.User == nil || in.User.Email == "" {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if in.Client == nil || in.Client.ID == "" {
			writeErr(w, http.StatusConflict, "Pocket Core did not say which AI connection is asking, so Insights cannot check the person's consent for it. Pocket Core needs updating (0.53 or later).")
			return
		}
		u, err := s.aiIdentity(r.Context(), in)
		if err != nil || u == nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		name := strings.TrimSpace(in.Client.Name)
		if name == "" {
			name = "AI connection " + in.Client.ID
		}
		ctx := context.WithValue(r.Context(), userKey, u)
		ctx = context.WithValue(ctx, aiClientKey, aiClient{ID: in.Client.ID, Name: name})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// aiURL is a link into Insights (absolute when BASE_URL is set).
func (s *Server) aiURL(path string) string { return s.cfg.BaseURL + path }

// ---- the gate: AI on, this connection allowed, the measure in scope ----

type gate struct {
	on      bool
	covered bool // a consent covers this connection (it may still be off)
	consent *store.AIConsent
	why     string // empty when the connection may ask
}

func (s *Server) aiGate(ctx context.Context, u *store.User, c aiClient) (gate, error) {
	on, err := s.store.AIEnabled(ctx, u.ID)
	if err != nil {
		return gate{}, err
	}
	g := gate{on: on}
	cs, err := s.store.AIConsent(ctx, u.ID, c.ID)
	if err != nil {
		return g, err
	}
	switch {
	case cs == nil:
		g.why = fmt.Sprintf("The person has not allowed this AI connection (%s) in Pocket Insights. It now waits for them at %s, where they choose the provider it uses and what it may see.", c.Name, s.aiURL("/ai"))
	case cs.ClientName != c.Name:
		g.why = fmt.Sprintf("This AI connection was allowed as %q and now calls itself %q: the person is asked again at %s.", cs.ClientName, c.Name, s.aiURL("/ai"))
	default:
		g.covered = true // the consent covers this connection; only the switch may still be off
		if on {
			g.consent = cs
		}
	}
	if !on {
		g.why = "AI is off in Pocket Insights. The person can switch it on, and choose which AI connection may ask and what it may see, at " + s.aiURL("/ai") + "."
	}
	return g, nil
}

// refused records a refused connection as waiting for the person, unless a
// consent already covers it (then only the switch is off).
func (s *Server) refused(ctx context.Context, u *store.User, c aiClient, g gate) {
	if !g.covered {
		_ = s.store.NoteAIPending(ctx, u.ID, c.ID, c.Name, g.why)
	}
}

// plan is how one measure may be answered for a connection now.
type plan struct {
	m     ai.Measure
	mode  string   // ai.ModeDetails | ai.ModeTotals | "" (unavailable)
	tier  string   // the measure's tier now
	apps  []string // the apps it reads now
	why   string   // why it is unavailable or refused
	scope bool     // refused by the consent's scope (the person can widen it)
}

// planFor works out a measure's tier from what it reads now and checks it
// against the consent (nil consent: the person's own aggregate view).
func (s *Server) planFor(m ai.Measure, ms *modelState, chosen map[string]string, cs *store.AIConsent) plan {
	p := plan{m: m}
	for _, a := range m.Apps {
		if !ms.has(a) {
			p.why = appName(a) + " is not readable: " + firstNonEmpty(blockedWhy(ms, a), "not linked")
			return p
		}
	}
	seen := map[string]bool{}
	for _, t := range m.Tables {
		for _, a := range model.Apps(t) {
			if ms.has(a) && !seen[a] {
				seen[a] = true
				p.apps = append(p.apps, a)
			}
		}
	}
	sort.Strings(p.apps)
	var ts []string
	for _, a := range p.apps {
		ts = append(ts, tier.Of(a, chosen))
	}
	p.tier = tier.Strictest(ts...)
	if p.tier == "" {
		p.tier = tier.A
	}
	switch p.tier {
	case tier.C:
		var cs []string
		for _, a := range p.apps {
			if tier.Of(a, chosen) == tier.C {
				cs = append(cs, appName(a))
			}
		}
		p.why = fmt.Sprintf("Tier C: it reads %s, which never goes to any AI model.", strings.Join(cs, " and "))
		return p
	case tier.B:
		if !m.TierB || !m.Facts {
			p.why = m.Name + " is made of single records, and it reads Tier B data (approved totals only)."
			return p
		}
		p.mode = ai.ModeTotals
	default:
		p.mode = ai.ModeDetails
	}
	if cs == nil {
		return p
	}
	for _, a := range p.apps {
		now := tier.Of(a, chosen)
		was, ok := cs.Apps[a]
		switch {
		case !ok:
			p.why, p.scope = fmt.Sprintf("%s reads %s, which this AI connection was not allowed to see.", m.Name, appName(a)), true
		case rank(now) < rank(was):
			p.why, p.scope = fmt.Sprintf("%s was Tier %s when this connection was allowed and is Tier %s now; the person is asked again.", appName(a), was, now), true
		case now == tier.B && !strings.Contains(cs.Tiers, tier.B):
			p.why, p.scope = fmt.Sprintf("%s is Tier B, and this connection was allowed Tier A only.", appName(a)), true
		}
		if p.why != "" {
			p.mode = ""
			return p
		}
	}
	return p
}

func rank(t string) int { return strings.Index("ABC", t) }

func blockedWhy(ms *modelState, app string) string {
	for _, b := range ms.blocked {
		if b.App == app {
			return b.Why
		}
	}
	return ""
}

// ---- GET /ai/status (AI tool) ----

func (s *Server) handleAIStatus(w http.ResponseWriter, r *http.Request) {
	ctx, u, c := r.Context(), userFrom(r.Context()), clientFrom(r.Context())
	g, err := s.aiGate(ctx, u, c)
	if err != nil {
		s.fail(w, err, "ai status")
		return
	}
	out := map[string]any{"ai": map[bool]string{true: "on", false: "off"}[g.on], "connection": map[string]any{"name": c.Name, "allowed": g.consent != nil},
		"settings_url": s.aiURL("/ai")}
	if g.consent == nil {
		s.refused(ctx, u, c, g)
		out["why"] = g.why
		s.aiLog(ctx, u, c, "status", "", "refused", "", g.why)
		writeJSON(w, http.StatusOK, out)
		return
	}
	cs := g.consent
	out["connection"] = map[string]any{"name": c.Name, "allowed": true, "provider": cs.Provider, "runs": map[string]string{"server": "on this server", "outside": "with an outside provider"}[cs.Location],
		"tiers": strings.Split(cs.Tiers, ""), "apps": cs.Apps, "min_group": cs.MinGroup, "allowed_at": cs.CreatedAt}
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	chosen := s.tiers(ctx, u.ID)
	type mrow struct {
		ID      string   `json:"id"`
		Name    string   `json:"name"`
		Doc     string   `json:"doc"`
		Rule    any      `json:"counting_rule,omitempty"`
		Mode    string   `json:"mode"` // details | totals | unavailable
		Tier    string   `json:"tier,omitempty"`
		Apps    []string `json:"apps,omitempty"`
		Groups  []string `json:"groups,omitempty"`
		Filters []string `json:"filters,omitempty"`
		Records bool     `json:"records,omitempty"`
		Why     string   `json:"why,omitempty"`
	}
	var list []mrow
	for _, m := range ai.Measures {
		p := s.planFor(m, ms, chosen, cs)
		row := mrow{ID: m.ID, Name: m.Name, Doc: m.Doc, Mode: firstNonEmpty(p.mode, "unavailable"), Tier: p.tier, Apps: p.apps, Why: p.why}
		if p.mode != "" {
			row.Rule = ruleOf(m.Rule)
			if m.Facts {
				row.Groups = m.Groups(p.mode)
				if p.mode == ai.ModeDetails {
					for _, g := range m.Groups(ai.ModeDetails) {
						if g != "month" {
							row.Filters = append(row.Filters, g)
						}
					}
					row.Records = true
				}
			} else {
				row.Records = true
			}
		}
		list = append(list, row)
	}
	out["measures"] = list
	// what each allowed, readable app covers: months only, so a first or last
	// record of a Tier B app is never shown
	type cov struct {
		App   string `json:"app"`
		Name  string `json:"name"`
		Tier  string `json:"tier"`
		From  string `json:"from,omitempty"`
		To    string `json:"to,omitempty"`
		AsOf  string `json:"as_of,omitempty"`
		State string `json:"state"`
	}
	var covs []cov
	for _, a := range sourceApps {
		t := tier.Of(a.slug, chosen)
		if _, ok := cs.Apps[a.slug]; !ok || t == tier.C {
			continue
		}
		cv := cov{App: a.slug, Name: a.name, Tier: t, State: "not readable"}
		if ms.has(a.slug) {
			cv.State = "readable"
			if m := ms.meta[a.slug]; m.DateMin != "" {
				cv.From, cv.To = monthOnly(m.DateMin), monthOnly(m.DateMax)
			}
			for _, st := range ms.stamps {
				if st.App == a.slug {
					cv.AsOf = st.AsOf
					if st.Stale {
						cv.State = "readable; the last pull failed, so this is the previous one"
					}
				}
			}
		}
		covs = append(covs, cv)
	}
	out["coverage"] = covs
	out["min_group"] = cs.MinGroup
	out["today"] = s.now().Format("2006-01-02")
	out["amounts"] = "Amounts are minor units of the answer's currency (12345 = 123.45)."
	s.aiLog(ctx, u, c, "status", "", "answered", "", "")
	writeJSON(w, http.StatusOK, out)
}

func monthOnly(d string) string {
	if len(d) >= 7 {
		return d[:7]
	}
	return d
}

func ruleOf(id string) any {
	for _, r := range measure.Rules {
		if r.ID == id {
			return map[string]string{"grain": r.Grain, "date": r.Date, "currency": r.Currency, "confirmed": r.Confirmed, "unresolved": r.Unresolved, "left_out": r.LeftOut}
		}
	}
	return nil
}

// ---- GET /ai/measure (AI tool) ----

func (s *Server) handleAIMeasure(w http.ResponseWriter, r *http.Request) {
	ctx, u, c := r.Context(), userFrom(r.Context()), clientFrom(r.Context())
	asked := r.URL.RawQuery
	g, err := s.aiGate(ctx, u, c)
	if err != nil {
		s.fail(w, err, "ai")
		return
	}
	if g.consent == nil {
		s.refused(ctx, u, c, g)
		s.aiLog(ctx, u, c, "measure", asked, "refused", "", g.why)
		writeErr(w, http.StatusConflict, g.why)
		return
	}
	q, m, err := aiQuery(r.URL.Query())
	if err != nil {
		s.aiLog(ctx, u, c, "measure", asked, "refused", "", err.Error())
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, mode, err := s.answer(ctx, u, m, q, g.consent)
	if err != nil {
		var ref *ai.Refusal
		if errors.As(err, &ref) {
			outcome := "refused"
			if strings.HasPrefix(ref.Msg, "unavailable: ") {
				outcome, ref.Msg = "unavailable", strings.TrimPrefix(ref.Msg, "unavailable: ")
			}
			s.aiLog(ctx, u, c, "measure", asked, outcome, mode, ref.Msg)
			writeErr(w, http.StatusConflict, ref.Msg)
			return
		}
		s.fail(w, err, "ai measure")
		return
	}
	s.aiLog(ctx, u, c, "measure", asked, "answered", mode, "")
	writeJSON(w, http.StatusOK, out)
}

// aiQuery reads the fixed parameters; anything else is refused.
func aiQuery(v url.Values) (ai.Query, ai.Measure, error) {
	for k := range v {
		switch k {
		case "measure", "from", "to", "group", "filter", "records", "limit":
		default:
			return ai.Query{}, ai.Measure{}, fmt.Errorf("unknown parameter %q", k)
		}
	}
	m, ok := ai.ByID(v.Get("measure"))
	if !ok {
		ids := make([]string, 0, len(ai.Measures))
		for _, x := range ai.Measures {
			ids = append(ids, x.ID)
		}
		return ai.Query{}, ai.Measure{}, fmt.Errorf("measure is one of %s", strings.Join(ids, ", "))
	}
	q := ai.Query{From: v.Get("from"), To: v.Get("to"), Group: v.Get("group"), Filter: v.Get("filter"), Records: v.Get("records") == "true" || v.Get("records") == "1"}
	if l := v.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 100 {
			return q, m, errors.New("limit is 1 to 100")
		}
		q.Limit = n
	}
	return q, m, nil
}

// answer answers one measure for a connection (cs) or for the person's own
// aggregate view (cs nil, mode forced to totals with minGroup).
func (s *Server) answer(ctx context.Context, u *store.User, m ai.Measure, q ai.Query, cs *store.AIConsent) (map[string]any, string, error) {
	ms, err := s.models(ctx, u)
	if err != nil {
		return nil, "", err
	}
	defer ms.release()
	chosen := s.tiers(ctx, u.ID)
	p := s.planFor(m, ms, chosen, cs)
	if p.mode == "" {
		if p.scope {
			return nil, "", &ai.Refusal{Msg: p.why + " The person can change what it may see at " + s.aiURL("/ai") + "."}
		}
		return nil, "", &ai.Refusal{Msg: "unavailable: " + p.why}
	}
	minGroup := 5
	if cs != nil {
		minGroup = cs.MinGroup
	}
	out := map[string]any{"measure": m.ID, "name": m.Name, "doc": m.Doc, "mode": p.mode, "tier": p.tier, "apps": p.apps, "counting_rule": ruleOf(m.Rule)}
	var stamps []sourceStamp
	for _, a := range p.apps {
		stamps = append(stamps, stampsOf(ms, a)...)
	}
	out["sources"] = stamps
	if !m.Facts {
		res, err := s.answerSpecial(ctx, u, ms, m, q)
		if err != nil {
			return nil, p.mode, err
		}
		for k, v := range res {
			out[k] = v
		}
		out["view_url"] = s.aiURL(m.View)
		return out, p.mode, nil
	}
	facts, cur, err := s.aiFacts(ctx, u, ms, m)
	if err != nil {
		return nil, p.mode, err
	}
	demo := false
	for _, st := range stamps {
		demo = demo || st.Demo
	}
	for i := range facts {
		if !strings.HasPrefix(facts[i].URL, "http") {
			facts[i].URL = "" // no app address (demo data): no link rather than a broken one
		}
	}
	if demo {
		out["demo"] = "Invented demo data: the records are not in any app, so they have no link."
	}
	res, err := ai.Answer(m, facts, q, ai.Policy{Mode: p.mode, MinGroup: minGroup, Today: s.now()})
	if err != nil {
		return nil, p.mode, err
	}
	out["currency"] = cur
	out["result"] = res
	if p.mode == ai.ModeTotals {
		v := url.Values{"measure": {m.ID}, "from": {res.Range.From[:7]}, "to": {res.Range.To[:7]}, "k": {strconv.Itoa(minGroup)}}
		if q.Group != "" {
			v.Set("group", q.Group)
		}
		out["view_url"] = s.aiURL("/ai/view?" + v.Encode())
		out["links"] = "Tier B: approved totals only. Link the person to view_url (the same totals in Insights), never to single records."
	} else {
		out["view_url"] = s.aiURL(m.View)
		out["links"] = "Tier A: each record's url opens it in its app; view_url opens the view in Insights."
	}
	if cur != "" {
		out["amounts"] = fmt.Sprintf("Amounts are minor units of %s (12345 = 123.45).", cur)
	}
	return out, p.mode, nil
}

// answerSpecial answers the Tier A-only measures that are not sums of
// records: the forecast and unusual spending.
func (s *Server) answerSpecial(ctx context.Context, u *store.User, ms *modelState, m ai.Measure, q ai.Query) (map[string]any, error) {
	if q.Group != "" || q.Filter != "" {
		return nil, &ai.Refusal{Msg: m.ID + " takes no group or filter"}
	}
	c, _, err := s.counted(ctx, u, ms)
	if err != nil {
		return nil, err
	}
	links := spendLinks(ms)
	now := s.now()
	cur := ms.meta["money"].HomeCurrency
	switch m.ID {
	case "forecast":
		m0 := spend.Month(now.Format("2006-01"))
		fc := spend.Make(c.Confirmed, m0, links)
		bt, err := s.backtest(ctx, u, ms, c, now)
		if err != nil {
			return nil, err
		}
		months := spend.MonthTotals(c.Confirmed)
		for i := range fc.Months {
			if t, ok := months[spend.Month(fc.Months[i].Month)]; ok {
				cp := *t
				fc.Months[i].Actual = &cp
			}
			fc.Months[i].Partial = fc.Months[i].Month >= string(m0)
		}
		from, to := string(m0), string(m0.Add(2))
		return map[string]any{"currency": cur, "result": map[string]any{"forecast": fc, "backtest": bt},
			"range": ai.Range{From: from + "-01", To: lastOfMonth(to), Text: "forecast for " + from + " to " + to + ", from the six complete months before " + from}}, nil
	case "unusual":
		from, to := q.From, q.To
		if len(from) == 7 {
			from += "-01"
		}
		if len(to) == 7 {
			to = lastOfMonth(to)
		}
		if (from != "" && !validDate(from)) || (to != "" && !validDate(to)) {
			return nil, &ai.Refusal{Msg: "from and to are YYYY-MM or YYYY-MM-DD"}
		}
		days := map[string]spend.DayContext{}
		if file := ms.file("day_context"); file != "" {
			rows, err := readModel[spend.DayContext](ctx, s, file, "")
			if err != nil {
				return nil, err
			}
			for _, d := range rows {
				days[d.Date] = d
			}
		}
		res := spend.Find(c, from, to, days, now, links, s.unusualSkip(ctx, u.ID))
		res.Context.Calendar, res.Context.Places, res.Context.Weather = ms.has("calendar"), ms.has("places"), ms.has("weather")
		return map[string]any{"currency": cur, "result": res, "range": ai.Range{From: res.From, To: res.To, Text: res.From + " to " + res.To}}, nil
	}
	return nil, &ai.Refusal{Msg: "unknown measure"}
}

func lastOfMonth(m string) string {
	t, err := time.Parse("2006-01", m)
	if err != nil {
		return m
	}
	return t.AddDate(0, 1, -1).Format("2006-01-02")
}

// aiFacts are a measure's counted records, in its currency.
func (s *Server) aiFacts(ctx context.Context, u *store.User, ms *modelState, m ai.Measure) ([]ai.Fact, string, error) {
	var out []ai.Fact
	switch m.ID {
	case "spend", "income":
		kind := map[string]string{"spend": "expense", "income": "income"}[m.ID]
		c, flows, err := s.counted(ctx, u, ms)
		if err != nil {
			return nil, "", err
		}
		links := spendLinks(ms)
		byKey := map[string]spend.Flow{}
		for _, f := range flows {
			byKey["money:"+f.RecordID] = f
		}
		add := func(f spend.Flow, part, note string) {
			if f.Kind != kind {
				return
			}
			amt := int64(0)
			if f.AmountHome != nil {
				amt = *f.AmountHome
			}
			out = append(out, ai.Fact{Key: "money:" + f.RecordID, Date: f.Date, Part: part, Amount: amt, Who: f.Payee, Title: f.Label(), URL: links.LineOf(f, "").URL, Note: note,
				Dims: map[string]string{"category": f.CategoryTop, "payee": f.Payee, "city": f.City, "place": f.Place}})
		}
		for _, f := range c.Confirmed {
			add(f, ai.Confirmed, "")
		}
		for _, p := range c.Pending {
			if f, ok := byKey[p.Second.Key]; ok {
				add(f, ai.Unresolved, "the same day, amount and payee as "+p.First.Key+": waits for the person's review")
			}
		}
		for _, f := range c.LeftOut {
			add(f, ai.LeftOut, f.LeftOut)
		}
		return out, ms.meta["money"].HomeCurrency, nil
	case "car_cost":
		in, block, _, err := s.carInput(ctx, u, "", "")
		if err != nil {
			return nil, "", err
		}
		if len(block) > 0 {
			return nil, "", &ai.Refusal{Msg: "unavailable: " + block[0].Name + " " + block[0].Why}
		}
		res := carcost.Compute(*in)
		line := func(l carcost.Line, part, note string) ai.Fact {
			veh := firstNonEmpty(l.Vehicle, "Not in Garage")
			return ai.Fact{Key: l.Key, Date: l.Date, Part: part, Amount: l.Amount, Title: l.Title, URL: l.URL, Note: note,
				Dims: map[string]string{"vehicle": veh, "kind": carcost.KindName(l.Kind)}}
		}
		for _, l := range res.Lines {
			out = append(out, line(l, ai.Confirmed, ""))
		}
		for _, p := range res.Pending {
			f := line(p.Money, ai.Unresolved, "possibly the same cost as "+p.Garage.Key+": waits for the person's review")
			f.Amount = p.Amount
			out = append(out, f)
		}
		for _, l := range res.Excluded {
			out = append(out, line(l, ai.LeftOut, l.Note))
		}
		return out, res.Currency, nil
	case "hours", "invoiced":
		in, err := s.projectInput(ctx, u, ms, "", "")
		if err != nil {
			return nil, "", err
		}
		res := projecteco.Compute(*in)
		if m.ID == "hours" {
			sess := func(l projecteco.Line, part, note string) ai.Fact {
				return ai.Fact{Key: l.Key, Date: l.Date, Part: part, Minutes: l.Minutes, Who: l.Client, Title: firstNonEmpty(l.Title, l.Project, "Work"), URL: l.URL, Note: note,
					Dims: map[string]string{"client": firstNonEmpty(l.Client, "No client"), "project": l.Project}}
			}
			for _, l := range res.Lines {
				out = append(out, sess(l, ai.Confirmed, ""))
			}
			for _, p := range res.Pending {
				out = append(out, sess(p.Time, ai.Unresolved, "possibly the same session as "+p.Invoicing.Key+": waits for the person's review"))
			}
			for _, l := range res.Excluded {
				out = append(out, sess(l, ai.LeftOut, l.Note))
			}
			return out, res.Currency, nil
		}
		inv := func(l projecteco.InvoiceLine, part, note string) ai.Fact {
			return ai.Fact{Key: l.Key, Date: l.Date, Part: part, Amount: l.Net, Paid: l.Paid, Who: l.Client, Title: "Invoice " + l.Number, URL: l.URL, Note: note,
				Dims: map[string]string{"client": l.Client}}
		}
		for _, l := range res.Invoices {
			out = append(out, inv(l, ai.Confirmed, ""))
		}
		for _, l := range res.ExclInv {
			f := inv(l, ai.LeftOut, l.Note)
			f.Amount, f.Paid = 0, 0
			out = append(out, f)
		}
		return out, res.Currency, nil
	case "events", "visits":
		app := map[string]string{"events": "calendar", "visits": "places"}[m.ID]
		rows, err := readModel[appview.Row](ctx, s, ms.file("app_"+app), "")
		if err != nil {
			return nil, "", err
		}
		base := ms.meta[app].PublicURL
		cur := ""
		for _, r := range rows {
			f := ai.Fact{Key: app + ":" + r.RecordID, Date: r.Date, Part: ai.Confirmed, Title: r.Title, URL: joinURL(base, r.Path), Note: r.LeftOut}
			if r.LeftOut != "" {
				f.Part = ai.LeftOut
			}
			v := int64(0)
			if r.Value != nil {
				v = *r.Value
			}
			if app == "calendar" {
				f.Minutes = v
				f.Dims = map[string]string{"calendar": r.Grp, "kind": r.Grp2}
			} else {
				if r.Currency != "" && cur == "" {
					cur = r.Currency
				}
				if r.Currency == "" || r.Currency == cur {
					f.Amount = v
				}
				f.Who = r.Title
				f.Dims = map[string]string{"kind": r.Grp, "city": firstNonEmpty(r.Grp2, "(no city)"), "place": r.Title}
			}
			out = append(out, f)
		}
		return out, cur, nil
	}
	return nil, "", &ai.Refusal{Msg: "unknown measure"}
}

func (s *Server) aiLog(ctx context.Context, u *store.User, c aiClient, tool, asked, outcome, mode, detail string) {
	if len(detail) > 500 {
		detail = detail[:500]
	}
	if err := s.store.AddAILog(context.WithoutCancel(ctx), u.ID, store.AILog{ClientID: c.ID, ClientName: c.Name, Tool: tool, Asked: asked, Outcome: outcome, Mode: mode, Detail: detail}); err != nil {
		s.log.Warn("ai log", "err", err)
	}
}

// ---- the person's side: GET/PUT /ai, consents, waiting connections, the log ----

// GET /ai: the switch, the consents, the connections waiting, the measures
// with how each would be answered now, the latest questions.
// PUT /ai {enabled}
func (s *Server) handleAISettings(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	if r.Method == http.MethodPut {
		var in struct {
			Enabled *bool `json:"enabled"`
		}
		if err := decode(r, &in); err != nil || in.Enabled == nil {
			writeErr(w, http.StatusBadRequest, "send {\"enabled\": true|false}")
			return
		}
		if err := s.store.SetAIEnabled(ctx, u.ID, *in.Enabled); err != nil {
			s.fail(w, err, "ai")
			return
		}
	}
	on, err := s.store.AIEnabled(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "ai")
		return
	}
	consents, err := s.store.AIConsents(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "ai")
		return
	}
	all, err := s.store.AIPendingList(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "ai")
		return
	}
	pending := []store.AIPending{}
	for _, p := range all {
		covered := false
		for _, c := range consents {
			covered = covered || (c.ClientID == p.ClientID && c.ClientName == p.ClientName)
		}
		if !covered {
			pending = append(pending, p)
		}
	}
	logs, err := s.store.AILogList(ctx, u.ID, 100)
	if err != nil {
		s.fail(w, err, "ai")
		return
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	chosen := s.tiers(ctx, u.ID)
	type appRow struct {
		App      string `json:"app"`
		Name     string `json:"name"`
		Tier     string `json:"tier"`
		Readable bool   `json:"readable"`
	}
	var apps []appRow
	for _, a := range sourceApps {
		apps = append(apps, appRow{a.slug, a.name, tier.Of(a.slug, chosen), ms.has(a.slug)})
	}
	type mrow struct {
		ID     string   `json:"id"`
		Name   string   `json:"name"`
		Doc    string   `json:"doc"`
		Mode   string   `json:"mode"`
		Tier   string   `json:"tier,omitempty"`
		Apps   []string `json:"apps,omitempty"`
		Groups []string `json:"groups,omitempty"`
		Why    string   `json:"why,omitempty"`
		View   string   `json:"view"`
	}
	var measures []mrow
	for _, m := range ai.Measures {
		p := s.planFor(m, ms, chosen, nil)
		row := mrow{ID: m.ID, Name: m.Name, Doc: m.Doc, Mode: firstNonEmpty(p.mode, "unavailable"), Tier: p.tier, Apps: p.apps, Why: p.why, View: m.View}
		if p.mode != "" && m.Facts {
			row.Groups = m.Groups(p.mode)
		}
		measures = append(measures, row)
	}
	// each consent, and whether it still covers each app as it is now
	type consentRow struct {
		store.AIConsent
		Stale []string `json:"stale"` // apps whose tier loosened since: asked again
	}
	var crows []consentRow
	for _, c := range consents {
		row := consentRow{AIConsent: c, Stale: []string{}}
		for app, was := range c.Apps {
			if rank(tier.Of(app, chosen)) < rank(was) {
				row.Stale = append(row.Stale, app)
			}
		}
		sort.Strings(row.Stale)
		crows = append(crows, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": on, "consents": nonNil(crows), "pending": pending, "log": logs, "apps": apps, "measures": measures,
		"meaning": tier.Meaning, "min_group_default": 5,
		"core_tools": []string{"pocket_insights_status", "pocket_insights_measure"}})
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// POST /ai/consents {client_id, provider, location, tiers, apps, min_group}:
// allow (or allow again, replacing what was allowed) one AI connection.
func (s *Server) handleAIConsent(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		ClientID string   `json:"client_id"`
		Provider string   `json:"provider"`
		Location string   `json:"location"`
		Tiers    string   `json:"tiers"`
		Apps     []string `json:"apps"`
		MinGroup int      `json:"min_group"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	in.Provider = strings.TrimSpace(in.Provider)
	switch {
	case in.ClientID == "":
		writeErr(w, http.StatusBadRequest, "which connection (client_id)")
		return
	case in.Provider == "" || len(in.Provider) > 120:
		writeErr(w, http.StatusBadRequest, "name the provider that runs the model (for example Anthropic, OpenAI, or a model on this server)")
		return
	case in.Location != "server" && in.Location != "outside":
		writeErr(w, http.StatusBadRequest, "location is server (on this box) or outside (an outside provider)")
		return
	case in.Tiers != "A" && in.Tiers != "AB":
		writeErr(w, http.StatusBadRequest, "tiers is A (details of Tier A apps) or AB (and approved totals of Tier B apps); Tier C never goes to AI")
		return
	case len(in.Apps) == 0:
		writeErr(w, http.StatusBadRequest, "choose at least one app")
		return
	}
	if in.MinGroup == 0 {
		in.MinGroup = 5
	}
	if in.MinGroup < 3 || in.MinGroup > 100 {
		writeErr(w, http.StatusBadRequest, "the smallest Tier B group is 3 to 100")
		return
	}
	// the connection's name: as it last asked (waiting), or as it was allowed
	name := ""
	pend, err := s.store.AIPendingList(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "ai")
		return
	}
	for _, p := range pend {
		if p.ClientID == in.ClientID {
			name = p.ClientName
		}
	}
	if name == "" {
		if c, _ := s.store.AIConsent(ctx, u.ID, in.ClientID); c != nil {
			name = c.ClientName
		}
	}
	if name == "" {
		writeErr(w, http.StatusNotFound, "no AI connection with that id has asked yet; ask it to call pocket_insights_status once")
		return
	}
	chosen := s.tiers(ctx, u.ID)
	apps := map[string]string{}
	for _, a := range in.Apps {
		if _, ok := sourceBySlug(a); !ok || tier.IsNever(a) {
			writeErr(w, http.StatusBadRequest, "unknown app "+a)
			return
		}
		t := tier.Of(a, chosen)
		if t == tier.C {
			writeErr(w, http.StatusBadRequest, appName(a)+" is Tier C: it never goes to any AI model")
			return
		}
		if t == tier.B && in.Tiers != "AB" {
			writeErr(w, http.StatusBadRequest, appName(a)+" is Tier B: allow Tier B totals too, or leave it out")
			return
		}
		apps[a] = t
	}
	c := store.AIConsent{ClientID: in.ClientID, ClientName: name, Provider: in.Provider, Location: in.Location, Tiers: in.Tiers, Apps: apps, MinGroup: in.MinGroup, CreatedAt: store.Now()}
	if err := s.store.SaveAIConsent(ctx, u.ID, c); err != nil {
		s.fail(w, err, "ai")
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// DELETE /ai/consents/{client}: withdraw a consent.
func (s *Server) handleAIConsentDelete(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	if err := s.store.DeleteAIConsent(ctx, u.ID, chi.URLParam(r, "client")); err != nil {
		s.fail(w, err, "ai")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /ai/pending/{client}: forget a waiting connection.
func (s *Server) handleAIPendingDelete(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	if err := s.store.DeleteAIPending(ctx, u.ID, chi.URLParam(r, "client")); err != nil {
		s.fail(w, err, "ai")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /ai/view?measure&from&to&group&k: the approved aggregate view an
// answer at Tier B links to. It is computed as an AI connection would get
// it (whole finished months, groups below k left out), for the person
// themself; the records stay in the views behind it.
func (s *Server) handleAIView(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	v := r.URL.Query()
	m, ok := ai.ByID(v.Get("measure"))
	if !ok || !m.Facts || !m.TierB {
		writeErr(w, http.StatusBadRequest, "no aggregate view for that measure")
		return
	}
	k, _ := strconv.Atoi(v.Get("k"))
	if k < 3 {
		k = 5
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	p := s.planFor(m, ms, s.tiers(ctx, u.ID), nil)
	if p.mode == "" {
		ms.release()
		writeJSON(w, http.StatusOK, map[string]any{"measure": m, "available": false, "why": p.why})
		return
	}
	facts, cur, err := s.aiFacts(ctx, u, ms, m)
	ms.release()
	if err != nil {
		var ref *ai.Refusal
		if errors.As(err, &ref) {
			writeJSON(w, http.StatusOK, map[string]any{"measure": m, "available": false, "why": strings.TrimPrefix(ref.Msg, "unavailable: ")})
			return
		}
		s.fail(w, err, "ai view")
		return
	}
	res, err := ai.Answer(m, facts, ai.Query{From: v.Get("from"), To: v.Get("to"), Group: v.Get("group")}, ai.Policy{Mode: ai.ModeTotals, MinGroup: k, Today: s.now()})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"measure": m, "available": true, "tier": p.tier, "currency": cur, "min_group": k, "result": res, "groups": m.Groups(ai.ModeTotals)})
}

// aiIdentityDefault maps a Core introspection to the local account.
func (s *Server) aiIdentityDefault(ctx context.Context, in *core.Introspection) (*store.User, error) {
	return s.coreIdentityUser(ctx, in)
}
