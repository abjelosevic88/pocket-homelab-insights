package server

import (
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// GET /analyses/runway/simulate?balance=&extra_monthly=&income_change=&months=&runs=[&seed=]:
// the runway simulator (plan 9.2). It replays the person's whole past weeks
// (the runway analysis's result) from the balance they enter; nothing is
// stored. The same inputs give the same result.
func (s *Server) handleRunwaySimulate(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	a, ok := wide.ByID("runway")
	if !ok {
		writeErr(w, http.StatusNotFound, "no such analysis")
		return
	}
	q := r.URL.Query()
	in := wide.RunwayInput{Months: 12, Runs: 2000}
	bad := ""
	intArg := func(key string, min, max int64, dst *int64) {
		v := strings.TrimSpace(q.Get(key))
		if v == "" {
			return
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < min || n > max {
			bad = key + ": a whole number from " + strconv.FormatInt(min, 10) + " to " + strconv.FormatInt(max, 10)
			return
		}
		*dst = n
	}
	var months, runs int64 = 12, 2000
	intArg("balance", -1e13, 1e13, &in.Balance)
	intArg("extra_monthly", -1e12, 1e12, &in.ExtraMonthly)
	intArg("months", 1, 36, &months)
	intArg("runs", 100, 10000, &runs)
	intArg("seed", 1, 1<<53-1, &in.Seed)
	if v := strings.TrimSpace(q.Get("income_change")); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || f < -100 || f > 1000 {
			bad = "income_change: a percent from -100 to 1000"
		}
		in.IncomeChange = f
	}
	if bad != "" {
		writeErr(w, http.StatusBadRequest, bad)
		return
	}
	in.Months, in.Runs = int(months), int(runs)
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	head, rd, ok := s.wideHead(ctx, u, ms, a)
	out := map[string]any{"tier": head["tier"], "currency": head["currency"], "sources": head["sources"]}
	if !ok {
		why := rd.Missing
		if f, _ := head["failed"].(string); f != "" {
			why = "a check failed (" + f + ")"
		}
		out["available"], out["reason"] = false, firstNonEmpty(why, "Not enough Money history yet.")
		writeJSON(w, http.StatusOK, out)
		return
	}
	res, err := s.lake.DB().QueryContext(ctx, `SELECT week, income, spent FROM read_parquet(`+lake.Lit(ms.file(a.Table()))+`) ORDER BY week`)
	if err != nil {
		s.fail(w, err, "runway")
		return
	}
	defer res.Close()
	var weeks []wide.RunwayWeek
	for res.Next() {
		var wk wide.RunwayWeek
		if err := res.Scan(&wk.Week, &wk.Income, &wk.Spent); err != nil {
			s.fail(w, err, "runway")
			return
		}
		weeks = append(weeks, wk)
	}
	if err := res.Err(); err != nil {
		s.fail(w, err, "runway")
		return
	}
	sim := wide.SimulateRunway(weeks, in)
	out["available"], out["reason"], out["simulation"] = sim.OK, sim.Reason, sim
	writeJSON(w, http.StatusOK, out)
}
