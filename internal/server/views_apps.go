package server

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/appview"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/measure"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
)

// ---- ready-made views: one per linked app, plus the views that combine apps ----

type appCard struct {
	App      string `json:"app"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Readable bool   `json:"readable"`
	Why      string `json:"why,omitempty"`
	Demo     bool   `json:"demo,omitempty"`
	Records  int64  `json:"records"`
	Tier     string `json:"tier"`
}

type comboCard struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Path    string   `json:"path"`
	Apps    []string `json:"apps"`
	State   string   `json:"state"`
	Missing string   `json:"missing,omitempty"`
	Doc     string   `json:"doc"`
}

// GET /views: every ready-made view and whether it can be shown.
func (s *Server) handleViews(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	chosen := s.tiers(ctx, u.ID)
	why := map[string]string{}
	for _, b := range ms.blocked {
		why[b.App] = b.Why
	}
	rows := ms.rows()
	apps := []appCard{}
	for _, a := range sourceApps {
		c := appCard{App: a.slug, Name: a.name, Path: "/apps/" + a.slug, Readable: ms.has(a.slug), Why: why[a.slug], Records: rows["app_"+a.slug], Tier: tierOf(chosen, "app_"+a.slug)}
		if src, err := s.store.GetSource(ctx, u.ID, a.slug); err == nil {
			c.Demo = src.Demo
		}
		apps = append(apps, c)
	}
	f := s.facts(ctx, u, ms)
	combos := []comboCard{}
	for _, a := range measure.Analyses {
		rd := measure.Evaluate(a, f)
		combos = append(combos, comboCard{ID: a.ID, Name: a.Name, Path: a.Path, Apps: append(append([]string{}, a.Apps...), a.Optional...), State: rd.State, Missing: rd.Missing, Doc: a.Doc})
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": apps, "combined": combos})
}

// GET /views/app/{app}?from&to: one app's ready-made view.
func (s *Server) handleAppView(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	app := chi.URLParam(r, "app")
	a, ok := sourceBySlug(app)
	if !ok || tier.IsNever(app) {
		writeErr(w, http.StatusNotFound, "no such app")
		return
	}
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
	step := "app_" + app
	out := map[string]any{"app": app, "name": a.name, "sources": stampsOf(ms, app), "tier": tierOf(s.tiers(ctx, u.ID), step)}
	if !ms.has(app) {
		out["available"], out["blocked"] = false, blockedOf(ms, app)
		writeJSON(w, http.StatusOK, out)
		return
	}
	file := ms.file(step)
	if file == "" {
		out["available"], out["failed"] = false, ms.failed()[step]
		writeJSON(w, http.StatusOK, out)
		return
	}
	rows, err := readModel[appview.Row](ctx, s, file, "")
	if err != nil {
		s.fail(w, err, "app view")
		return
	}
	pending := map[string]string{}
	if app == "money" {
		if c, _, err := s.counted(ctx, u, ms); err == nil {
			for _, p := range c.Pending {
				pending[strings.TrimPrefix(p.Second.Key, "money:")] = "the same day, amount and payee as " + p.First.Title + " (" + strings.TrimPrefix(p.First.Key, "money:") + "): waits for your review"
			}
		}
	}
	out["available"], out["view"] = true, appview.Build(app, rows, from, to, ms.meta[app].PublicURL, pending)
	writeJSON(w, http.StatusOK, out)
}
