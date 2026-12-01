package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/carcost"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/projecteco"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/spend"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// sourceView is a source as the UI shows it, with the grant asked of Core
// right now.
type sourceView struct {
	store.Source
	Name       string          `json:"name"`
	Reason     string          `json:"reason"`
	Readable   bool            `json:"readable"`
	Why        string          `json:"why,omitempty"`
	Snapshot   *store.Snapshot `json:"snapshot,omitempty"`
	Inspection *struct {
		Verdict string `json:"verdict"`
		At      string `json:"at"`
	} `json:"inspection,omitempty"`
	LastPull *store.Pull `json:"last_pull,omitempty"`
}

func (s *Server) sourceView(ctx context.Context, u *store.User, a sourceApp) sourceView {
	src, ok, why := s.readable(ctx, u, a.slug)
	v := sourceView{Name: a.name, Reason: a.reason, Readable: ok, Why: why}
	if src != nil {
		v.Source = *src
		if src.SnapshotID != nil {
			if sn, err := s.store.GetSnapshot(ctx, u.ID, *src.SnapshotID); err == nil {
				v.Snapshot = sn
			}
		}
	}
	if verdict, at, _, err := s.store.Inspection(ctx, u.ID, a.slug); err == nil {
		v.Inspection = &struct {
			Verdict string `json:"verdict"`
			At      string `json:"at"`
		}{verdict, at}
	}
	if pulls, err := s.store.ListPulls(ctx, u.ID, a.slug, 1); err == nil && len(pulls) > 0 {
		v.LastPull = &pulls[0]
	}
	return v
}

// GET /sources
func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	out := []sourceView{}
	for _, a := range sourceApps {
		out = append(out, s.sourceView(ctx, u, a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": out, "lake_bytes": s.lake.Size(u.ID), "core": s.core.Configured() || s.links.Configured()})
}

// POST /sources/{app}/pull: a pull now, in the background.
func (s *Server) handlePullNow(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	app := chi.URLParam(r, "app")
	a, ok := sourceBySlug(app)
	if !ok {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if src, err := s.store.GetSource(ctx, u.ID, app); err == nil && src.Demo {
		writeErr(w, http.StatusConflict, a.name+" holds invented demo data here; there is nothing to pull")
		return
	}
	if g, why := s.grantFor(ctx, u, app); g != grantOn {
		writeErr(w, http.StatusConflict, a.name+": "+why)
		return
	}
	me := *u
	go func() {
		c, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
		defer cancel()
		if _, err := s.pull(c, &me, app, "manual"); err != nil {
			s.log.Warn("manual pull", "app", app, "err", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

// GET /sources/{app}/inspection: what crossed the link on the last pull.
func (s *Server) handleInspection(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	verdict, at, rep, err := s.store.Inspection(ctx, u.ID, chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, err, "inspection")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"verdict": verdict, "at": at, "report": rep})
}

// GET /pulls?app=
func (s *Server) handlePulls(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	list, err := s.store.ListPulls(ctx, u.ID, r.URL.Query().Get("app"), queryInt(r, "limit"))
	if err != nil {
		s.fail(w, err, "pulls")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// GET /notices, POST /notices/read
func (s *Server) handleNotices(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	list, err := s.store.ListNotices(ctx, u.ID, queryInt(r, "limit"))
	if err != nil {
		s.fail(w, err, "notices")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleNoticesRead(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	if err := s.store.ReadNotices(ctx, u.ID); err != nil {
		s.fail(w, err, "notices")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- the coverage calendar ----

// Day states in the coverage calendar.
const (
	dayRecords = "records" // a complete day with records
	dayZero    = "zero"    // a complete day with no records
	dayStale   = "stale"   // after the last complete pull: missing or stale
	dayHidden  = "hidden"  // revoked, hidden by the restore gate, or Core silent
)

// GET /coverage?days=
func (s *Server) handleCoverage(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	days := queryInt(r, "days")
	if days <= 0 {
		days = 91
	}
	if days > 366 {
		days = 366
	}
	to := store.Today()
	if v := r.URL.Query().Get("to"); validDate(v) && v != "" {
		to = v
	}
	from := store.AddDays(to, -(days - 1))
	type row struct {
		App    string   `json:"app"`
		Name   string   `json:"name"`
		State  string   `json:"state"`
		Why    string   `json:"why,omitempty"`
		Counts []int    `json:"counts"`
		Days   []string `json:"days"` // records | zero | stale | hidden
		Upto   string   `json:"upto"` // last complete pull (local date)
	}
	var dates []string
	for d := from; d <= to; d = store.AddDays(d, 1) {
		dates = append(dates, d)
	}
	out := []row{}
	for _, a := range sourceApps {
		src, ok, why := s.readable(ctx, u, a.slug)
		rw := row{App: a.slug, Name: a.name, Why: why, Counts: make([]int, len(dates)), Days: make([]string, len(dates))}
		if src != nil {
			rw.State = src.State
			if src.Hidden {
				rw.State = "hidden"
			}
		}
		var counts map[string]int
		if ok {
			fl := s.fileLock(u.ID, a.slug)
			fl.RLock()
			if cur, err := s.store.GetSource(ctx, u.ID, a.slug); err == nil && cur.SnapshotID != nil {
				if sn, err := s.store.GetSnapshot(ctx, u.ID, *cur.SnapshotID); err == nil {
					hide, _ := s.store.Tombstones(ctx, u.ID, a.slug)
					counts, _ = s.lake.DayCounts(ctx, sn.Dir, a.slug, hide, from, to)
					rw.Upto = localDay(cur.LastCompleteAt, sn.Day)
				}
			}
			fl.RUnlock()
		}
		for i, d := range dates {
			switch {
			case !ok:
				rw.Days[i] = dayHidden
				if src != nil && !src.Hidden && (src.State == store.StateNever || src.State == store.StateMissing) && !strings.HasPrefix(why, "switched off") && !strings.Contains(why, "did not answer") {
					rw.Days[i] = dayStale
				}
			case d > rw.Upto:
				rw.Days[i] = dayStale
			case counts[d] > 0:
				rw.Days[i], rw.Counts[i] = dayRecords, counts[d]
			default:
				rw.Days[i] = dayZero
			}
		}
		out = append(out, rw)
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "dates": dates, "apps": out})
}

func localDay(ts, fallback string) string {
	if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
		return t.Local().Format("2006-01-02")
	}
	return fallback
}

// ---- car costs (Garage + Money) ----

type blocked struct {
	App  string `json:"app"`
	Name string `json:"name"`
	Why  string `json:"why"`
}

type sourceStamp struct {
	App      string `json:"app"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Detail   string `json:"detail,omitempty"`
	AsOf     string `json:"as_of"` // when the data shown was pulled
	Stale    bool   `json:"stale"` // the last pull failed; this is the previous result
	Demo     bool   `json:"demo,omitempty"`
	Snapshot int64  `json:"snapshot"`
}

// carInput gathers what the car-cost view reads. Both apps must be
// readable: switching either link off hides the view at once.
func (s *Server) carInput(ctx context.Context, u *store.User, from, to string) (*carcost.Input, []blocked, []sourceStamp, error) {
	in := &carcost.Input{From: from, To: to}
	var block []blocked
	var stamps []sourceStamp
	for _, a := range []sourceApp{appGarage, appMoney} {
		_, ok, why := s.readable(ctx, u, a.slug)
		if !ok {
			block = append(block, blocked{a.slug, a.name, why})
			continue
		}
		// read under the shared file lock, from the snapshot current now
		fl := s.fileLock(u.ID, a.slug)
		fl.RLock()
		err := s.readCar(ctx, u, a, in, &stamps)
		fl.RUnlock()
		if err == errGone {
			block = append(block, blocked{a.slug, a.name, "switched off a moment ago"})
			continue
		}
		if err != nil {
			return nil, nil, nil, err
		}
	}
	st, _ := s.store.GetSettings(ctx, u.ID)
	in.CarCategories = st.CarCategories
	dec, err := s.store.Decisions(ctx, u.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	in.Decisions = map[string]string{}
	for k, d := range dec {
		in.Decisions[k] = d.Outcome
	}
	return in, block, stamps, nil
}

var errGone = errors.New("gone")

// readCar reads one app's rows into in (the caller holds the file lock).
func (s *Server) readCar(ctx context.Context, u *store.User, a sourceApp, in *carcost.Input, stamps *[]sourceStamp) error {
	src, err := s.store.GetSource(ctx, u.ID, a.slug)
	if err != nil {
		return err
	}
	if src.SnapshotID == nil || src.Hidden {
		return errGone
	}
	{
		sn, err := s.store.GetSnapshot(ctx, u.ID, *src.SnapshotID)
		if err != nil {
			return err
		}
		meta, _ := s.lake.ReadMeta(sn.Dir)
		hide, err := s.store.Tombstones(ctx, u.ID, a.slug)
		if err != nil {
			return err
		}
		*stamps = append(*stamps, sourceStamp{App: a.slug, Name: a.name, State: src.State, Detail: src.Detail, AsOf: sn.PublishedAt,
			Stale: src.State != store.StateComplete, Demo: src.Demo, Snapshot: sn.ID})
		switch a.slug {
		case "garage":
			in.Costs, err = s.lake.Costs(ctx, sn.Dir, hide)
			in.GarageURL, in.HaveGarage = meta.PublicURL, true
		case "money":
			in.Txs, err = s.lake.Txs(ctx, sn.Dir, hide)
			if err == nil {
				in.Categories, err = s.lake.Categories(ctx, sn.Dir)
			}
			in.MoneyURL, in.HomeCurrency, in.HaveMoney = meta.PublicURL, meta.HomeCurrency, true
		}
		return err
	}
}

// GET /views/car-costs?from&to
func (s *Server) handleCarCosts(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if !validDate(from) || !validDate(to) {
		writeErr(w, http.StatusBadRequest, "from and to are dates (YYYY-MM-DD)")
		return
	}
	if from != "" && to != "" && from > to {
		from, to = to, from
	}
	in, block, stamps, err := s.carInput(ctx, u, from, to)
	if err != nil {
		s.fail(w, err, "car costs")
		return
	}
	if len(block) > 0 {
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "blocked": block, "sources": stamps})
		return
	}
	res := carcost.Compute(*in)
	writeJSON(w, http.StatusOK, map[string]any{"available": true, "sources": stamps, "view": res, "categories": in.Categories})
}

// PUT /views/car-costs/review {pair, outcome}: same | separate | "" (undo).
func (s *Server) handleCarReview(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		Pair    string `json:"pair"`
		Outcome string `json:"outcome"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if in.Outcome != "" && in.Outcome != carcost.Same && in.Outcome != carcost.Separate {
		writeErr(w, http.StatusBadRequest, "outcome is same, separate or empty")
		return
	}
	parts := strings.Split(in.Pair, "|")
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "garage:") || !strings.HasPrefix(parts[1], "money:") || carcost.PairKey(parts[0], parts[1]) != in.Pair {
		writeErr(w, http.StatusBadRequest, "pair is \"garage:<id>|money:<id>\"")
		return
	}
	if err := s.store.SetDecision(ctx, u.ID, in.Pair, in.Outcome); err != nil {
		s.fail(w, err, "review")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// GET /queue: possible duplicates waiting for the person (all dates): car
// costs (Garage ↔ Money) and work sessions (Time ↔ Invoicing).
func (s *Server) handleQueue(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	out := map[string]any{"available": false, "pending": []carcost.Pair{}, "decided": []carcost.Pair{}}
	in, block, _, err := s.carInput(ctx, u, "", "")
	if err != nil {
		s.fail(w, err, "queue")
		return
	}
	if len(block) > 0 {
		out["blocked"] = block
	} else {
		res := carcost.Compute(*in)
		out["available"], out["currency"], out["pending"], out["decided"] = true, res.Currency, res.Pending, res.Decided
	}
	work := map[string]any{"available": false, "pending": []projecteco.Pair{}, "decided": []projecteco.Pair{}}
	if ms, err := s.models(ctx, u); err == nil {
		if ms.has("invoicing") && ms.file("work_sessions") != "" {
			if pin, err := s.projectInput(ctx, u, ms, "", ""); err == nil {
				res := projecteco.Compute(*pin)
				work["available"], work["pending"], work["decided"] = true, res.Pending, res.Decided
			}
		} else {
			work["blocked"] = workBlocked(ms)
		}
		ms.release()
	}
	out["work"] = work
	mon := map[string]any{"available": false, "pending": []spend.Pair{}, "decided": []spend.Pair{}}
	if ms, err := s.models(ctx, u); err == nil {
		if ms.has("money") && ms.file("money_flow") != "" {
			if c, _, err := s.counted(ctx, u, ms); err == nil {
				mon["available"], mon["pending"], mon["decided"], mon["currency"] = true, nonNilPairs(c.Pending), nonNilPairs(c.Decided), ms.meta["money"].HomeCurrency
			}
		} else {
			mon["blocked"] = blockedOf(ms, "money")
		}
		ms.release()
	}
	out["money"] = mon
	writeJSON(w, http.StatusOK, out)
}

// GET /home: what the overview needs in one call.
func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	srcs := []sourceView{}
	for _, a := range sourceApps {
		srcs = append(srcs, s.sourceView(ctx, u, a))
	}
	out := map[string]any{"sources": srcs}
	from, to := store.AddDays(store.Today(), -364), store.Today()
	in, block, stamps, err := s.carInput(ctx, u, from, to)
	if err == nil && len(block) == 0 {
		res := carcost.Compute(*in)
		out["car"] = map[string]any{"currency": res.Currency, "confirmed": res.Confirmed, "unresolved": res.Unresolved, "left_out": res.LeftOut,
			"pending": len(res.Pending), "months": res.Months, "sources": stamps}
	}
	if ms, err := s.models(ctx, u); err == nil {
		if ms.has("invoicing") && ms.file("work_sessions") != "" && ms.file("invoices_base") != "" {
			if pin, err := s.projectInput(ctx, u, ms, from, to); err == nil {
				res := projecteco.Compute(*pin)
				all := projecteco.Compute(projecteco.Input{Sessions: pin.Sessions, Invoices: pin.Invoices, Clients: pin.Clients, Projects: pin.Projects, Currency: pin.Currency, Decisions: pin.Decisions})
				out["projects"] = map[string]any{"currency": res.Currency, "minutes": res.Minutes, "unresolved_minutes": res.UnresolvedMinutes, "invoiced": res.Invoiced,
					"paid": res.Paid, "outstanding": res.Outstanding, "rate": res.Rate, "left_out": res.LeftOut, "pending": len(all.Pending), "months": res.Months, "sources": workStamps(ms)}
			}
		}
		ms.release()
	}
	if list, err := s.readiness(ctx, u); err == nil {
		out["readiness"] = list
	}
	notices, _ := s.store.ListNotices(ctx, u.ID, 5)
	out["notices"] = notices
	writeJSON(w, http.StatusOK, out)
}

// ---- the person's own data ----

// GET /export.json: what Insights holds that is the person's own work (their
// reviews and settings). The pulled records are copies; they live in their
// apps and are not exported again.
func (s *Server) handleExportJSON(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	dec, err := s.store.Decisions(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "export")
		return
	}
	pc, _ := s.store.ProjectClients(ctx, u.ID)
	tiers, _ := s.store.AppTiers(ctx, u.ID)
	st, _ := s.store.GetSettings(ctx, u.ID)
	list := []store.Decision{}
	for _, d := range dec {
		list = append(list, d)
	}
	w.Header().Set("Content-Disposition", `attachment; filename="pocket-insights-`+store.Today()+`.json"`)
	writeJSON(w, http.StatusOK, map[string]any{"app": "pocket-insights", "version": Version, "exported_at": store.Now(),
		"decisions": list, "project_clients": pc, "tiers": tiers, "settings": map[string]any{"car_categories": st.CarCategories, "nightly_pull": st.NightlyPull}})
}
