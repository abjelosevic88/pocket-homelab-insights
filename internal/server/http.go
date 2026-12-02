package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-core/sdk/appkit"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// Router builds the chi router.
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	if s.cfg.TrustProxy {
		r.Use(middleware.RealIP)
	}
	r.Use(middleware.RequestID)
	r.Use(s.logging)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Compress(5))

	// No /pocket-ask.js: the Ask widget would hand whole page contents to
	// Pocket AI. AI reaches Insights only through its fixed measures (ai.go).
	r.Get("/healthz", s.handleHealth)
	r.Get("/readyz", s.handleReady)
	r.Get("/api/health", s.handleHealth)
	if s.cfg.MetricsEnabled {
		r.Get("/metrics", s.handleMetrics)
	}

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(middleware.Timeout(120 * time.Second))
		r.Post("/auth/login", s.handleLogin)
		r.Post("/auth/setup", s.handleSetup)
		r.Get("/auth/status", s.handleAuthStatus)
		r.Get("/auth/oidc/start", s.rp.Start)
		r.Get("/auth/oidc/callback", s.rp.Callback)
		r.Post("/client-error", appkit.ClientErrors(s.log, s.whoFor))

		// Pocket AI, through Pocket Core's AI tools only (see ai.go)
		r.Group(func(r chi.Router) {
			r.Use(s.requireAI)
			r.Get("/ai/status", s.handleAIStatus)
			r.Get("/ai/measure", s.handleAIMeasure)
		})

		r.Group(func(r chi.Router) {
			r.Use(noAITokens)
			r.Use(s.requireAuth)
			r.Post("/auth/logout", s.handleLogout)
			r.Get("/auth/me", s.handleMe)
			r.Put("/auth/me", s.handleUpdateMe)

			r.Get("/home", s.handleHome)
			r.Get("/summary", s.handleSummary)

			// the connected apps and their pulls
			r.Get("/sources", s.handleSources)
			r.Post("/sources/{app}/pull", s.handlePullNow)
			r.Get("/sources/{app}/inspection", s.handleInspection)
			r.Get("/pulls", s.handlePulls)
			r.Get("/export-cost", s.handleExportCost)
			r.Get("/coverage", s.handleCoverage)
			r.Get("/notices", s.handleNotices)
			r.Post("/notices/read", s.handleNoticesRead)

			// views
			r.Get("/views/car-costs", s.handleCarCosts)
			r.Put("/views/car-costs/review", s.handleCarReview)
			r.Get("/queue", s.handleQueue)
			r.Get("/matches", s.handleMatches)
			r.Put("/matches", s.handleMatchDecide)
			r.Get("/views/projects", s.handleProjects)
			r.Put("/views/projects/review", s.handleProjectReview)
			r.Put("/views/projects/clients", s.handleProjectClient)
			r.Get("/demo", s.handleDemo)
			r.Post("/demo", s.handleDemo)
			r.Get("/views", s.handleViews)
			r.Get("/views/app/{app}", s.handleAppView)
			r.Get("/views/cash-flow", s.handleCashFlow)
			r.Get("/analyses", s.handleAnalyses)
			r.Get("/analyses/runway/simulate", s.handleRunwaySimulate)
			r.Get("/analyses/{id}", s.handleAnalysis)
			r.Get("/analyses/{id}/settings", s.handleAnalysisSettings)
			r.Put("/analyses/{id}/settings", s.handleAnalysisSettings)
			r.Get("/outputs/tables", s.handleTablesOutput)
			r.Put("/outputs/tables", s.handleTablesOutputSave)
			r.Delete("/outputs/tables", s.handleTablesOutputDelete)
			r.Post("/outputs/tables/send", s.handleTablesOutputSend)
			r.Get("/outputs/flows", s.handleFlowsOutput)
			r.Put("/outputs/flows", s.handleFlowsOutputSave)
			r.Delete("/outputs/flows", s.handleFlowsOutputDelete)
			r.Post("/outputs/flows/send", s.handleFlowsOutputSend)
			r.Route("/experiments", s.experimentRoutes)
			r.Get("/views/spending", s.handleSpending)
			r.Get("/views/money/month", s.handleMoneyMonth)
			r.Put("/views/spending/review", s.handleMoneyReview)
			r.Get("/timeline", s.handleTimeline)
			r.Get("/readiness", s.handleReadiness)
			r.Get("/measures", s.handleMeasures)
			r.Get("/models", s.handleModels)

			// notebooks: SQL on the server, in the person's own sandbox
			r.Get("/notebooks", s.handleNotebooks)
			r.Post("/notebooks", s.handleNotebookCreate)
			r.Get("/notebooks/tables", s.handleNotebookTables)
			r.Post("/notebooks/query", s.handleNotebookQuery)
			r.Get("/notebooks/{id}", s.handleNotebookGet)
			r.Put("/notebooks/{id}", s.handleNotebookSave)
			r.Delete("/notebooks/{id}", s.handleNotebookDelete)

			// the data quality loop and the weekly review
			r.Get("/quality", s.handleQuality)
			r.Get("/weekly", s.handleWeekly)
			r.Put("/weekly", s.handleWeeklySave)
			r.Delete("/weekly", s.handleWeeklyDelete)
			r.Get("/weekly/preview", s.handleWeeklyPreview)
			r.Post("/weekly/send", s.handleWeeklySend)
			r.Get("/ai", s.handleAISettings)
			r.Put("/ai", s.handleAISettings)
			r.Post("/ai/consents", s.handleAIConsent)
			r.Delete("/ai/consents/{client}", s.handleAIConsentDelete)
			r.Delete("/ai/pending/{client}", s.handleAIPendingDelete)
			r.Get("/ai/view", s.handleAIView)
			r.Get("/privacy", s.handlePrivacy)
			r.Put("/privacy", s.handlePrivacy)
			r.Get("/storage", s.handleStorage)

			r.Post("/notify/test", s.handleNotifyTest)

			r.Get("/users", s.handleListUsers)
			r.Post("/users", s.handleCreateUser)
			r.Put("/users/{id}", s.handleUpdateUser)
			r.Delete("/users/{id}", s.handleDeleteUser)

			// the admins' homelab view (admin.go): admins of Insights, links checked on every read
			r.Get("/admin/homelab", s.handleHomelabStatus)
			r.Post("/admin/homelab/pull", s.handleHomelabPull)
			r.Get("/admin/homelab/scorecard", s.handleHomelabScorecard)
			r.Get("/admin/homelab/upkeep", s.handleHomelabUpkeep)
			// a person's own choice to share a Money category with it
			r.Get("/admin-share", s.handleAdminShareGet)
			r.Put("/admin-share", s.handleAdminSharePut)
			r.Get("/settings", s.handleGetSettings)
			r.Put("/settings", s.handlePutSettings)
			r.Get("/settings/system", s.handleSystemInfo)

			r.Get("/tokens", s.handleListTokens)
			r.Post("/tokens", s.handleCreateToken)
			r.Delete("/tokens/{id}", s.handleDeleteToken)

			r.Get("/backup", s.handleBackup)
			r.Get("/export.json", s.handleExportJSON)
		})
	})

	r.NotFound(s.handleSPA)
	return r
}

// ---------- helpers ----------

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		s.requests.Add(1)
		if ww.Status() >= 500 {
			s.errors.Add(1)
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			return
		}
		s.log.Debug("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(), "dur", time.Since(start).String(), "ip", r.RemoteAddr)
	})
}

type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

func (s *Server) fail(w http.ResponseWriter, err error, context string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not found")
		return
	case errors.Is(err, store.ErrConflict), errors.Is(err, core.ErrOperationConflict):
		writeErr(w, http.StatusConflict, "already exists")
		return
	}
	s.log.Error(context, "err", err)
	writeErr(w, http.StatusInternalServerError, context+": "+err.Error())
}

func (s *Server) readBody(r *http.Request) ([]byte, error) {
	return io.ReadAll(http.MaxBytesReader(nil, r.Body, s.cfg.MaxBodyBytes))
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 32<<20))
	return dec.Decode(v)
}

// decodeKeys decodes JSON into v and also reports which top-level keys were
// present, so PUT handlers can tell "not sent" from "sent empty".
func decodeKeys(r *http.Request, v any) (map[string]bool, error) {
	b, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	keys := make(map[string]bool, len(raw))
	for k := range raw {
		keys[k] = true
	}
	return keys, json.Unmarshal(b, v)
}

func idParam(r *http.Request, name string) int64 {
	n, _ := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	return n
}

func queryInt(r *http.Request, name string) int {
	n, _ := strconv.Atoi(r.URL.Query().Get(name))
	return n
}

func queryBool(r *http.Request, name string) bool {
	v := strings.ToLower(r.URL.Query().Get(name))
	return v == "1" || v == "true" || v == "yes"
}

func validDate(s string) bool {
	if s == "" {
		return true
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// dateRange reads ?from&to (defaults: the last n days up to today).
func dateRange(r *http.Request, days int) (string, string) {
	to := r.URL.Query().Get("to")
	from := r.URL.Query().Get("from")
	if to == "" || !validDate(to) {
		to = store.Today()
	}
	if from == "" || !validDate(from) {
		from = store.AddDays(to, -(days - 1))
	}
	if from > to {
		from, to = to, from
	}
	return from, to
}

// ---------- health / metrics ----------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"core_outbox": s.coreOutboxHealth(r.Context()), "status": "ok", "version": Version, "uptime": time.Since(s.started).Round(time.Second).String()})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DB.PingContext(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	counts := s.store.Counts(ctx)
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintf(w, "# HELP pocket_insights_info Build info.\n# TYPE pocket_insights_info gauge\npocket_insights_info{version=%q} 1\n", Version)
	fmt.Fprintf(w, "# HELP pocket_insights_uptime_seconds Process uptime.\n# TYPE pocket_insights_uptime_seconds gauge\npocket_insights_uptime_seconds %d\n", int(time.Since(s.started).Seconds()))
	fmt.Fprintf(w, "# HELP pocket_insights_http_requests_total HTTP requests served.\n# TYPE pocket_insights_http_requests_total counter\npocket_insights_http_requests_total %d\n", s.requests.Load())
	fmt.Fprintf(w, "# HELP pocket_insights_http_errors_total HTTP 5xx responses.\n# TYPE pocket_insights_http_errors_total counter\npocket_insights_http_errors_total %d\n", s.errors.Load())
	fmt.Fprintf(w, "# HELP pocket_insights_rows Rows per table.\n# TYPE pocket_insights_rows gauge\n")
	for k, v := range counts {
		fmt.Fprintf(w, "pocket_insights_rows{table=%q} %d\n", k, v)
	}
	fmt.Fprintf(w, "# HELP pocket_insights_pulls_published_total Pulls published since start.\n# TYPE pocket_insights_pulls_published_total counter\npocket_insights_pulls_published_total %d\n", s.pulled.Load())
}

// ---------- static / SPA ----------

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if s.webFS == nil {
		http.Error(w, "web UI not built (run `make web`)", http.StatusNotFound)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	if f, err := s.webFS.Open(path); err == nil {
		f.Close()
		if strings.HasPrefix(path, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if strings.HasPrefix(path, "assets/pyworker") {
			w.Header().Set("Content-Security-Policy", s.pythonWorkerCSP())
		}
		http.FileServerFS(s.webFS).ServeHTTP(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	r.URL.Path = "/"
	http.FileServerFS(s.webFS).ServeHTTP(w, r)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
