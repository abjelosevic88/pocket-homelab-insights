package server

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- one pull ----
//
// A pull streams one app's export for one person through its adapter (only
// declared fields kept, a hard size cap, an inspection of what crossed the
// link), runs the checks, writes the Parquet snapshot into a staging folder,
// asks Core once more whether the link is still on, and only then publishes
// it atomically. Anything less leaves the previous snapshot in place and the
// source marked "missing" with a notice: a half-finished import never shows
// up as a drop in spending.

// pull runs one pull and returns it (finished).
func (s *Server) pull(ctx context.Context, u *store.User, app, trigger string) (*store.Pull, error) {
	a, ok := sourceBySlug(app)
	if !ok {
		return nil, store.ErrNotFound
	}
	ad := intake.Adapters[app]
	select {
	case s.pullSem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.pullSem }()
	l := s.lock(u.ID, app)
	l.Lock()
	defer l.Unlock()
	epoch := s.epochOf(u.ID, app)

	// an app Insights holds nothing of, with its link off: no pull to record
	// (dozens of apps can be linked; most people switch on a few)
	if src, err := s.store.GetSource(ctx, u.ID, app); err == nil && src.SnapshotID == nil && !src.Hidden && !src.Demo && s.links.Configured() {
		if g, why := s.grantFor(ctx, u, app); g == grantOff {
			if src.State != store.StateRevoked || src.Detail != "switched off: "+why {
				_ = s.store.SetSourceState(ctx, u.ID, app, store.StateRevoked, "switched off: "+why)
			}
			return &store.Pull{UserID: u.ID, App: app, Trigger: trigger, State: store.StateRevoked, Reason: "switched off: " + why}, nil
		}
	}

	id, err := s.store.StartPull(ctx, u.ID, app, trigger)
	if err != nil {
		return nil, err
	}
	p := &store.Pull{ID: id, UserID: u.ID, App: app, Trigger: trigger, State: store.StateMissing}
	finish := func(state, reason string) (*store.Pull, error) {
		p.State, p.Reason = state, reason
		_ = s.store.FinishPull(ctx, p)
		if state != store.StateComplete {
			_ = s.store.SetSourceState(ctx, u.ID, app, state, reason)
		}
		s.log.Info("pull", "user", u.ID, "app", app, "state", state, "reason", reason, "records", p.Records, "bytes", p.Bytes)
		return p, nil
	}

	// 1. a token from Core, as this person
	if !s.links.Configured() {
		return finish(store.StateMissing, "there is no Pocket Core on this box")
	}
	tok, err := s.links.ActAs(ctx, u.Email, app, a.scope())
	if err != nil {
		if r := linkReasonOf(err); isOffReason(r) {
			s.revokeLocked(context.WithoutCancel(ctx), u.ID, app, linkText(app, r))
			return finish(store.StateRevoked, "switched off: "+linkText(app, r))
		}
		return finish(store.StateMissing, "Pocket Core did not give a link: "+err.Error())
	}
	if tok.URL == "" || tok.AccessToken == "" {
		return finish(store.StateMissing, "Pocket Core gave no address or token")
	}

	// 2. read: only what changed, through the app's change feed when it has
	// one (feed.go), else the whole export streamed through the adapter
	insp := intake.NewInspector()
	var batch *intake.Batch
	var n int64
	var mirror *intake.Mirror
	var ms0, ms1 runtime.MemStats
	runtime.ReadMemStats(&ms0)
	t1 := time.Now()
	read := false
	if spec, ok := intake.Feeds[app]; ok && (s.cfg.ChangeFeed || a.records) {
		fr := s.readFeed(ctx, u, a, spec, tok.URL, tok.AccessToken, trigger, insp, p)
		switch {
		case fr.refused:
			if g, why := s.grantFor(ctx, u, app); g == grantOff {
				s.revokeLocked(context.WithoutCancel(ctx), u.ID, app, why)
				return finish(store.StateRevoked, "switched off: "+why)
			}
			return finish(store.StateMissing, a.name+" refused the change feed")
		case fr.use:
			read = true
			batch, n, err, mirror, p.Mode = fr.batch, fr.n, fr.err, fr.mirror, fr.mode
			if fr.why != "" {
				s.log.Info("feed: full listing", "user", u.ID, "app", app, "why", fr.why)
			}
		case a.records:
			// never the export: an app read through the filtered route has no fallback
			if rep := insp.Report(0, nil); rep.Verdict != "clean" {
				_ = s.store.SaveInspection(ctx, u.ID, app, p.ID, rep.Verdict, rep)
				s.notice(ctx, u.ID, app, "check", fmt.Sprintf("%s sent something that looks like file contents or a message body (%s). Insights stored none of it.", a.name, rep.Flags[0].Path))
				return finish(store.StateMissing, "forbidden content crossed the link")
			}
			if fr.note == "no change feed" {
				return finish(store.StateMissing, a.name+" has no route that filters at the source yet (pocket:records); update the app. Insights never reads its full export")
			}
			return finish(store.StateMissing, a.name+": "+fr.note)
		default:
			if fr.note != "no change feed" {
				s.log.Warn("feed: reading the export instead", "user", u.ID, "app", app, "why", fr.note)
			}
			if rep := insp.Report(0, nil); rep.Verdict != "clean" {
				// what crossed the link before the feed failed still counts
				_ = s.store.SaveInspection(ctx, u.ID, app, p.ID, rep.Verdict, rep)
				s.notice(ctx, u.ID, app, "check", fmt.Sprintf("%s sent something that looks like file contents or a message body (%s). Insights stored none of it.", a.name, rep.Flags[0].Path))
				return finish(store.StateMissing, "forbidden content crossed the link")
			}
			insp = intake.NewInspector()
		}
	}
	if !read {
		p.Mode = "export"
		req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(tok.URL, "/")+a.path, nil)
		if rerr != nil {
			return finish(store.StateMissing, rerr.Error())
		}
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		if strings.HasSuffix(a.path, ".ics") {
			req.Header.Set("Accept", "text/calendar")
		} else {
			req.Header.Set("Accept", "application/json")
		}
		req.Header.Set("User-Agent", s.httpc.ua)
		t0 := time.Now()
		resp, rerr := s.httpc.c.Do(req)
		p.WaitMs += ceilMs(time.Since(t0)) // the app builds its export before it answers
		if rerr != nil {
			return finish(store.StateMissing, a.name+" could not be reached: "+rerr.Error())
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			if g, why := s.grantFor(ctx, u, app); g == grantOff {
				s.revokeLocked(context.WithoutCancel(ctx), u.ID, app, why)
				return finish(store.StateRevoked, "switched off: "+why)
			}
			return finish(store.StateMissing, fmt.Sprintf("%s refused the export (%d)", a.name, resp.StatusCode))
		}
		if resp.StatusCode != http.StatusOK {
			return finish(store.StateMissing, fmt.Sprintf("%s answered %d", a.name, resp.StatusCode))
		}
		runtime.ReadMemStats(&ms0)
		t1 = time.Now()
		batch, n, err = ad.Read(resp.Body, s.cfg.PullMaxBytes, insp)
	}
	p.ReadMs = ceilMs(time.Since(t1))
	runtime.ReadMemStats(&ms1)
	p.HeapBytes = int64(ms1.TotalAlloc - ms0.TotalAlloc) // allocated while reading (approximate: other work runs too)
	p.Bytes = n
	if err != nil {
		var se *intake.SchemaError
		switch {
		case errors.Is(err, intake.ErrTooBig):
			p.Truncated = true
			msg := fmt.Sprintf("The %s export passed the size cap (%s) and was cut short; nothing from this pull was kept and the previous result stays.", a.name, human(s.cfg.PullMaxBytes))
			s.notice(ctx, u.ID, app, "cut_short", msg)
			return finish(store.StateMissing, "cut short at the size cap")
		case errors.As(err, &se):
			s.notice(ctx, u.ID, app, "check", se.Msg)
			return finish(store.StateMissing, se.Msg)
		}
		return finish(store.StateMissing, err.Error())
	}
	p.Records, p.Dropped, p.DateMin, p.DateMax, p.Schema = batch.Records, batch.Dropped, batch.DateMin, batch.DateMax, batch.Schema

	// 3. what crossed the link
	rep := insp.Report(n, batch.Kept)
	_ = s.store.SaveInspection(ctx, u.ID, app, p.ID, rep.Verdict, rep)
	if rep.Verdict != "clean" {
		msg := fmt.Sprintf("%s sent something that looks like file contents or a message body (%s). Insights stored none of it, and will not publish this app's data until it can be read through a route that filters at the source.", a.name, rep.Flags[0].Path)
		s.notice(ctx, u.ID, app, "check", msg)
		return finish(store.StateMissing, "forbidden content crossed the link")
	}

	// 4. checks
	if err := batch.Check(); err != nil {
		s.notice(ctx, u.ID, app, "check", fmt.Sprintf("A check failed on the %s pull: %s. The previous result stays.", a.name, err))
		return finish(store.StateMissing, "check failed: "+err.Error())
	}

	// 5. stage, check the grant again, publish
	public := firstNonEmpty(tok.PublicURL, tok.URL)
	stage, err := s.lake.Stage(ctx, u.ID, p.ID, batch, public)
	if err != nil {
		return finish(store.StateMissing, "writing the snapshot: "+err.Error())
	}
	p.StoredBytes = s.lake.SizeOf(stage)
	res, err := s.publish(ctx, u, a, p, batch, stage, epoch, finish)
	if err == nil && res != nil && res.State == store.StateComplete {
		s.keepMirror(u.ID, app, epoch, mirror)
	}
	return res, err
}

// publish is the atomic end of a pull (also used by the demo seed).
func (s *Server) publish(ctx context.Context, u *store.User, a sourceApp, p *store.Pull, batch *intake.Batch, stage string, epoch int64, finish func(string, string) (*store.Pull, error)) (*store.Pull, error) {
	app := a.slug
	if g, why := s.grantFor(ctx, u, app); g != grantOn {
		_ = s.lake.Remove(stage)
		if g == grantOff {
			s.revokeLocked(context.WithoutCancel(ctx), u.ID, app, why)
			return finish(store.StateRevoked, "switched off before publishing: "+why)
		}
		return finish(store.StateMissing, why)
	}
	known, _ := s.knownIDs(ctx, u.ID, app)
	if why := s.diskRoom(ctx, u.ID, app, stage); why != "" {
		_ = s.lake.Remove(stage)
		return finish(store.StateMissing, why)
	}
	rel, err := s.lake.Promote(stage)
	if err != nil {
		_ = s.lake.Remove(stage)
		return finish(store.StateMissing, "publishing the snapshot: "+err.Error())
	}
	res, err := s.store.PublishSnapshot(ctx, store.Publish{
		Pull: p,
		Snapshot: &store.Snapshot{Day: store.Today(), Dir: rel, Records: batch.Records, DateMin: batch.DateMin, DateMax: batch.DateMax,
			Schema: batch.Schema},
		IDs: batch.IDs(), Known: known, Unhide: true,
	}, func() bool { return s.epochOf(u.ID, app) == epoch })
	if err != nil {
		_ = s.lake.Remove(rel)
		if errors.Is(err, store.ErrGrantGone) {
			return finish(store.StateRevoked, err.Error())
		}
		return finish(store.StateMissing, "publishing the snapshot: "+err.Error())
	}
	s.pulled.Add(1)
	if len(res.Deleted) > 0 {
		s.log.Info("pull: records gone from the app, tombstoned", "user", u.ID, "app", app, "n", len(res.Deleted))
		s.compact(ctx, u.ID, app)
		// derived results that used them are out of date at once
		s.dropModels(ctx, u.ID)
	}
	s.retain(ctx, u.ID, app)
	s.rebuildSoon(u.ID)
	s.log.Info("pull", "user", u.ID, "app", app, "state", "complete", "records", p.Records, "bytes", p.Bytes, "deleted", len(res.Deleted))
	return p, nil
}

// knownIDs are the ids in every snapshot still kept (deletion detection
// across history, which matters after a restore).
func (s *Server) knownIDs(ctx context.Context, uid int64, app string) ([]string, error) {
	snaps, err := s.store.ListSnapshots(ctx, uid, app)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, sn := range snaps {
		ids, err := s.lake.IDs(ctx, sn.Dir, app)
		if err != nil {
			continue
		}
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out, nil
}

// ---- history: which snapshots are kept ----

// retain keeps the latest snapshot of each day for RETAIN_DAILY_DAYS (30)
// and the latest of each month before that for RETAIN_MONTHS (24; 0 = all),
// dated snapshots for honest backtests later. The current one always stays.
func (s *Server) retain(ctx context.Context, uid int64, app string) {
	snaps, err := s.store.ListSnapshots(ctx, uid, app)
	if err != nil || len(snaps) < 2 {
		return
	}
	src, _ := s.store.GetSource(ctx, uid, app)
	days := s.cfg.RetainDays
	if days < 1 {
		days = 30
	}
	cut := store.AddDays(store.Today(), -days)
	oldest := ""
	if s.cfg.RetainMonths > 0 {
		oldest = store.AddDays(store.Today(), -days-31*s.cfg.RetainMonths)[:7]
	}
	keep := map[string]int64{} // bucket → newest snapshot id
	bucket := func(sn store.Snapshot) string {
		if sn.Day < cut {
			if oldest != "" && sn.Day[:7] < oldest {
				return "" // past the monthly history: not kept
			}
			return sn.Day[:7]
		}
		return sn.Day
	}
	for _, sn := range snaps {
		if b := bucket(sn); b != "" && sn.ID > keep[b] {
			keep[b] = sn.ID
		}
	}
	for _, sn := range snaps {
		b := bucket(sn)
		if (b != "" && keep[b] == sn.ID) || (src != nil && src.SnapshotID != nil && *src.SnapshotID == sn.ID) {
			continue
		}
		fl := s.fileLock(uid, app)
		fl.Lock()
		_ = s.store.DeleteSnapshotRow(ctx, uid, sn.ID)
		_ = s.lake.Remove(sn.Dir)
		fl.Unlock()
	}
}

// ---- compaction: deleted records leave old Parquet files too ----

func (s *Server) compactAll(ctx context.Context) {
	pending, err := s.store.PendingCompaction(ctx)
	if err != nil {
		return
	}
	for uid, apps := range pending {
		for _, app := range apps {
			l := s.lock(uid, app)
			l.Lock()
			s.compact(ctx, uid, app)
			l.Unlock()
		}
	}
}

// compact rewrites every retained snapshot of an app without its
// tombstoned records (the caller holds the lock).
func (s *Server) compact(ctx context.Context, uid int64, app string) {
	ids, err := s.store.Tombstones(ctx, uid, app)
	if err != nil || len(ids) == 0 {
		return
	}
	snaps, err := s.store.ListSnapshots(ctx, uid, app)
	if err != nil {
		return
	}
	for _, sn := range snaps {
		n, err := s.lake.Compact(ctx, sn.Dir, app, ids)
		if err != nil {
			s.log.Warn("compact", "user", uid, "app", app, "snapshot", sn.ID, "err", err)
			return // try again next hour
		}
		if n > 0 {
			_ = s.store.MarkCompacted(ctx, uid, sn.ID)
		}
	}
	_ = s.store.MarkTombstonesCompacted(ctx, uid, app, ids)
}

// sweepOrphans removes lake folders no snapshot row points at (a crash
// between rename and commit, a staging folder, data of a deleted person).
func (s *Server) sweepOrphans(ctx context.Context) error {
	snaps, err := s.store.AllSnapshots(ctx)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, sn := range snaps {
		known[filepath.Clean(sn.Dir)] = true
	}
	runs, err := s.store.ModelRuns(ctx, 0)
	if err != nil {
		return err
	}
	for _, r := range runs {
		if r.Dir != "" {
			known[filepath.Clean(r.Dir)] = true
		}
	}
	dirs, err := s.lake.Folders()
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !known[filepath.Clean(d)] {
			_ = s.lake.Remove(d)
			s.log.Info("lake: removed an orphan folder", "dir", d)
		}
	}
	return nil
}

// ---- the nightly schedule ----

// slot is a person's and app's minute in the pull window (spread out so
// the box never runs every pull at once).
func (s *Server) slot(uid int64, app string, day time.Time) time.Time {
	h := fnv.New32a()
	fmt.Fprintf(h, "%d/%s", uid, app)
	mins := int(h.Sum32() % uint32(s.cfg.PullWindowHours*60))
	y, m, d := day.Date()
	return time.Date(y, m, d, s.cfg.PullWindowStart, 0, 0, 0, time.Local).Add(time.Duration(mins) * time.Minute)
}

func (s *Server) nextSlot(uid int64, app string, now time.Time) time.Time {
	t := s.slot(uid, app, now)
	if !t.After(now) {
		t = s.slot(uid, app, now.AddDate(0, 0, 1))
	}
	return t
}

// schedule starts the pulls that are due (one at a time, in the background).
func (s *Server) schedule(ctx context.Context) {
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	type due struct {
		u   store.User
		app string
	}
	var list []due
	for _, u := range users {
		st, err := s.store.GetSettings(ctx, u.ID)
		if err != nil || !st.NightlyPull {
			continue
		}
		for _, a := range sourceApps {
			src, err := s.store.GetSource(ctx, u.ID, a.slug)
			if err != nil || src.Demo {
				continue
			}
			next, err := time.Parse(time.RFC3339, src.NextPullAt)
			if err != nil {
				_ = s.store.SetNextPull(ctx, u.ID, a.slug, s.nextSlot(u.ID, a.slug, now).Format(time.RFC3339))
				continue
			}
			if now.Before(next) {
				continue
			}
			_ = s.store.SetNextPull(ctx, u.ID, a.slug, s.nextSlot(u.ID, a.slug, now).Format(time.RFC3339))
			list = append(list, due{u, a.slug})
		}
	}
	if len(list) == 0 {
		return
	}
	go func() {
		for _, d := range list {
			u := d.u
			// a link that is off is not pulled; data still held is cleaned up
			if g, why := s.grantFor(ctx, &u, d.app); g != grantOn {
				if g == grantOff {
					if src, _ := s.store.GetSource(ctx, u.ID, d.app); src != nil && (src.SnapshotID != nil || src.State != store.StateRevoked && src.State != store.StateNever) {
						s.revoke(ctx, u.ID, d.app, why)
					}
				}
				continue
			}
			if _, err := s.pull(ctx, &u, d.app, "schedule"); err != nil {
				s.log.Warn("scheduled pull", "user", u.ID, "app", d.app, "err", err)
			}
		}
	}()
}

// ---- the restore gate ----

// runGate: after a restore, ask Core about every person's links (off →
// delete), then pull every source again in full; each complete pull
// tombstones what the app no longer has and shows the source again. A
// source that cannot be reached stays hidden.
func (s *Server) runGate(ctx context.Context) {
	srcs, err := s.store.AllSources(ctx)
	if err != nil {
		return
	}
	sort.Slice(srcs, func(i, j int) bool { return srcs[i].UserID < srcs[j].UserID })
	for _, src := range srcs {
		if src.Demo || !src.Hidden {
			continue
		}
		u, err := s.store.GetUser(ctx, src.UserID)
		if err != nil {
			continue
		}
		g, why := s.grantFor(ctx, u, src.App)
		switch g {
		case grantOff:
			s.revoke(ctx, u.ID, src.App, why)
			_ = s.store.SetSourceHidden(ctx, u.ID, src.App, false, "")
			continue
		case grantUnknown:
			_ = s.store.SetSourceHidden(ctx, u.ID, src.App, true, "Hidden after a restore: "+why)
			continue
		}
		p, err := s.pull(ctx, u, src.App, "gate")
		if err != nil || p.State != store.StateComplete {
			reason := "the pull did not finish"
			if p != nil {
				reason = p.Reason
			}
			_ = s.store.SetSourceHidden(ctx, u.ID, src.App, true, "Hidden after a restore until a full pull succeeds ("+reason+")")
			if p != nil && p.State == store.StateRevoked {
				_ = s.store.SetSourceHidden(ctx, u.ID, src.App, false, "")
			}
		}
	}
}

func human(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// ceilMs rounds up, so a measured time is never 0 (0 = not measured).
func ceilMs(d time.Duration) int64 { return int64((d + time.Millisecond - 1) / time.Millisecond) }
