package server

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/measure"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// ---- the wider analyses (plan 9.2 to 9.7): one handler for all of them ----

// wideTier is an analysis's tier: the strictest tier of the apps its result
// reads, of those whose data is in this run (an app that is not linked
// adds nothing to it).
func wideTier(ms *modelState, chosen map[string]string, a *wide.Analysis) (string, []string) {
	ts, apps := []string{}, []string{}
	for _, app := range model.Apps(a.Table()) {
		if ms.has(app) {
			ts = append(ts, tier.Of(app, chosen))
			apps = append(apps, app)
		}
	}
	return firstNonEmpty(tier.Strictest(ts...), tier.A), apps
}

type wideCard struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Area    string   `json:"area"`
	Doc     string   `json:"doc"`
	Path    string   `json:"path"`
	Apps    []string `json:"apps"`
	State   string   `json:"state"`
	Missing string   `json:"missing,omitempty"`
	Tier    string   `json:"tier"`
	Rows    int64    `json:"rows"`
}

// GET /analyses: every wider analysis, by area, with whether it can be shown.
func (s *Server) handleAnalyses(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	f := s.facts(ctx, u, ms)
	f.Pending = 0
	chosen := s.tiers(ctx, u.ID)
	rows := ms.rows()
	list := []wideCard{}
	for _, a := range wide.All() {
		rd := measure.Evaluate(a.Need(), f)
		t, _ := wideTier(ms, chosen, a)
		list = append(list, wideCard{ID: a.ID, Name: a.Name, Area: a.Area, Doc: a.Doc, Path: a.Path(), Apps: append(append([]string{}, a.Apps...), a.Optional...),
			State: rd.State, Missing: rd.Missing, Tier: t, Rows: rows[a.Table()]})
	}
	writeJSON(w, http.StatusOK, map[string]any{"areas": wide.Areas, "analyses": list})
}

// wideRef is one record a row is made of.
type wideRef struct {
	App   string `json:"app"`
	Label string `json:"label"`
	URL   string `json:"url,omitempty"`
}

// wideRows reads an analysis's result rows (sorted, capped), with links.
func (s *Server) wideRows(ctx context.Context, ms *modelState, a *wide.Analysis, file string) ([]map[string]any, int64, error) {
	limit := a.Limit
	if limit <= 0 {
		limit = 500
	}
	var total int64
	if err := s.lake.DB().QueryRowContext(ctx, `SELECT count(*) FROM read_parquet(`+lake.Lit(file)+`)`).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT CAST(to_json(t) AS VARCHAR) FROM read_parquet(` + lake.Lit(file) + `) t`
	if a.Sort != "" {
		q += ` ORDER BY ` + a.Sort
	}
	q += ` LIMIT ` + itoa(limit)
	res, err := s.lake.DB().QueryContext(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	defer res.Close()
	out := []map[string]any{}
	for res.Next() {
		var raw string
		if err := res.Scan(&raw); err != nil {
			return nil, 0, err
		}
		row := map[string]any{}
		if err := json.Unmarshal([]byte(raw), &row); err != nil {
			return nil, 0, err
		}
		if app, _ := row["app"].(string); app != "" {
			if p, _ := row["path"].(string); p != "" {
				row["url"] = joinURL(ms.meta[app].PublicURL, p)
			}
		}
		if list, ok := row["refs"].([]any); ok {
			refs := []wideRef{}
			for _, x := range list {
				sx, _ := x.(string)
				parts := strings.SplitN(sx, "|", 3)
				if len(parts) != 3 {
					continue
				}
				refs = append(refs, wideRef{App: parts[0], Label: parts[2], URL: joinURL(ms.meta[parts[0]].PublicURL, parts[1])})
			}
			row["refs"] = refs
		}
		out = append(out, row)
	}
	return out, total, res.Err()
}

// GET /analyses/{id}: one analysis with its result.
func (s *Server) handleAnalysis(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	a, ok := wide.ByID(chi.URLParam(r, "id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such analysis")
		return
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	out, rd, ok := s.wideHead(ctx, u, ms, a)
	if !ok {
		writeJSON(w, http.StatusOK, out)
		return
	}
	rows, total, err := s.wideRows(ctx, ms, a, ms.file(a.Table()))
	if err != nil {
		s.fail(w, err, a.ID)
		return
	}
	out["available"], out["readiness"], out["rows"], out["total"] = true, rd, rows, total
	writeJSON(w, http.StatusOK, out)
}

// wideHead is what every analysis page shows above its result; ok is false
// when the result cannot be shown (and out says why).
func (s *Server) wideHead(ctx context.Context, u *store.User, ms *modelState, a *wide.Analysis) (map[string]any, measure.Readiness, bool) {
	f := s.facts(ctx, u, ms)
	f.Pending = 0
	rd := measure.Evaluate(a.Need(), f)
	t, apps := wideTier(ms, s.tiers(ctx, u.ID), a)
	all := append(append([]string{}, a.Apps...), a.Optional...)
	out := map[string]any{"analysis": a, "tier": t, "apps_used": apps, "sources": stampsOf(ms, all...), "readiness": rd,
		"currency": firstNonEmpty(ms.meta["money"].HomeCurrency, "EUR"), "rows": []any{}, "total": 0}
	if rd.State == "not_ready" {
		out["available"], out["blocked"] = false, blockedOf(ms, a.Apps...)
		return out, rd, false
	}
	if ms.file(a.Table()) == "" {
		out["available"], out["failed"] = false, firstNonEmpty(ms.failed()[a.Table()], "its result was not built")
		return out, rd, false
	}
	return out, rd, true
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// GET /analyses/{id}/settings, PUT {key, row?, value}: what the person told
// an analysis. A change rebuilds the models.
func (s *Server) handleAnalysisSettings(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	a, ok := wide.ByID(chi.URLParam(r, "id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such analysis")
		return
	}
	if r.Method == http.MethodPut {
		var in struct {
			Key   string `json:"key"`
			Row   string `json:"row"`
			Value string `json:"value"`
		}
		if err := decode(r, &in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		full := a.ID + "." + in.Key
		if in.Row != "" {
			full += "." + in.Row
		}
		_, st, ok := wide.SettingFor(full)
		if !ok || (st.PerRow != "") != (in.Row != "") {
			writeErr(w, http.StatusBadRequest, "no such setting")
			return
		}
		v := strings.TrimSpace(in.Value)
		if v != "" {
			if why := checkSetting(st.Kind, v); why != "" {
				writeErr(w, http.StatusBadRequest, st.Label+": "+why)
				return
			}
		}
		if err := s.store.SetWideSetting(ctx, u.ID, full, v); err != nil {
			s.fail(w, err, "settings")
			return
		}
	}
	all, err := s.store.WideSettings(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "settings")
		return
	}
	out := map[string]string{}
	for k, v := range all {
		if rest, ok := strings.CutPrefix(k, a.ID+"."); ok {
			out[rest] = v
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": a.Settings, "values": out})
}

func checkSetting(kind, v string) string {
	switch kind {
	case "int":
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 || n > 1_000_000_000 {
			return "a whole number, 0 or more"
		}
	case "num":
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "a number"
		}
	case "date":
		if !validDate(v) {
			return "a date (YYYY-MM-DD)"
		}
	case "bool":
		if v != "true" && v != "false" {
			return "true or false"
		}
	default:
		if len(v) > 500 {
			return "at most 500 characters"
		}
	}
	return ""
}
