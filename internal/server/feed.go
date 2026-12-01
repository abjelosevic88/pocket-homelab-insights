package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- only what changed (plan stage 6) ----
//
// An app built with the Pocket SDK's change feed answers
// GET /api/v1/pocket/changes under the same link as its export. Insights
// keeps a mirror of the app's records (only the fields the adapter keeps,
// next to the snapshots, deleted with them when the link goes off), asks
// for what changed since its cursor, deletions included, merges that in and
// runs the usual adapter over the result: the batch is the one a full export
// would give, and the rest of the pull (inspection, checks, atomic publish,
// tombstones) is the same.
//
// A full listing (every record, a complete inventory) instead of only the
// changes: with no mirror, after a restore (the gate), while a source is
// hidden, when the feed cannot vouch for the cursor (pruned, the app's
// database restored), and at least every FEED_FULL_DAYS days. An app
// without a feed, or a feed that fails, is read through its export.

const changesPath = "/api/v1/pocket/changes"

// recordsPath is the route that filters at the source (pocket:records): the
// feed's shape, always a full listing.
const recordsPath = "/api/v1/pocket/records"

const mirrorFile = "feed-mirror.json.gz"

func (s *Server) mirrorPath(uid int64, app string) (string, error) {
	return s.lake.Abs(filepath.Join(fmt.Sprint(uid), app, mirrorFile))
}

// feedRead is what reading the feed came to.
type feedRead struct {
	use     bool   // the feed answered: batch/err below are this pull's
	refused bool   // 401/403: the link may be off
	note    string // why the export is read instead (logged)
	batch   *intake.Batch
	n       int64
	err     error
	mirror  *intake.Mirror
	mode    string // full | changes
	why     string // why a full listing
}

func (s *Server) readFeed(ctx context.Context, u *store.User, a sourceApp, spec intake.FeedSpec, base, token, trigger string, insp *intake.Inspector, p *store.Pull) feedRead {
	path, err := s.mirrorPath(u.ID, a.slug)
	if err != nil {
		return feedRead{note: err.Error()}
	}
	fl := s.fileLock(u.ID, a.slug)
	fl.RLock()
	old := intake.LoadMirror(path)
	fl.RUnlock()

	why := ""
	src, _ := s.store.GetSource(ctx, u.ID, a.slug)
	route := changesPath
	switch {
	case a.records:
		// the filtered route lists everything every time
		route, why = recordsPath, "the listed fields of every record"
	case old == nil:
		why = "no mirror yet"
	case trigger == "gate":
		why = "after a restore"
	case src == nil || src.Hidden:
		why = "the source is hidden"
	case src.SnapshotID == nil:
		why = "nothing published yet"
	case fullDue(old.FullAt, s.cfg.FeedFullDays):
		why = fmt.Sprintf("the weekly full listing (last %s)", firstNonEmpty(old.FullAt, "never"))
	}

	var total int64
	first := true
	get := func(q string) (*intake.FeedPage, *feedRead) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+route+"?"+q, nil)
		if err != nil {
			return nil, &feedRead{note: err.Error()}
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", s.httpc.ua)
		t0 := time.Now()
		resp, err := s.httpc.c.Do(req)
		p.WaitMs += ceilMs(time.Since(t0))
		if err != nil {
			return nil, &feedRead{note: "the feed could not be reached: " + err.Error()}
		}
		defer resp.Body.Close()
		wasFirst := first
		first = false
		switch {
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return nil, &feedRead{refused: true}
		case wasFirst && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented):
			return nil, &feedRead{note: "no change feed"}
		case resp.StatusCode != http.StatusOK:
			return nil, &feedRead{note: fmt.Sprintf("the feed answered %d", resp.StatusCode)}
		}
		pg, n, err := spec.ReadFeed(resp.Body, s.cfg.PullMaxBytes-total, insp)
		total += n
		if err != nil {
			if errors.Is(err, intake.ErrTooBig) {
				return nil, &feedRead{use: true, n: total, err: err}
			}
			return nil, &feedRead{note: "the feed could not be read: " + err.Error()}
		}
		return pg, nil
	}

	var m *intake.Mirror
	mode := "changes"
	if why == "" {
		m = old.Clone()
		for pages := 0; ; pages++ {
			if pages >= 10000 {
				return feedRead{note: "the feed did not come to an end"}
			}
			pg, fr := get("since=" + url.QueryEscape(m.Cursor))
			if fr != nil {
				return *fr
			}
			if pg.Reset {
				why = "the app could not say what changed: " + firstNonEmpty(pg.Reason, "reset")
				break
			}
			m.Apply(pg)
			if !pg.More {
				break
			}
		}
	}
	if why != "" {
		mode = "full"
		if a.records {
			mode = "records"
		}
		pg, fr := get("full=1")
		if fr != nil {
			return *fr
		}
		if !pg.Full {
			return feedRead{note: "the feed did not give a full listing"}
		}
		if a.records && (!pg.Filtered || pg.Format != intake.RecordsFormat) {
			return feedRead{note: "the answer is not filtered at the source (pocket:records)"}
		}
		m = &intake.Mirror{App: a.slug, FullAt: time.Now().UTC().Format(time.RFC3339)}
		m.Apply(pg)
	}

	// the export-shaped document, through the usual adapter (the size cap
	// was applied to what crossed the link)
	doc, err := spec.Document(m)
	if err != nil {
		return feedRead{use: true, n: total, err: err}
	}
	b, _, err := intake.Adapters[a.slug].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err == nil {
		err = spec.Trim(m, b.Kept)
	}
	return feedRead{use: true, n: total, batch: b, err: err, mirror: m, mode: mode, why: why}
}

func fullDue(fullAt string, days int) bool {
	t, err := time.Parse(time.RFC3339, fullAt)
	return err != nil || time.Since(t) >= time.Duration(days)*24*time.Hour
}

// keepMirror writes the mirror once its snapshot is published, unless the
// link went off meanwhile (the epoch moved; revoking removes the folder
// under the same file lock).
func (s *Server) keepMirror(uid int64, app string, epoch int64, m *intake.Mirror) {
	if m == nil {
		return
	}
	path, err := s.mirrorPath(uid, app)
	if err != nil {
		return
	}
	fl := s.fileLock(uid, app)
	fl.Lock()
	defer fl.Unlock()
	if s.epochOf(uid, app) != epoch {
		return
	}
	if err := intake.SaveMirror(path, m); err != nil {
		s.log.Warn("feed: keeping the mirror", "user", uid, "app", app, "err", err)
	}
}
