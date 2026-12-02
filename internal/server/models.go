package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/notebook"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- the built-in models, per person ----
//
// The models read the snapshots of the apps that are readable right now
// (the grant asked of Core on this read), without their tombstoned records,
// plus the person's corrections. Their fingerprint names exactly those
// inputs; a run whose fingerprint matches is reused, any change (a publish,
// a tombstone, a link switched off, a correction) builds a new run and
// deletes the old one. Views hold the person's model lock shared while they
// read the derived Parquet files.

// modelState is what a view reads: the current run of a person's models.
type modelState struct {
	run     *store.ModelRun
	rep     *model.Report
	dir     string          // absolute folder of the run's Parquet files
	apps    map[string]bool // apps whose data is in it
	meta    map[string]lake.Meta
	stamps  []sourceStamp
	blocked []blocked
	release func()
}

func (m *modelState) has(app string) bool { return m.apps[app] }

// file is a step's Parquet file ("" when the step did not pass).
func (m *modelState) file(step string) string {
	if m.rep == nil {
		return ""
	}
	if r, ok := m.rep.Step(step); !ok || r.State != "ok" {
		return ""
	}
	f := filepath.Join(m.dir, step+".parquet")
	if _, err := os.Stat(f); err != nil {
		return ""
	}
	return f
}

// failed are the steps and source tables that did not pass, with why.
func (m *modelState) failed() map[string]string {
	out := map[string]string{}
	if m.rep == nil {
		return out
	}
	for _, list := range [][]model.StepResult{m.rep.Sources, m.rep.Steps} {
		for _, s := range list {
			if s.State == "failed" || s.State == "skipped" {
				why := s.Error
				for _, c := range s.Checks {
					if !c.OK && !c.Warn {
						why = c.Doc + " (" + c.Detail + ")"
						break
					}
				}
				out[s.Name] = why
			}
		}
	}
	return out
}

// rows are the counted rows per table (sources and steps).
func (m *modelState) rows() map[string]int64 {
	out := map[string]int64{}
	if m.rep == nil {
		return out
	}
	for _, s := range m.rep.Sources {
		out[s.Name] = s.Rows
	}
	for _, s := range m.rep.Steps {
		out[s.Name] = s.Rows
	}
	return out
}

func (s *Server) modelLock(uid int64) *sync.RWMutex {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	k := fmt.Sprintf("%d/%s", uid, lake.ModelsApp)
	if s.files[k] == nil {
		s.files[k] = &sync.RWMutex{}
	}
	return s.files[k]
}

type modelInput struct {
	snap  map[string]*store.Snapshot
	src   map[string]*store.Source
	tombs map[string][]string
	meta  map[string]lake.Meta
	pc    map[int64]int64
	wide  map[string]string // the wider analyses' settings
	fp    string
}

// gather reads which apps are readable (asking Core), their snapshots and
// tombstones, and the corrections, and fingerprints them.
func (s *Server) gather(ctx context.Context, u *store.User) (*modelInput, []sourceStamp, []blocked, error) {
	in := &modelInput{snap: map[string]*store.Snapshot{}, src: map[string]*store.Source{}, tombs: map[string][]string{}, meta: map[string]lake.Meta{}}
	var stamps []sourceStamp
	var block []blocked
	parts := []string{"v" + model.Version}
	for _, a := range sourceApps {
		src, ok, why := s.readable(ctx, u, a.slug)
		if !ok {
			block = append(block, blocked{a.slug, a.name, why})
			continue
		}
		sn, err := s.store.GetSnapshot(ctx, u.ID, *src.SnapshotID)
		if err != nil {
			block = append(block, blocked{a.slug, a.name, "its snapshot is gone"})
			continue
		}
		hide, err := s.store.Tombstones(ctx, u.ID, a.slug)
		if err != nil {
			return nil, nil, nil, err
		}
		meta, _ := s.lake.ReadMeta(sn.Dir)
		in.snap[a.slug], in.src[a.slug], in.tombs[a.slug], in.meta[a.slug] = sn, src, hide, meta
		n, last := s.store.TombstoneStamp(ctx, u.ID, a.slug)
		parts = append(parts, fmt.Sprintf("%s:%d:%d:%s:%s", a.slug, sn.ID, n, last, sn.CompactedAt))
		stamps = append(stamps, sourceStamp{App: a.slug, Name: a.name, State: src.State, Detail: src.Detail, AsOf: sn.PublishedAt,
			Stale: src.State != store.StateComplete, Demo: src.Demo, Snapshot: sn.ID})
	}
	pc, err := s.store.ProjectClients(ctx, u.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	in.pc = pc
	b, _ := json.Marshal(pc)
	parts = append(parts, "pc:"+string(b))
	ws, err := s.store.WideSettings(ctx, u.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	in.wide = ws
	b, _ = json.Marshal(ws)
	parts = append(parts, "wide:"+string(b))
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	in.fp = hex.EncodeToString(h[:12])
	return in, stamps, block, nil
}

// models returns the person's current model run, building it when the
// inputs changed. The caller must call release() when done reading.
func (s *Server) models(ctx context.Context, u *store.User) (*modelState, error) {
	in, stamps, block, err := s.gather(ctx, u)
	if err != nil {
		return nil, err
	}
	ml := s.modelLock(u.ID)
	for attempt := 0; attempt < 2; attempt++ {
		ml.RLock()
		run, err := s.store.LatestModelRun(ctx, u.ID)
		if err != nil {
			ml.RUnlock()
			return nil, err
		}
		if run != nil && run.Fingerprint == in.fp && run.Dir != "" {
			if dir, err := s.lake.Abs(run.Dir); err == nil {
				if _, err := os.Stat(dir); err == nil {
					var rep model.Report
					_ = json.Unmarshal(run.Report, &rep)
					ms := &modelState{run: run, rep: &rep, dir: dir, apps: map[string]bool{}, meta: in.meta, stamps: stamps, blocked: block, release: ml.RUnlock}
					for app := range in.snap {
						ms.apps[app] = true
					}
					return ms, nil
				}
			}
		}
		ml.RUnlock()
		if attempt == 0 {
			if err := s.buildModels(ctx, u, in); err != nil {
				return nil, err
			}
		}
	}
	return nil, errors.New("the models could not be built")
}

// buildModels runs the models for one person and replaces the old run.
func (s *Server) buildModels(ctx context.Context, u *store.User, in *modelInput) error {
	ctx = context.WithoutCancel(ctx)
	ml := s.modelLock(u.ID)
	ml.Lock()
	defer ml.Unlock()
	if run, _ := s.store.LatestModelRun(ctx, u.ID); run != nil && run.Fingerprint == in.fp && run.Dir != "" {
		return nil // built by someone else meanwhile
	}
	// hold every included app's snapshot folder for reading (sorted, so two
	// builds never wait on each other in a circle)
	apps := make([]string, 0, len(in.snap))
	for a := range in.snap {
		apps = append(apps, a)
	}
	sort.Strings(apps)
	epochs := map[string]int64{}
	for _, a := range apps {
		fl := s.fileLock(u.ID, a)
		fl.RLock()
		defer fl.RUnlock()
		epochs[a] = s.epochOf(u.ID, a)
	}
	files := map[string]string{}
	for _, a := range apps {
		for _, sc := range intake.SchemasOf(a) {
			if f := s.lake.File(in.snap[a].Dir, sc.Name); f != "" {
				files[sc.Table()] = f
			}
		}
	}
	meta := map[string]string{}
	if m, ok := in.meta["invoicing"]; ok {
		meta["invoicing.base_currency"] = m.HomeCurrency
	}
	if m, ok := in.meta["money"]; ok {
		meta["money.home_currency"] = m.HomeCurrency
	}
	for k, v := range in.wide {
		meta["wide."+k] = v
	}
	id, err := s.store.StartModelRun(ctx, u.ID, in.fp)
	if err != nil {
		return err
	}
	final := lake.ModelDir(u.ID, id)
	stage := filepath.Join(filepath.Dir(final), ".staging-"+filepath.Base(final))
	stageAbs, err := s.lake.Abs(stage)
	if err != nil {
		return err
	}
	_ = os.RemoveAll(stageAbs)
	conn, err := s.lake.Conn(ctx)
	if err != nil {
		return err
	}
	rep, err := model.Run(ctx, conn, model.Input{Files: files, Hide: in.tombs, ProjectClients: in.pc, Meta: meta, OutDir: stageAbs})
	if err == nil {
		// the person's notebook database: the same tables, in a file of its
		// own that notebook SQL opens read-only (package notebook)
		if nbErr := notebook.Build(ctx, conn, filepath.Join(stageAbs, notebook.File), notebookTables(rep, in.snap)); nbErr != nil {
			s.log.Warn("notebook database", "user", u.ID, "err", nbErr)
		}
	}
	conn.Close()
	if err != nil {
		_ = os.RemoveAll(stageAbs)
		_ = s.store.FinishModelRun(ctx, u.ID, id, "failed", "", map[string]string{"error": err.Error()})
		return err
	}
	// a link switched off while this ran: its data may not be kept
	for _, a := range apps {
		if s.epochOf(u.ID, a) != epochs[a] {
			_ = os.RemoveAll(stageAbs)
			_ = s.store.FinishModelRun(ctx, u.ID, id, "failed", "", map[string]string{"error": "a link was switched off while the models ran"})
			return nil
		}
	}
	rel, err := s.lake.Promote(stage)
	if err != nil {
		_ = os.RemoveAll(stageAbs)
		_ = s.store.FinishModelRun(ctx, u.ID, id, "failed", "", map[string]string{"error": err.Error()})
		return err
	}
	state := "ok"
	if !rep.OK {
		state = "failed"
	}
	prev, _ := s.store.LatestModelRun(ctx, u.ID)
	if err := s.store.FinishModelRun(ctx, u.ID, id, state, rel, rep); err != nil {
		return err
	}
	// a failed check is a notice, once per new failure
	if !rep.OK {
		prevFailed := prev != nil && prev.State == "failed"
		if !prevFailed {
			s.notice(ctx, u.ID, "", "check", "A check failed on the built-in models, so the views that need it are not shown: "+strings.Join(rep.Failures(), "; ")+".")
		}
	}
	// only the newest run is kept
	runs, _ := s.store.ModelRuns(ctx, u.ID)
	for _, r := range runs {
		if r.ID == id {
			continue
		}
		if r.Dir != "" {
			_ = s.lake.Remove(r.Dir)
		}
		_ = s.store.DeleteModelRun(ctx, u.ID, r.ID)
	}
	s.log.Info("models built", "user", u.ID, "run", id, "ok", rep.OK, "ms", rep.Ms)
	return nil
}

// notebookTables are the tables a run copies into the notebook database:
// the clean source tables of the apps in the run, and the steps that passed
// and read at least one of those apps.
func notebookTables(rep *model.Report, snap map[string]*store.Snapshot) []string {
	var out []string
	for _, src := range rep.Sources {
		if src.State == "ok" && snap[model.AppOf(src.Name)] != nil {
			out = append(out, src.Name)
		}
	}
	for _, st := range rep.Steps {
		if st.State != "ok" {
			continue
		}
		for _, a := range model.Apps(st.Name) {
			if snap[a] != nil {
				out = append(out, st.Name)
				break
			}
		}
	}
	return out
}

// dropModels deletes every derived result of a person (a link switched off,
// records deleted, a correction): the next read builds them again. The
// caller must not hold any of the person's file locks.
func (s *Server) dropModels(ctx context.Context, uid int64) {
	ml := s.modelLock(uid)
	ml.Lock()
	defer ml.Unlock()
	runs, _ := s.store.ModelRuns(ctx, uid)
	for _, r := range runs {
		if r.State == "running" {
			continue
		}
		if r.Dir != "" {
			_ = s.lake.Remove(r.Dir)
		}
		_ = s.store.DeleteModelRun(ctx, uid, r.ID)
	}
	_ = s.lake.Remove(filepath.Join(fmt.Sprint(uid), lake.ModelsApp))
}

// rebuildSoon builds a person's models in the background (after a pull).
func (s *Server) rebuildSoon(uid int64) {
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		u, err := s.store.GetUser(ctx, uid)
		if err != nil {
			return
		}
		ms, err := s.models(ctx, u)
		if err != nil {
			s.log.Warn("models", "user", uid, "err", err)
			return
		}
		ms.release()
	}()
}

// readModel reads a derived (or any lake) Parquet file into T, one JSON
// object per row.
func readModel[T any](ctx context.Context, s *Server, file, where string, args ...any) ([]T, error) {
	out := []T{}
	if file == "" {
		return out, nil
	}
	q := `SELECT CAST(to_json(t) AS VARCHAR) FROM read_parquet(` + lake.Lit(file) + `) t`
	if where != "" {
		q += ` WHERE ` + where
	}
	rows, err := s.lake.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var v T
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
