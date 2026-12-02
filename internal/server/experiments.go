package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// ---- self-experiments (plan 9.4): kept in SQLite, compared on every
// read over the daily step of the person's current model run ----

func (s *Server) experimentRoutes(r chi.Router) {
	r.Get("/", s.handleExperiments)
	r.Post("/", s.handleExperimentCreate)
	r.Put("/{id}", s.handleExperimentSave)
	r.Delete("/{id}", s.handleExperimentDelete)
}

type expFeature struct {
	wide.DayFeature
	Tier   string `json:"tier"`
	Linked bool   `json:"linked"`
}

type expItem struct {
	store.Experiment
	// Tier: the outcome's app's tier; the types of day it is split by use
	// only apps at that tier or looser, so the result keeps it.
	Tier   string          `json:"tier"`
	Linked bool            `json:"linked"`
	Result *wide.ExpResult `json:"result,omitempty"`
}

// dailyOf reads the daily step of the current run (nil when it did not pass).
func (s *Server) dailyOf(ctx context.Context, ms *modelState) ([]string, []map[string]float64, bool, error) {
	f := ms.file("daily")
	if f == "" {
		return nil, nil, false, nil
	}
	rows, err := readModel[map[string]any](ctx, s, f, "")
	if err != nil {
		return nil, nil, false, err
	}
	dates := make([]string, len(rows))
	vals := make([]map[string]float64, len(rows))
	for i, r := range rows {
		dates[i], _ = r["date"].(string)
		m := map[string]float64{}
		for _, df := range wide.DayFeatures {
			if x, ok := r[df.Key].(float64); ok {
				m[df.Key] = x
			}
		}
		vals[i] = m
	}
	return dates, vals, true, nil
}

// GET /experiments: the person's experiments, each compared now, and the
// daily features an outcome can be.
func (s *Server) handleExperiments(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	list, err := s.store.Experiments(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "experiments")
		return
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	dates, vals, ok, err := s.dailyOf(ctx, ms)
	if err != nil {
		s.fail(w, err, "daily")
		return
	}
	chosen := s.tiers(ctx, u.ID)
	feats := []expFeature{}
	for _, f := range wide.DayFeatures {
		feats = append(feats, expFeature{DayFeature: f, Tier: tier.Of(f.App, chosen), Linked: ms.has(f.App)})
	}
	items := []expItem{}
	for _, e := range list {
		it := expItem{Experiment: e}
		if f, found := wide.DayFeatureByKey(e.Outcome); found {
			it.Tier, it.Linked = tier.Of(f.App, chosen), ms.has(f.App)
			if ok {
				t := it.Tier
				have := func(app string) bool { return ms.has(app) && tier.Allows(tier.Of(app, chosen), t) }
				res := wide.EvalExperiment(wide.Experiment(e), dates, vals, have)
				it.Result = &res
			}
		}
		items = append(items, it)
	}
	writeJSON(w, http.StatusOK, map[string]any{"experiments": items, "features": feats, "available": ok,
		"min_days": wide.ExpMinDays, "min_type_days": wide.ExpMinTypeDays})
}

func expIn(r *http.Request) (store.Experiment, string) {
	var e store.Experiment
	if err := decode(r, &e); err != nil {
		return e, "invalid json"
	}
	e.Name, e.Change, e.Outcome = strings.TrimSpace(e.Name), strings.TrimSpace(e.Change), strings.TrimSpace(e.Outcome)
	e.Start, e.End = strings.TrimSpace(e.Start), strings.TrimSpace(e.End)
	e.BaseStart, e.BaseEnd = strings.TrimSpace(e.BaseStart), strings.TrimSpace(e.BaseEnd)
	if e.Mode == "" {
		e.Mode = wide.ExpRange
	}
	return e, wide.CheckExperiment(wide.Experiment(e))
}

// POST /experiments {name, change, outcome, mode, start, end, baseline_start?, baseline_end?}
func (s *Server) handleExperimentCreate(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	e, why := expIn(r)
	if why != "" {
		writeErr(w, http.StatusBadRequest, why)
		return
	}
	if err := s.store.CreateExperiment(ctx, u.ID, &e); err != nil {
		s.fail(w, err, "experiments")
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

// PUT /experiments/{id}: the whole definition again.
func (s *Server) handleExperimentSave(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	e, why := expIn(r)
	if why != "" {
		writeErr(w, http.StatusBadRequest, why)
		return
	}
	e.ID = id
	if err := s.store.SaveExperiment(ctx, u.ID, &e); err != nil {
		s.fail(w, err, "experiments")
		return
	}
	saved, err := s.store.GetExperiment(ctx, u.ID, id)
	if err != nil {
		s.fail(w, err, "experiments")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// DELETE /experiments/{id}
func (s *Server) handleExperimentDelete(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if err := s.store.DeleteExperiment(ctx, u.ID, id); err != nil {
		s.fail(w, err, "experiments")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
