package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/match"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- fuzzy links: the same place, person or thing across apps (stage 7) ----
//
// The models score pairs of mentions from two apps (matches_<class>); the
// person's decisions (the decisions table, pair "match:…") are applied
// here, on every read, to whatever the latest rebuild found. Sure pairs are
// linked at once and can be undone; possible ones wait in the confirm queue.

type matchRow struct {
	Class  string  `json:"class"`
	Pair   string  `json:"pair"`
	Score  float64 `json:"score"`
	Reason string  `json:"reason"`
	Sure   bool    `json:"sure"`
	A      string  `json:"a"`
	B      string  `json:"b"`
}

type matchGroup struct {
	match.Group
	AppName string `json:"app_name"`
	URL     string `json:"url,omitempty"`
}

type matchItem struct {
	Pair     string     `json:"pair"`
	Score    float64    `json:"score"`
	Reason   string     `json:"reason"`
	Sure     bool       `json:"sure"`
	Decision string     `json:"decision,omitempty"`
	A        matchGroup `json:"a"`
	B        matchGroup `json:"b"`
}

type matchEntity struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Apps    int          `json:"apps"`
	Records int64        `json:"records"`
	Auto    int          `json:"auto"`
	Decided int          `json:"decided"`
	Groups  []matchGroup `json:"groups"`
}

type matchClass struct {
	Class     string        `json:"class"`
	Available bool          `json:"available"`
	Why       string        `json:"why,omitempty"`
	Tier      string        `json:"tier"`
	Mentions  int64         `json:"mentions"`
	Pending   []matchItem   `json:"pending"`
	Linked    []matchItem   `json:"linked"`
	Rejected  []matchItem   `json:"rejected"`
	Entities  []matchEntity `json:"entities"`
}

func (s *Server) matchDecisions(ctx context.Context, uid int64) (map[string]string, error) {
	all, err := s.store.Decisions(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for k, d := range all {
		if strings.HasPrefix(k, "match:") {
			out[k] = d.Outcome
		}
	}
	return out, nil
}

// matchesOf reads one class's candidates from the person's current run and
// applies their decisions.
func (s *Server) matchesOf(ctx context.Context, u *store.User, ms *modelState, class string, dec map[string]string) matchClass {
	out := matchClass{Class: class, Pending: []matchItem{}, Linked: []matchItem{}, Rejected: []matchItem{}, Entities: []matchEntity{}}
	chosen, _ := s.store.AppTiers(ctx, u.ID)
	out.Tier = tierOf(chosen, "matches_"+class)
	f := ms.file("matches_" + class)
	if f == "" {
		out.Why = firstNonEmpty(ms.failed()["matches_"+class], "nothing to match yet: link two apps that name "+class+"s")
		return out
	}
	rows, err := readModel[matchRow](ctx, s, f, "")
	if err != nil {
		out.Why = err.Error()
		return out
	}
	out.Available = true
	out.Mentions = ms.rows()["mentions_"+class]
	cands := make([]match.Candidate, 0, len(rows))
	for _, r := range rows {
		c := match.Candidate{Class: r.Class, Pair: r.Pair, Score: r.Score, Reason: r.Reason, Sure: r.Sure}
		if json.Unmarshal([]byte(r.A), &c.A) != nil || json.Unmarshal([]byte(r.B), &c.B) != nil {
			continue
		}
		cands = append(cands, c)
	}
	res := match.Resolve(cands, dec)
	grp := func(g match.Group) matchGroup {
		mg := matchGroup{Group: g}
		if a, ok := sourceBySlug(g.App); ok {
			mg.AppName = a.name
		}
		if g.Path != "" {
			mg.URL = joinURL(ms.meta[g.App].PublicURL, g.Path)
		}
		return mg
	}
	item := func(c match.Candidate) matchItem {
		return matchItem{Pair: c.Pair, Score: c.Score, Reason: c.Reason, Sure: c.Sure, Decision: dec[c.Pair], A: grp(c.A), B: grp(c.B)}
	}
	for _, c := range res.Pending {
		out.Pending = append(out.Pending, item(c))
	}
	for _, c := range res.Linked {
		out.Linked = append(out.Linked, item(c))
	}
	for _, c := range res.Rejected {
		out.Rejected = append(out.Rejected, item(c))
	}
	for _, e := range res.Entities {
		me := matchEntity{ID: e.ID, Name: e.Name, Apps: e.Apps, Records: e.Records, Auto: e.Auto, Decided: e.Decided}
		for _, g := range e.Groups {
			me.Groups = append(me.Groups, grp(g))
		}
		out.Entities = append(out.Entities, me)
	}
	return out
}

// GET /matches: places, people and things across apps: what waits for the
// person, what is linked (automatically or by them), what they kept apart.
func (s *Server) handleMatches(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "matches")
		return
	}
	defer ms.release()
	dec, err := s.matchDecisions(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "matches")
		return
	}
	classes := []matchClass{}
	pending := 0
	for _, c := range match.Classes {
		if want := r.URL.Query().Get("class"); want != "" && want != c {
			continue
		}
		mc := s.matchesOf(ctx, u, ms, c, dec)
		pending += len(mc.Pending)
		classes = append(classes, mc)
	}
	writeJSON(w, http.StatusOK, map[string]any{"classes": classes, "pending": pending, "sources": ms.stamps, "blocked": ms.blocked})
}

// PUT /matches {pair, outcome}: same | separate | "" (undo). Only a pair the
// latest rebuild found can be decided.
func (s *Server) handleMatchDecide(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		Pair    string `json:"pair"`
		Outcome string `json:"outcome"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if in.Outcome != "" && in.Outcome != match.Same && in.Outcome != match.Separate {
		writeErr(w, http.StatusBadRequest, "outcome is same, separate or empty")
		return
	}
	class := ""
	for _, c := range match.Classes {
		if strings.HasPrefix(in.Pair, "match:"+c+":") {
			class = c
		}
	}
	if class == "" || len(in.Pair) > 600 {
		writeErr(w, http.StatusBadRequest, "pair is \"match:<class>:<app>/<key>|<app>/<key>\"")
		return
	}
	if in.Outcome != "" {
		ms, err := s.models(ctx, u)
		if err != nil {
			s.fail(w, err, "matches")
			return
		}
		found := false
		if f := ms.file("matches_" + class); f != "" {
			rows, err := readModel[matchRow](ctx, s, f, "pair = ?", in.Pair)
			found = err == nil && len(rows) > 0
		}
		ms.release()
		if !found {
			writeErr(w, http.StatusNotFound, "this pair is not among the current matches")
			return
		}
	}
	if err := s.store.SetDecision(ctx, u.ID, in.Pair, in.Outcome); err != nil {
		s.fail(w, err, "matches")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
