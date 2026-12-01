package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- export cost ----
//
// What each connected app's full nightly export costs, from the pulls that
// read it (not demo data): bytes over the link, records, how long the app
// took to start answering (it builds the whole export first), how long
// intake took, what Insights allocated while reading, and the snapshot on
// disk. The verdict says whether the app needs the "only what changed" feed
// (stage 6) before it grows further. The cost is measured on the reads of
// everything (the export, or the feed's weekly full listing); the nightly
// "only what changed" reads are shown beside it.

// Thresholds of the verdict.
const (
	costWatchSeconds = 5
	costFeedSeconds  = 30
	costWatchBytes   = 10 << 20
	costFeedBytes    = 50 << 20
)

type appCost struct {
	App         string  `json:"app"`
	Name        string  `json:"name"`
	Pulls       int     `json:"pulls"` // complete pulls measured
	Records     int     `json:"records"`
	Bytes       int64   `json:"bytes"` // median
	BytesMax    int64   `json:"bytes_max"`
	PerRecord   int64   `json:"bytes_per_record"`
	WaitMs      int64   `json:"wait_ms"` // median
	WaitMsMax   int64   `json:"wait_ms_max"`
	ReadMs      int64   `json:"read_ms"`
	ReadMsMax   int64   `json:"read_ms_max"`
	HeapBytes   int64   `json:"heap_bytes"`
	StoredBytes int64   `json:"stored_bytes"`
	Ratio       float64 `json:"ratio"` // export bytes per stored byte
	ShareOfCap  float64 `json:"share_of_cap"`
	Last        string  `json:"last"`
	Verdict     string  `json:"verdict"` // fine | watch | needs_feed | unmeasured
	Why         string  `json:"why"`
	// The change feed: the mode of the latest pull (export | full |
	// changes), and the nightly reads of only what changed.
	Mode         string `json:"mode"`
	ChangePulls  int    `json:"change_pulls"`
	ChangeBytes  int64  `json:"change_bytes"` // median
	ChangeWaitMs int64  `json:"change_wait_ms"`
}

func (s *Server) exportCost(ctx context.Context, pulls []store.Pull, app, name string) appCost {
	c := appCost{App: app, Name: name, Verdict: "unmeasured", Why: "No complete pull of real data yet."}
	var bytes, wait, read, heap, stored, cbytes, cwait []int64
	lastAny := ""
	for _, p := range pulls {
		if p.App != app || p.Trigger == "demo" || p.State != store.StateComplete || p.Bytes == 0 {
			continue
		}
		if p.FinishedAt > lastAny {
			lastAny, c.Mode = p.FinishedAt, modeOf(p)
		}
		if modeOf(p) == "changes" {
			c.ChangePulls++
			cbytes, cwait = append(cbytes, p.Bytes), append(cwait, p.WaitMs)
			continue
		}
		c.Pulls++
		if c.Last == "" || p.FinishedAt > c.Last {
			c.Last, c.Records = p.FinishedAt, p.Records
		}
		bytes = append(bytes, p.Bytes)
		if p.WaitMs > 0 || p.ReadMs > 0 {
			wait, read = append(wait, p.WaitMs), append(read, p.ReadMs)
		}
		if p.HeapBytes > 0 {
			heap = append(heap, p.HeapBytes)
		}
		if p.StoredBytes > 0 {
			stored = append(stored, p.StoredBytes)
		}
	}
	c.ChangeBytes, c.ChangeWaitMs = med(cbytes), med(cwait)
	if c.Pulls == 0 {
		return c
	}
	c.Bytes, c.BytesMax = med(bytes), maxOf(bytes)
	c.WaitMs, c.WaitMsMax, c.ReadMs, c.ReadMsMax = med(wait), maxOf(wait), med(read), maxOf(read)
	c.HeapBytes, c.StoredBytes = med(heap), med(stored)
	if c.Records > 0 {
		c.PerRecord = c.Bytes / int64(c.Records)
	}
	if c.StoredBytes > 0 {
		c.Ratio = float64(c.Bytes) / float64(c.StoredBytes)
	}
	if s.cfg.PullMaxBytes > 0 {
		c.ShareOfCap = float64(c.BytesMax) / float64(s.cfg.PullMaxBytes)
	}
	secs := float64(c.WaitMsMax+c.ReadMsMax) / 1000
	switch {
	case len(wait) == 0:
		c.Verdict, c.Why = "watch", fmt.Sprintf("Measured %s over the link; the time is measured from the next pull on.", human(c.Bytes))
	case secs >= costFeedSeconds || c.BytesMax >= costFeedBytes || c.ShareOfCap >= 0.5:
		c.Verdict, c.Why = "needs_feed", fmt.Sprintf("Up to %s and %.0f s a night (%.0f%% of the size cap): this app should send only what changed (stage 6).", human(c.BytesMax), secs, c.ShareOfCap*100)
	case secs >= costWatchSeconds || c.BytesMax >= costWatchBytes || c.ShareOfCap >= 0.1:
		c.Verdict, c.Why = "watch", fmt.Sprintf("Up to %s and %.1f s a night: fine today; worth the change feed if it keeps growing.", human(c.BytesMax), secs)
	default:
		c.Verdict, c.Why = "fine", fmt.Sprintf("Up to %s and %.1f s a night: a full export is cheap.", human(c.BytesMax), secs)
	}
	if c.ChangePulls > 0 {
		c.Why += fmt.Sprintf(" It sends only what changed: %s a night (median of %d), and everything once a week.", human(c.ChangeBytes), c.ChangePulls)
	}
	return c
}

func modeOf(p store.Pull) string {
	if p.Mode == "" {
		return "export"
	}
	return p.Mode
}

// GET /export-cost: each connected app's export cost for this person; an
// admin may add ?all=1 for every person on the box together.
func (s *Server) handleExportCost(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var pulls []store.Pull
	var err error
	all := r.URL.Query().Get("all") == "1"
	if all && u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "only an admin sees every person's pulls")
		return
	}
	if all {
		pulls, err = s.store.AllPulls(ctx, 5000)
	} else {
		pulls, err = s.store.ListPulls(ctx, u.ID, "", 500)
	}
	if err != nil {
		s.fail(w, err, "export cost")
		return
	}
	out := []appCost{}
	for _, a := range sourceApps {
		out = append(out, s.exportCost(ctx, pulls, a.slug, a.name))
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": out, "cap": s.cfg.PullMaxBytes, "all": all,
		"thresholds": map[string]any{"watch_seconds": costWatchSeconds, "feed_seconds": costFeedSeconds, "watch_bytes": costWatchBytes, "feed_bytes": costFeedBytes}})
}

func med(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]int64(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

func maxOf(v []int64) int64 {
	var m int64
	for _, x := range v {
		m = max(m, x)
	}
	return m
}
