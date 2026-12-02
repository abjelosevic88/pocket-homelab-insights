package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/measure"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/spend"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- the first analyses: cash-flow forecast and unusual spending ----

func spendLinks(ms *modelState) spend.Links {
	return spend.Links{Money: ms.meta["money"].PublicURL, Places: ms.meta["places"].PublicURL}
}

// moneyDecisions are the person's reviews of possible duplicates in Money.
func (s *Server) moneyDecisions(ctx context.Context, uid int64) (map[string]string, error) {
	dec, err := s.store.Decisions(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for k, d := range dec {
		if moneyPair.MatchString(k) || (strings.HasPrefix(k, "garage:") && strings.Contains(k, "|money:")) {
			out[k] = d.Outcome
		}
	}
	return out, nil
}

// counted reads money_flow and counts it.
func (s *Server) counted(ctx context.Context, u *store.User, ms *modelState) (spend.Counted, []spend.Flow, error) {
	flows, err := readModel[spend.Flow](ctx, s, ms.file("money_flow"), "")
	if err != nil {
		return spend.Counted{}, nil, err
	}
	dec, err := s.moneyDecisions(ctx, u.ID)
	if err != nil {
		return spend.Counted{}, nil, err
	}
	return spend.Count(flows, dec, spendLinks(ms)), flows, nil
}

func stampsOf(ms *modelState, apps ...string) []sourceStamp {
	out := []sourceStamp{}
	for _, st := range ms.stamps {
		for _, a := range apps {
			if st.App == a {
				out = append(out, st)
			}
		}
	}
	return out
}

func blockedOf(ms *modelState, apps ...string) []blocked {
	out := []blocked{}
	for _, b := range ms.blocked {
		for _, a := range apps {
			if b.App == a {
				out = append(out, b)
			}
		}
	}
	return out
}

// monthRow is one month of the cash-flow history.
type monthRow struct {
	spend.Totals
	Unresolved int64 `json:"unresolved"` // possible duplicates waiting (both directions)
	LeftOut    int   `json:"left_out"`
}

// GET /views/cash-flow
func (s *Server) handleCashFlow(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	a, _ := measure.AnalysisByID("cash-flow")
	f := s.facts(ctx, u, ms)
	out := map[string]any{"sources": stampsOf(ms, "money"), "rules": measure.RulesFor("cash-flow"), "tier": tierOf(s.tiers(ctx, u.ID), "money_flow")}
	pre := measure.Evaluate(a, f)
	if pre.State == "not_ready" {
		out["available"], out["readiness"], out["blocked"] = false, pre, blockedOf(ms, "money")
		writeJSON(w, http.StatusOK, out)
		return
	}
	c, _, err := s.counted(ctx, u, ms)
	if err != nil {
		s.fail(w, err, "cash flow")
		return
	}
	links := spendLinks(ms)
	now := time.Now()
	m0 := spend.Month(now.Format("2006-01"))
	fc := spend.Make(c.Confirmed, m0, links)
	months := spend.MonthTotals(c.Confirmed)
	for i := range fc.Months {
		if t, ok := months[spend.Month(fc.Months[i].Month)]; ok {
			cp := *t
			fc.Months[i].Actual = &cp
		}
		fc.Months[i].Partial = fc.Months[i].Month >= string(m0)
	}
	// history: the last 24 months, with what waits and what is left out
	hist := map[string]*monthRow{}
	for m, t := range months {
		hist[string(m)] = &monthRow{Totals: *t}
	}
	row := func(m string) *monthRow {
		if hist[m] == nil {
			hist[m] = &monthRow{Totals: spend.Totals{Month: m}}
		}
		return hist[m]
	}
	for _, p := range c.Pending {
		if len(p.Date) >= 7 {
			row(p.Date[:7]).Unresolved += p.Amount
		}
	}
	for _, fl := range c.LeftOut {
		if fl.Kind == "transfer" || len(fl.Date) < 7 {
			continue
		}
		row(fl.Date[:7]).LeftOut++
	}
	var history []monthRow
	for _, m := range sortedKeys(hist) {
		history = append(history, *hist[m])
	}
	if len(history) > 24 {
		history = history[len(history)-24:]
	}
	// lists for the parts: this month and the last 12
	from := m0.Add(-12).Time().Format("2006-01-02")
	var leftOut []spend.Line
	transfers := 0
	for _, fl := range c.LeftOut {
		if fl.Kind == "transfer" {
			transfers++
			continue
		}
		if fl.Date == "" || fl.Date >= from {
			leftOut = append(leftOut, links.LineOf(fl, fl.LeftOut))
		}
	}
	bt, err := s.backtest(ctx, u, ms, c, now)
	if err != nil {
		s.fail(w, err, "backtest")
		return
	}
	f.Pending = len(c.Pending)
	if !fc.Available {
		f.Advice = append(f.Advice, fc.Why)
	}
	if !bt.Available {
		f.Advice = append(f.Advice, bt.Why)
	}
	out["available"], out["readiness"] = true, measure.Evaluate(a, f)
	out["view"] = map[string]any{
		"currency": ms.meta["money"].HomeCurrency, "forecast": fc, "backtest": bt, "history": nonNilRows(history),
		"pending": nonNilPairs(c.Pending), "decided": nonNilPairs(c.Decided), "left_out": nonNilLines(leftOut), "transfers": transfers,
	}
	writeJSON(w, http.StatusOK, out)
}

// backtest forecasts past months from the Money snapshots Insights held on
// each forecast date (never from today's data), and compares with what
// happened.
func (s *Server) backtest(ctx context.Context, u *store.User, ms *modelState, c spend.Counted, now time.Time) (spend.Backtest, error) {
	snaps, err := s.store.ListSnapshots(ctx, u.ID, "money")
	if err != nil {
		return spend.Backtest{}, err
	}
	dec, _ := s.moneyDecisions(ctx, u.ID)
	links := spendLinks(ms)
	var in []spend.Snapshot
	// only the snapshots a backtest can use: the last one on or before the
	// first day of each month tested
	cur := spend.Month(now.Format("2006-01"))
	want := map[int64]bool{}
	for t := cur.Add(-spend.MaxBacktest); t < cur; t = t.Add(1) {
		at := t.Time()
		var pick int64
		for _, sn := range snaps {
			if p, err := time.Parse(time.RFC3339Nano, sn.PublishedAt); err == nil && !p.After(at) {
				pick = sn.ID
			}
		}
		if pick != 0 {
			want[pick] = true
		}
	}
	for _, sn := range snaps {
		p, err := time.Parse(time.RFC3339Nano, sn.PublishedAt)
		if err != nil {
			continue
		}
		snap := spend.Snapshot{ID: sn.ID, PublishedAt: p}
		if want[sn.ID] {
			flows, err := s.snapshotFlows(ctx, u, sn)
			if err != nil {
				s.log.Warn("backtest snapshot", "user", u.ID, "snapshot", sn.ID, "err", err)
				continue
			}
			snap.Confirmed = spend.Count(flows, dec, links).Confirmed
		}
		in = append(in, snap)
	}
	return spend.Test(c.Confirmed, in, now, links), nil
}

// snapshotFlows runs the built-in models over one old Money snapshot (its
// transactions and categories, without today's tombstoned records) and
// returns its money_flow rows. Cached by snapshot, compaction and
// tombstones.
func (s *Server) snapshotFlows(ctx context.Context, u *store.User, sn store.Snapshot) ([]spend.Flow, error) {
	n, last := s.store.TombstoneStamp(ctx, u.ID, "money")
	key := fmt.Sprintf("%d:%s:%d:%s:%s", sn.ID, sn.CompactedAt, n, last, model.Version)
	s.btMu.Lock()
	if s.btFlows == nil {
		s.btFlows = map[int64]map[string][]spend.Flow{}
	}
	if v, ok := s.btFlows[u.ID][key]; ok {
		s.btMu.Unlock()
		return v, nil
	}
	s.btMu.Unlock()

	fl := s.fileLock(u.ID, "money")
	fl.RLock()
	defer fl.RUnlock()
	hide, err := s.store.Tombstones(ctx, u.ID, "money")
	if err != nil {
		return nil, err
	}
	meta, _ := s.lake.ReadMeta(sn.Dir)
	files := map[string]string{}
	for _, t := range []string{"transactions", "categories"} {
		if f := s.lake.File(sn.Dir, t); f != "" {
			files["money_"+t] = f
		}
	}
	if files["money_transactions"] == "" {
		return nil, fmt.Errorf("snapshot %d has no transactions", sn.ID)
	}
	rel := filepath.Join(fmt.Sprint(u.ID), lake.ModelsApp, ".backtest-"+strconv.FormatInt(sn.ID, 10)+"-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	dir, err := s.lake.Abs(rel)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	conn, err := s.lake.Conn(ctx)
	if err != nil {
		return nil, err
	}
	rep, err := model.Run(ctx, conn, model.Input{Files: files, Hide: map[string][]string{"money": hide}, Meta: map[string]string{"money.home_currency": meta.HomeCurrency}, OutDir: dir, Only: "money_flow"})
	conn.Close()
	if err != nil {
		return nil, err
	}
	if st, ok := rep.Step("money_flow"); !ok || st.State != "ok" {
		return nil, fmt.Errorf("money_flow failed on snapshot %d: %s", sn.ID, st.Error)
	}
	flows, err := readModel[spend.Flow](ctx, s, filepath.Join(dir, "money_flow.parquet"), "")
	if err != nil {
		return nil, err
	}
	s.btMu.Lock()
	m := s.btFlows[u.ID]
	if m == nil || len(m) > 64 {
		m = map[string][]spend.Flow{}
		s.btFlows[u.ID] = m
	}
	m[key] = flows
	s.btMu.Unlock()
	return flows, nil
}

// GET /views/spending?from&to
func (s *Server) handleSpending(w http.ResponseWriter, r *http.Request) {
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
	a, _ := measure.AnalysisByID("spending")
	f := s.facts(ctx, u, ms)
	out := map[string]any{"sources": stampsOf(ms, "money", "calendar", "places", "weather"), "rules": measure.RulesFor("spending"),
		"tier": tierOf(s.tiers(ctx, u.ID), "money_flow", "day_context")}
	pre := measure.Evaluate(a, f)
	if pre.State == "not_ready" {
		out["available"], out["readiness"], out["blocked"] = false, pre, blockedOf(ms, "money")
		writeJSON(w, http.StatusOK, out)
		return
	}
	c, _, err := s.counted(ctx, u, ms)
	if err != nil {
		s.fail(w, err, "spending")
		return
	}
	days := map[string]spend.DayContext{}
	if file := ms.file("day_context"); file != "" {
		rows, err := readModel[spend.DayContext](ctx, s, file, "")
		if err != nil {
			s.fail(w, err, "spending")
			return
		}
		for _, d := range rows {
			days[d.Date] = d
		}
	}
	res := spend.Find(c, from, to, days, time.Now(), spendLinks(ms), s.unusualSkip(ctx, u.ID))
	res.Context.Calendar, res.Context.Places, res.Context.Weather = ms.has("calendar"), ms.has("places"), ms.has("weather")
	cal := ms.meta["calendar"].PublicURL
	for i := range res.Items {
		if cal != "" {
			res.Items[i].DayURL = strings.TrimRight(cal, "/") + "/day/" + res.Items[i].Date
		}
	}
	f.Pending = len(c.Pending)
	out["available"], out["readiness"], out["view"] = true, measure.Evaluate(a, f), res
	out["currency"] = ms.meta["money"].HomeCurrency
	writeJSON(w, http.StatusOK, out)
}

var moneyPair = regexp.MustCompile(`^money:tx:(\d+)\|money:tx:(\d+)$`)

// PUT /views/spending/review {pair, outcome}: a possible duplicate inside
// Money (used by the cash-flow view too).
func (s *Server) handleMoneyReview(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		Pair    string `json:"pair"`
		Outcome string `json:"outcome"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if in.Outcome != "" && in.Outcome != "same" && in.Outcome != "separate" {
		writeErr(w, http.StatusBadRequest, "outcome is same, separate or empty")
		return
	}
	m := moneyPair.FindStringSubmatch(in.Pair)
	if m == nil {
		writeErr(w, http.StatusBadRequest, "pair is \"money:tx:<id>|money:tx:<id>\"")
		return
	}
	a, _ := strconv.ParseInt(m[1], 10, 64)
	b, _ := strconv.ParseInt(m[2], 10, 64)
	if a >= b {
		writeErr(w, http.StatusBadRequest, "the pair names the earlier transaction first")
		return
	}
	// a payment Garage booked and the same payment typed by hand: the
	// car-cost review asks the same question, so it gets the same answer
	also := ""
	if ms, err := s.models(ctx, u); err == nil {
		if c, _, err := s.counted(ctx, u, ms); err == nil {
			for _, p := range append(append([]spend.Pair{}, c.Pending...), c.Decided...) {
				if p.Key == in.Pair {
					also = p.Also
				}
			}
		}
		ms.release()
	}
	if err := s.store.SetDecision(ctx, u.ID, in.Pair, in.Outcome); err != nil {
		s.fail(w, err, "review")
		return
	}
	if also != "" {
		if err := s.store.SetDecision(ctx, u.ID, also, in.Outcome); err != nil {
			s.fail(w, err, "review")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "also": also})
}

func sortedKeys[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func nonNilRows(v []monthRow) []monthRow {
	if v == nil {
		return []monthRow{}
	}
	return v
}

func nonNilPairs(v []spend.Pair) []spend.Pair {
	if v == nil {
		return []spend.Pair{}
	}
	return v
}

func nonNilLines(v []spend.Line) []spend.Line {
	if v == nil {
		return []spend.Line{}
	}
	return v
}
