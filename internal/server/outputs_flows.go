package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// ---- day types for Pocket Flows ----
//
// Once a day, at a time the person chose, Insights names the type of their
// day (a work day, meeting-heavy, travel, outdoors, rest…; package wide's
// ClassifyDay) and publishes it on the Pocket Core bus as the event
// insights.day_type, which Pocket Flows offers as a trigger. Core hands it
// on only to an app whose events:read link to Insights the person switched
// on (Pocket Flows → Pocket Insights), never to anyone else. Nothing is
// published until the person approves it: the time and the apps the day
// type may be worked out from. Only Tier A apps can be approved, and the day
// type sent is worked out from those apps alone (a feature of another app
// is treated as absent, never as zero), so Tier B and C data, Health above
// all, never reaches Flows, not even through a label. Every event is
// logged; an event cannot be taken back, so a link switched off later lists
// the days whose type carried that app.

// publisher sends an event on the Pocket Core bus.
type publisher interface {
	Publish(ctx context.Context, topic, subject string, payload any) error
}

const (
	outDayTypes  = "day_types"
	destFlows    = "flows"
	topicDayType = "insights.day_type"
)

func init() {
	outputSenders[outDayTypes] = func(s *Server, ctx context.Context, u *store.User, o *store.Output, period, trigger string) (*store.Send, error) {
		return s.sendDayType(ctx, u, o, period, trigger)
	}
}

// dayTypeApps are the apps the day type reads, with whether each may be
// used now.
type dayTypeApp struct {
	App      string `json:"app"`
	Name     string `json:"name"`
	Tier     string `json:"tier"`
	Readable bool   `json:"readable"`
	Approved string `json:"approved,omitempty"`
	Included bool   `json:"included"`
	Why      string `json:"why,omitempty"`
}

func dayTypeScope(ms *modelState, chosen map[string]string, o *store.Output) []dayTypeApp {
	seen := map[string]bool{}
	var apps []string
	for _, f := range wide.DayFeatures {
		if !seen[f.App] {
			seen[f.App] = true
			apps = append(apps, f.App)
		}
	}
	sort.Strings(apps)
	out := []dayTypeApp{}
	for _, app := range apps {
		d := dayTypeApp{App: app, Name: appName(app), Tier: tier.Of(app, chosen), Readable: ms.has(app)}
		if o != nil {
			d.Approved = o.Apps[app]
		}
		switch {
		case !d.Readable:
			d.Why = "not readable now"
		case d.Tier != tier.A:
			d.Why = "Tier " + d.Tier + ": never sent to Pocket Flows, not even as part of a day type"
		case o != nil && d.Approved == "":
			d.Why = "not in what you approved: approve again to include it"
		case o != nil && d.Approved != tier.A:
			d.Why = "it was Tier " + d.Approved + " when you approved; approve again to include it"
		default:
			d.Included = true
		}
		out = append(out, d)
	}
	return out
}

// dayTypeOf works out one day's type from the included apps only.
func (s *Server) dayTypeOf(ctx context.Context, ms *modelState, scope []dayTypeApp, date string) (typ, label string, reasons, used []string, err error) {
	file := ms.file("daily")
	if file == "" {
		return "", "", nil, nil, fmt.Errorf("the daily table is not built: %s", firstNonEmpty(ms.failed()["daily"], "no app holds data"))
	}
	rows, err := readModel[map[string]any](ctx, s, file, `date = ?`, date)
	if err != nil {
		return "", "", nil, nil, err
	}
	ok := map[string]bool{}
	for _, d := range scope {
		if d.Included {
			ok[d.App] = true
		}
	}
	v := map[string]float64{}
	if len(rows) > 0 {
		for _, f := range wide.DayFeatures {
			if !ok[f.App] {
				continue
			}
			if x, present := rows[0][f.Key]; present && x != nil {
				v[f.Key] = wide.F(x)
			}
		}
	}
	have := func(app string) bool { return ok[app] }
	typ, reasons = wide.ClassifyDay(v, have)
	appsUsed := map[string]bool{}
	for _, f := range wide.DayFeatures {
		if _, in := v[f.Key]; in {
			appsUsed[f.App] = true
		}
	}
	for a := range appsUsed {
		used = append(used, a)
	}
	sort.Strings(used)
	return typ, wide.DayTypeLabel(typ), reasons, used, nil
}

// dayBefore is the day before a YYYY-MM-DD day: the day type sent is the
// one of the day before, whose records are all in (pulls run at night).
func dayBefore(day string) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return t.AddDate(0, 0, -1).Format("2006-01-02")
}

// sendDayType publishes the type of the day before period (YYYY-MM-DD, the
// day it is sent).
func (s *Server) sendDayType(ctx context.Context, u *store.User, o *store.Output, period, trigger string) (*store.Send, error) {
	day := dayBefore(period)
	rec := &store.Send{OutputID: o.ID, Kind: o.Kind, DestApp: o.DestApp, Period: period, Trigger: trigger, Apps: []string{}}
	if !s.links.Configured() {
		rec.State, rec.Detail = "skipped", "there is no Pocket Core on this box; Pocket Flows hears about your day only through it"
		return rec, s.store.AddSend(ctx, u.ID, rec)
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		return nil, err
	}
	epochs := map[string]int64{}
	for app := range ms.apps {
		epochs[app] = s.epochOf(u.ID, app)
	}
	scope := dayTypeScope(ms, s.tiers(ctx, u.ID), o)
	typ, label, reasons, used, err := s.dayTypeOf(ctx, ms, scope, day)
	ms.release()
	if err != nil {
		rec.State, rec.Detail = "skipped", err.Error()
		return rec, s.store.AddSend(ctx, u.ID, rec)
	}
	rec.Title = "Day type " + day + ": " + label
	if len(used) == 0 || typ == "" {
		rec.State, rec.Detail = "skipped", "the approved Tier A apps hold too little for "+day+" to name its type"
		return rec, s.store.AddSend(ctx, u.ID, rec)
	}
	for a, e := range epochs {
		if s.epochOf(u.ID, a) != e {
			rec.State, rec.Detail = "skipped", appName(a)+" was switched off while the day type was worked out"
			return rec, s.store.AddSend(ctx, u.ID, rec)
		}
	}
	rec.Apps, rec.Tier = used, tier.A
	payload := map[string]any{"user_email": u.Email, "date": day, "type": typ, "label": label, "reasons": reasons, "apps": used,
		"url": strings.TrimRight(s.cfg.BaseURL, "/") + "/analyses/day-types"}
	if err := s.events.Publish(ctx, topicDayType, "day:"+day, payload); err != nil {
		rec.State, rec.Detail = "failed", err.Error()
		return rec, s.store.AddSend(ctx, u.ID, rec)
	}
	rec.State, rec.Detail = "sent", strings.Join(reasons, "; ")
	return rec, s.store.AddSend(ctx, u.ID, rec)
}

// ---- the person's side ----

// GET /outputs/flows: the approval, what the day type may read app by app,
// today's type as it would be sent, and what was sent.
func (s *Server) handleFlowsOutput(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	o, err := s.store.GetOutput(ctx, u.ID, outDayTypes, destFlows)
	if err != nil {
		s.fail(w, err, "day types")
		return
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "day types")
		return
	}
	scope := dayTypeScope(ms, s.tiers(ctx, u.ID), o)
	today := dayBefore(s.now().Format("2006-01-02"))
	pv := map[string]any{"date": today, "type": "", "label": "", "reasons": []string{}, "apps": []string{}}
	// the preview uses what would be approved now when nothing is yet
	prev := scope
	if o == nil {
		prev = nil
		for _, d := range scope {
			d.Included = d.Readable && d.Tier == tier.A
			prev = append(prev, d)
		}
	}
	if typ, label, reasons, used, err := s.dayTypeOf(ctx, ms, prev, today); err != nil {
		pv["error"] = err.Error()
	} else {
		pv["type"], pv["label"], pv["reasons"], pv["apps"] = typ, label, nonNilStrings(reasons), nonNilStrings(used)
	}
	ms.release()
	all, err := s.store.Sends(ctx, u.ID, 60)
	if err != nil {
		s.fail(w, err, "day types")
		return
	}
	sends := []store.Send{}
	for _, x := range all {
		if x.Kind == outDayTypes {
			sends = append(sends, x)
		}
	}
	types := []map[string]string{}
	for _, t := range wide.DayTypes {
		types = append(types, map[string]string{"type": t, "label": wide.DayTypeLabel(t)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"output": o, "scope": scope, "preview": pv, "sends": sends, "topic": topicDayType, "types": types})
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// PUT /outputs/flows {apps, time, enabled}: approve (or approve again).
// Only {enabled} switches it on or off without widening it.
func (s *Server) handleFlowsOutputSave(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		Apps    []string `json:"apps"`
		Time    string   `json:"time"`
		Enabled bool     `json:"enabled"`
	}
	keys, err := decodeKeys(r, &in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	cur, err := s.store.GetOutput(ctx, u.ID, outDayTypes, destFlows)
	if err != nil {
		s.fail(w, err, "day types")
		return
	}
	if len(keys) == 1 && keys["enabled"] {
		if cur == nil {
			writeErr(w, http.StatusConflict, "approve the day types first")
			return
		}
		next := ""
		if in.Enabled {
			next = utcStamp(nextRun(cur.Schedule, s.now()))
		}
		if err := s.store.SetOutputEnabled(ctx, u.ID, cur.ID, in.Enabled, next); err != nil {
			s.fail(w, err, "day types")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	sch := "daily " + strings.TrimSpace(in.Time)
	if _, _, _, err := parseSchedule(sch); err != nil {
		writeErr(w, http.StatusBadRequest, "the time is HH:MM")
		return
	}
	known := map[string]bool{}
	for _, f := range wide.DayFeatures {
		known[f.App] = true
	}
	chosen := s.tiers(ctx, u.ID)
	apps := map[string]string{}
	for _, a := range in.Apps {
		if !known[a] {
			writeErr(w, http.StatusBadRequest, "the day type does not read "+a)
			return
		}
		if t := tier.Of(a, chosen); t != tier.A {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("%s is Tier %s: only Tier A apps may shape what Pocket Flows hears", appName(a), t))
			return
		}
		apps[a] = tier.A
	}
	if len(apps) == 0 {
		writeErr(w, http.StatusBadRequest, "choose at least one app")
		return
	}
	o := &store.Output{Kind: outDayTypes, DestApp: destFlows, Schedule: sch, Apps: apps, Enabled: !keys["enabled"] || in.Enabled}
	if o.Enabled {
		o.NextAt = utcStamp(nextRun(sch, s.now()))
	}
	if err := s.store.SaveOutput(ctx, u.ID, o); err != nil {
		s.fail(w, err, "day types")
		return
	}
	_ = s.store.CacheDelete(ctx, fmt.Sprintf("output:%d:due", o.ID))
	writeJSON(w, http.StatusOK, o)
}

// DELETE /outputs/flows: withdraw the approval.
func (s *Server) handleFlowsOutputDelete(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	if o, err := s.store.GetOutput(ctx, u.ID, outDayTypes, destFlows); err == nil && o != nil {
		if err := s.store.DeleteOutput(ctx, u.ID, o.ID); err != nil {
			s.fail(w, err, "day types")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// POST /outputs/flows/send: send today's type now.
func (s *Server) handleFlowsOutputSend(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	o, err := s.store.GetOutput(ctx, u.ID, outDayTypes, destFlows)
	if err != nil || o == nil {
		writeErr(w, http.StatusConflict, "approve the day types first")
		return
	}
	rec, err := s.sendDayType(ctx, u, o, s.now().Format("2006-01-02"), "manual")
	if err != nil {
		s.fail(w, err, "day types")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}
