package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/notify"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/spend"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- settings ----

func mask(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "••••"
	}
	return s[:4] + "••••" + s[len(s)-4:]
}

// publicSettings is what one person sees.
func (s *Server) publicSettings(ctx context.Context, u *store.User, st store.Settings) map[string]any {
	if st.CarCategories == nil {
		st.CarCategories = []int64{}
	}
	return map[string]any{
		"core_configured": s.core.Configured(), "core_registered": s.coreStatus()["registered"],
		"title": st.Title, "date_format": st.DateFormat, "time_format": st.TimeFormat, "week_start": st.WeekStart,
		"nightly_pull": st.NightlyPull, "car_categories": st.CarCategories,
		"unusual_skip_categories": nonNilStrings(st.UnusualSkipCategories), "unusual_skip_payees": nonNilStrings(st.UnusualSkipPayees),
		"pull_window_start": s.cfg.PullWindowStart, "pull_window_hours": s.cfg.PullWindowHours, "pull_max_bytes": s.cfg.PullMaxBytes,
		"notify_url": st.NotifyURL, "notify_format": st.NotifyFormat, "notify_configured": st.NotifyURL != "",
		"setup_complete": st.SetupComplete, "base_url": s.cfg.BaseURL,
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.GetSettings(r.Context(), actorID(r.Context()))
	if err != nil {
		s.fail(w, err, "settings")
		return
	}
	writeJSON(w, http.StatusOK, s.publicSettings(r.Context(), userFrom(r.Context()), st))
}

// handlePutSettings saves the caller's personal settings. The box-wide title
// is only taken from an admin.
func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	me := userFrom(r.Context())
	cur, err := s.store.GetSettings(r.Context(), me.ID)
	if err != nil {
		s.fail(w, err, "settings")
		return
	}
	var in store.Settings
	keys, err := decodeKeys(r, &in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if keys["title"] && me.Role == "admin" {
		cur.Title = strings.TrimSpace(in.Title)
		if cur.Title == "" {
			cur.Title = store.DefaultTitle
		}
	}
	if keys["date_format"] {
		cur.DateFormat = in.DateFormat
	}
	if keys["time_format"] {
		cur.TimeFormat = in.TimeFormat
	}
	if keys["week_start"] && (in.WeekStart == 1 || in.WeekStart == 7 || in.WeekStart == 6) {
		cur.WeekStart = in.WeekStart
	}
	if keys["nightly_pull"] {
		cur.NightlyPull = in.NightlyPull
	}
	if keys["car_categories"] {
		if len(in.CarCategories) > 200 {
			writeErr(w, http.StatusBadRequest, "too many categories")
			return
		}
		cur.CarCategories = []int64{}
		for _, id := range in.CarCategories {
			if id > 0 {
				cur.CarCategories = append(cur.CarCategories, id)
			}
		}
	}
	for _, k := range []struct {
		key      string
		in, into *[]string
	}{{"unusual_skip_categories", &in.UnusualSkipCategories, &cur.UnusualSkipCategories}, {"unusual_skip_payees", &in.UnusualSkipPayees, &cur.UnusualSkipPayees}} {
		if !keys[k.key] {
			continue
		}
		if len(*k.in) > 500 {
			writeErr(w, http.StatusBadRequest, "too many entries")
			return
		}
		*k.into = cleanList(*k.in)
	}
	if keys["notify_url"] {
		cur.NotifyURL = strings.TrimSpace(in.NotifyURL)
		if cur.NotifyURL != "" && !keys["notify_format"] {
			cur.NotifyFormat = notify.Guess(cur.NotifyURL)
		}
	}
	if keys["notify_format"] {
		switch in.NotifyFormat {
		case "apprise", "ntfy", "json":
			cur.NotifyFormat = in.NotifyFormat
		default:
			writeErr(w, http.StatusBadRequest, "notify_format is apprise, ntfy or json")
			return
		}
	}
	if err := s.store.SaveUserSettings(r.Context(), me.ID, cur); err != nil {
		s.fail(w, err, "save settings")
		return
	}
	if me.Role == "admin" {
		if err := s.store.SaveBoxSettings(r.Context(), cur); err != nil {
			s.fail(w, err, "save settings")
			return
		}
	}
	writeJSON(w, http.StatusOK, s.publicSettings(r.Context(), me, cur))
}

// cleanList trims, drops empty and repeated (ignoring case) entries.
func cleanList(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || len(v) > 200 || seen[strings.ToLower(v)] {
			continue
		}
		seen[strings.ToLower(v)] = true
		out = append(out, v)
	}
	return out
}

// unusualSkip is what the person said is never unusual.
func (s *Server) unusualSkip(ctx context.Context, uid int64) spend.Skip {
	st, err := s.store.GetSettings(ctx, uid)
	if err != nil {
		return spend.Skip{}
	}
	return spend.Skip{Categories: st.UnusualSkipCategories, Payees: st.UnusualSkipPayees}
}

func (s *Server) handleNotifyTest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, _ := s.store.GetSettings(ctx, actorID(ctx))
	n := notify.New(st.NotifyURL, st.NotifyFormat)
	if err := n.Send(ctx, notify.Message{Title: "Pocket Insights", Body: "Notifications work.", Priority: "info", Tags: []string{"bar_chart"}}); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- system / backup ----

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	var size int64
	if fi, err := os.Stat(s.cfg.DBPath); err == nil {
		size = fi.Size()
	}
	uid := actorID(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"version": Version, "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH,
		"duckdb":    s.lake.Version(r.Context()),
		"core":      s.coreStatus(),
		"auth_mode": s.cfg.AuthMode, "data_dir": s.cfg.DataDir, "db_path": s.cfg.DBPath, "db_bytes": size, "lake_bytes": s.lake.Size(uid),
		"uptime": time.Since(s.started).Round(time.Second).String(), "timezone": time.Now().Location().String(),
		"counts": s.store.CountsFor(r.Context(), uid), "pulled": s.pulled.Load(),
	})
}

// handleBackup downloads the whole database, an admin-only box operation.
// The Parquet snapshots are not in it: they are copies that the next pull
// makes again (and a restore runs the gate anyway).
func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	dir := filepath.Join(s.cfg.DataDir, "backups")
	name := fmt.Sprintf("pocket-insights-%s.db", time.Now().Format("20060102-150405"))
	dst := filepath.Join(dir, name)
	if err := s.store.Backup(r.Context(), dst); err != nil {
		s.fail(w, err, "backup")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, dst)
}
