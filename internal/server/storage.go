package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- the disk cap ----

// diskRoom decides, before a snapshot is published, whether the person's
// lake has room for it. Near the cap the person is told which apps use the
// most; past it the oldest kept snapshots (never a current one) are thinned
// first, and only if that is not enough is the pull not kept.
func (s *Server) diskRoom(ctx context.Context, uid int64, app, stage string) string {
	limit := s.cfg.DiskCap
	if limit <= 0 {
		return ""
	}
	used := s.lake.Size(uid)
	if used > limit {
		s.thin(ctx, uid, used-limit)
		used = s.lake.Size(uid)
	}
	if used > limit {
		msg := fmt.Sprintf("Insights holds %s of your data and the limit is %s, so the new %s pull was not kept (the previous one stays). Most space: %s. Ask the admin for a bigger DISK_CAP_BYTES, or unlink an app you do not need here.",
			human(used), human(limit), appName(app), s.topApps(uid))
		s.notice(ctx, uid, app, "disk", msg)
		return "over the disk cap (" + human(used) + " of " + human(limit) + ")"
	}
	if used > limit*8/10 {
		key := fmt.Sprintf("disk:near:%d:%s", uid, store.Today()[:7])
		if _, _, done := s.store.CacheGet(ctx, key); !done {
			s.notice(ctx, uid, "", "disk", fmt.Sprintf("Insights holds %s of your data, near the %s limit. Most space: %s.", human(used), human(limit), s.topApps(uid)))
			_ = s.store.CachePut(ctx, key, "1")
		}
	}
	return ""
}

// thin removes the person's oldest snapshots that are not current until
// need bytes are free (or nothing more can go).
func (s *Server) thin(ctx context.Context, uid int64, need int64) {
	snaps, err := s.store.ListSnapshots(ctx, uid, "")
	if err != nil {
		return
	}
	current := map[int64]bool{}
	if srcs, err := s.store.ListSources(ctx, uid); err == nil {
		for _, src := range srcs {
			if src.SnapshotID != nil {
				current[*src.SnapshotID] = true
			}
		}
	}
	sort.Slice(snaps, func(i, j int) bool {
		return snaps[i].Day < snaps[j].Day || snaps[i].Day == snaps[j].Day && snaps[i].ID < snaps[j].ID
	})
	var freed int64
	for _, sn := range snaps {
		if freed >= need {
			return
		}
		if current[sn.ID] {
			continue
		}
		size := s.lake.SizeOf(sn.Dir)
		fl := s.fileLock(uid, sn.App)
		fl.Lock()
		_ = s.store.DeleteSnapshotRow(ctx, uid, sn.ID)
		_ = s.lake.Remove(sn.Dir)
		fl.Unlock()
		freed += size
		s.log.Info("disk cap: thinned an old snapshot", "user", uid, "app", sn.App, "day", sn.Day, "bytes", size)
	}
}

func (s *Server) topApps(uid int64) string {
	by := s.lake.SizeByApp(uid)
	type kv struct {
		app string
		n   int64
	}
	var list []kv
	for a, n := range by {
		list = append(list, kv{a, n})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n })
	var parts []string
	for _, x := range list {
		if len(parts) == 3 {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %s", appName(x.app), human(x.n)))
	}
	if len(parts) == 0 {
		return "nothing yet"
	}
	return strings.Join(parts, ", ")
}

func appName(app string) string {
	if app == lake.ModelsApp {
		return "derived results"
	}
	if a, ok := sourceBySlug(app); ok {
		return a.name
	}
	return app
}

// housekeeping (hourly): change lists past their days go.
func (s *Server) housekeeping(ctx context.Context) {
	days := s.cfg.ChangeDays
	if days < 7 {
		days = 400
	}
	_ = s.store.PruneChanges(ctx, store.AddDays(store.Today(), -days))
}

// GET /storage: what Insights holds for the person, against the cap, and
// how history is kept.
func (s *Server) handleStorage(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	by := s.lake.SizeByApp(u.ID)
	type appUse struct {
		App       string           `json:"app"`
		Name      string           `json:"name"`
		Bytes     int64            `json:"bytes"`
		Snapshots []store.Snapshot `json:"snapshots"`
	}
	snaps, err := s.store.ListSnapshots(ctx, u.ID, "")
	if err != nil {
		s.fail(w, err, "storage")
		return
	}
	apps := []appUse{}
	for _, a := range sourceApps {
		au := appUse{App: a.slug, Name: a.name, Bytes: by[a.slug], Snapshots: []store.Snapshot{}}
		for _, sn := range snaps {
			if sn.App == a.slug {
				au.Snapshots = append(au.Snapshots, sn)
			}
		}
		apps = append(apps, au)
	}
	apps = append(apps, appUse{App: lake.ModelsApp, Name: "Derived results (the built-in models)", Bytes: by[lake.ModelsApp], Snapshots: []store.Snapshot{}})
	changes, _ := s.store.Changes(ctx, u.ID, r.URL.Query().Get("app"), queryInt(r, "limit"))
	writeJSON(w, http.StatusOK, map[string]any{
		"used": s.lake.Size(u.ID), "cap": s.cfg.DiskCap, "apps": apps, "changes": changes,
		"retention": map[string]any{"daily_days": s.cfg.RetainDays, "monthly_months": s.cfg.RetainMonths, "change_days": s.cfg.ChangeDays,
			"compaction": "hourly; a deleted record leaves every kept snapshot within the hour (the plan allows 7 days)"},
	})
}
