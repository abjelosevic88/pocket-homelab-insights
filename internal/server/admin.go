package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-core/sdk/appkit"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/admin"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/config"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- the admins' homelab view (plan 4b and 9.8) ----
//
// Box-wide numbers (outages, errors, alerts, backups, deployments, use per
// app) come through one admin-only Core link scope, homelab:admin-read, in
// Monitoring, Errors, Alerts, Backups and Core itself. Pocket Core issues it
// only for an admin of Core; Insights also asks that the person be an admin
// here. Everything goes into a separate store (internal/admin): its own
// folder and DuckDB file, outside the lake, never joined with any person's
// data. Every read asks Core again which sources the admin's links allow,
// and shows only those; a source whose link is off for every admin is
// deleted at the next pull round. Hosting costs reach it only when the
// person who owns that Money data shares a category (admin_shares), as
// monthly totals, deleted the moment they stop sharing or switch Money off.

const adminPullEvery = 20 * time.Hour

// adminState is the admin store and its one-at-a-time pull.
type adminState struct {
	mu   sync.Mutex // one pull round at a time
	last time.Time  // the last automatic round
}

func adminSourceName(slug string) string {
	for _, s := range admin.Sources {
		if s.Slug == slug {
			return s.Name
		}
	}
	return slug
}

// adminUses are the manifest's links for the homelab view.
func adminUses() []core.Use {
	out := []core.Use{}
	for _, s := range admin.Sources {
		out = append(out, core.Use{App: s.Slug, Scopes: []string{core.ScopeHomelab},
			Reason: "Admins only: read the box's own numbers (" + strings.ToLower(s.What[:1]) + s.What[1:] + ") for the release scorecard and upkeep against use. Never any person's data."})
	}
	return out
}

// adminGrant asks Core whether the admin's link to a source is on now.
func (s *Server) adminGrant(ctx context.Context, u *store.User, source string) (grant, string) {
	if !s.links.Configured() {
		return grantOff, "there is no Pocket Core on this box"
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list, err := s.links.LinkStatus(c, u.Email, source)
	if err != nil {
		return grantUnknown, "Pocket Core did not answer: " + err.Error()
	}
	for _, l := range list {
		if l.Scope == core.ScopeHomelab {
			if l.On {
				return grantOn, ""
			}
			return grantOff, adminLinkText(source, l.State)
		}
	}
	return grantOff, adminLinkText(source, "not_declared")
}

func adminLinkText(source, reason string) string {
	if reason == "admin_only" {
		return "Pocket Core gives this link only to admins of the box"
	}
	if t := appkit.LinkReason("Insights", adminSourceName(source), reason); t != "" {
		return t
	}
	return reason
}

// adminAllowed lists the sources the admin may see now, with each source's state.
func (s *Server) adminAllowed(ctx context.Context, u *store.User) ([]string, map[string]string) {
	allowed := []string{}
	why := map[string]string{}
	for _, src := range admin.Sources {
		g, w := s.adminGrant(ctx, u, src.Slug)
		switch g {
		case grantOn:
			allowed = append(allowed, src.Slug)
		case grantUnknown:
			why[src.Slug] = w + " (hidden until it does)"
		default:
			why[src.Slug] = w
		}
	}
	return allowed, why
}

// requireHomelab lets only an admin of Insights through, with the store open.
func (s *Server) requireHomelab(w http.ResponseWriter, r *http.Request) bool {
	if !s.requireAdmin(w, r) {
		return false
	}
	if s.admin == nil {
		writeErr(w, http.StatusServiceUnavailable, "the admin store could not be opened: "+s.adminErr)
		return false
	}
	return true
}

// GET /admin/homelab: the sources, their links for this admin and last pulls.
func (s *Server) handleHomelabStatus(w http.ResponseWriter, r *http.Request) {
	if !s.requireHomelab(w, r) {
		return
	}
	ctx, u := r.Context(), userFrom(r.Context())
	pulls, err := s.admin.Pulls(ctx)
	if err != nil {
		s.fail(w, err, "admin pulls")
		return
	}
	allowed, why := s.adminAllowed(ctx, u)
	on := map[string]bool{}
	for _, a := range allowed {
		on[a] = true
	}
	type row struct {
		admin.SourceInfo
		On   bool        `json:"on"`
		Why  string      `json:"why,omitempty"`
		Pull *admin.Pull `json:"pull,omitempty"`
	}
	out := []row{}
	for _, src := range admin.Sources {
		rw := row{SourceInfo: src, On: on[src.Slug], Why: why[src.Slug]}
		if p, ok := pulls[src.Slug]; ok && on[src.Slug] {
			rw.Pull = &p
		}
		out = append(out, rw)
	}
	shares, _ := s.store.AdminShares(ctx, 0)
	costs, _ := s.admin.Costs(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"sources": out, "store": filepath.Base(s.admin.Dir), "shares": len(shares), "cost_months": len(costs)})
}

// POST /admin/homelab/pull: pull every source this admin's links allow now.
func (s *Server) handleHomelabPull(w http.ResponseWriter, r *http.Request) {
	if !s.requireHomelab(w, r) {
		return
	}
	res := s.adminPullAll(r.Context(), userFrom(r.Context()))
	writeJSON(w, http.StatusOK, map[string]any{"results": res})
}

// adminPullAll pulls each source for one admin, then the shared costs.
func (s *Server) adminPullAll(ctx context.Context, u *store.User) map[string]string {
	s.adminSt.mu.Lock()
	defer s.adminSt.mu.Unlock()
	pulls, _ := s.admin.Pulls(ctx)
	out := map[string]string{}
	for _, src := range admin.Sources {
		if g, why := s.adminGrant(ctx, u, src.Slug); g != grantOn {
			out[src.Slug] = "not pulled: " + why
			continue
		}
		since := time.Now().UTC().AddDate(0, 0, -400).Format("2006-01-02")
		if p, ok := pulls[src.Slug]; ok && p.Until != "" {
			// again from a week before the last answer's end: late numbers settle
			if t, err := time.Parse("2006-01-02", p.Until); err == nil {
				since = t.AddDate(0, 0, -7).Format("2006-01-02")
			}
		}
		if err := s.adminPullOne(ctx, u, src.Slug, since); err != nil {
			s.log.Warn("homelab pull", "source", src.Slug, "err", err)
			_ = s.admin.Failed(ctx, src.Slug, err.Error(), time.Now())
			out[src.Slug] = "failed: " + err.Error()
			continue
		}
		out[src.Slug] = "complete"
	}
	if err := s.adminCostsRefresh(ctx); err != nil {
		s.log.Warn("homelab costs", "err", err)
	}
	return out
}

const adminMaxBytes = 32 << 20

func (s *Server) adminPullOne(ctx context.Context, u *store.User, source, since string) error {
	c, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var rep *core.HomelabReport
	if source == "core" {
		r, err := s.links.Homelab(c, u.Email, since)
		if err != nil {
			return err
		}
		rep = r
	} else {
		tok, err := s.links.ActAs(c, u.Email, source, core.ScopeHomelab)
		if err != nil {
			return err
		}
		if tok.URL == "" {
			return errors.New("Pocket Core did not say where the app is")
		}
		req, err := http.NewRequestWithContext(c, http.MethodGet, strings.TrimRight(tok.URL, "/")+core.HomelabPath+"?since="+url.QueryEscape(since), nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		req.Header.Set("Accept", "application/json")
		res, err := s.httpc.c.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return fmt.Errorf("%s has no box-wide read yet: update it", adminSourceName(source))
		}
		if res.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(io.LimitReader(res.Body, 512))
			return fmt.Errorf("%s answered %d: %s", adminSourceName(source), res.StatusCode, strings.TrimSpace(string(b)))
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, adminMaxBytes+1))
		if err != nil {
			return err
		}
		if len(b) > adminMaxBytes {
			return errors.New("the answer is larger than 32 MB; nothing kept")
		}
		rep = &core.HomelabReport{}
		if err := json.Unmarshal(b, rep); err != nil {
			return fmt.Errorf("not a homelab answer: %w", err)
		}
	}
	// the grant may have gone while the answer came in
	if g, _ := s.adminGrant(ctx, u, source); g != grantOn {
		return errors.New("the link was switched off during the pull; nothing kept")
	}
	if err := s.admin.Ingest(ctx, source, rep, time.Now()); err != nil {
		if errors.Is(err, admin.ErrContract) {
			return fmt.Errorf("%s sent contract %q for %q, Insights reads %q: update one of them", adminSourceName(source), rep.SchemaVersion, rep.App, core.HomelabSchema)
		}
		return err
	}
	return nil
}

// adminRound is the automatic round (hourly check, at most every 20 hours):
// each source is pulled with the first admin whose link allows it; a source
// no admin allows any more is deleted from the store.
func (s *Server) adminRound(ctx context.Context) {
	if s.admin == nil || !s.links.Configured() {
		return
	}
	if !s.adminSt.last.IsZero() && time.Since(s.adminSt.last) < adminPullEvery {
		return
	}
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return
	}
	var admins []store.User
	for _, u := range users {
		if u.Role == "admin" {
			admins = append(admins, u)
		}
	}
	puller := map[string]*store.User{}
	unknown := map[string]bool{}
	for _, src := range admin.Sources {
		for i := range admins {
			g, _ := s.adminGrant(ctx, &admins[i], src.Slug)
			if g == grantUnknown {
				unknown[src.Slug] = true
			}
			if g == grantOn {
				puller[src.Slug] = &admins[i]
				break
			}
		}
		if puller[src.Slug] == nil && !unknown[src.Slug] && s.admin.Holds(ctx, src.Slug) {
			s.log.Info("homelab: no admin's link allows the source any more; deleting what was kept", "source", src.Slug)
			_ = s.admin.Forget(ctx, src.Slug)
		}
	}
	// one admin pulls what they may; another admin the rest
	done := map[string]bool{}
	for _, src := range admin.Sources {
		u := puller[src.Slug]
		if u == nil || done[src.Slug] {
			continue
		}
		for slug, res := range s.adminPullAll(ctx, u) {
			if res == "complete" {
				done[slug] = true
			}
		}
	}
	if len(puller) == 0 {
		_ = s.adminCostsRefresh(ctx)
		return // nothing allowed yet: ask again next hour, not in 20
	}
	s.adminSt.last = time.Now()
}

// ---- the analyses ----

func (s *Server) adminData(ctx context.Context, u *store.User, from string) (*admin.Data, []string, map[string]string, error) {
	allowed, why := s.adminAllowed(ctx, u)
	d, err := s.admin.Load(ctx, allowed, from)
	return d, allowed, why, err
}

// GET /admin/homelab/scorecard?days=90
func (s *Server) handleHomelabScorecard(w http.ResponseWriter, r *http.Request) {
	if !s.requireHomelab(w, r) {
		return
	}
	ctx, u := r.Context(), userFrom(r.Context())
	days := clampInt(r.URL.Query().Get("days"), 90, 7, 400)
	now := time.Now().UTC()
	from := now.AddDate(0, 0, -days).Format("2006-01-02")
	d, allowed, why, err := s.adminData(ctx, u, now.AddDate(0, 0, -days-8).Format("2006-01-02"))
	if err != nil {
		s.fail(w, err, "scorecard")
		return
	}
	resp := map[string]any{"allowed": allowed, "hidden": why}
	if !hasStr(allowed, "core") {
		resp["available"] = false
		resp["missing"] = "Deployments come from Pocket Core: switch on Insights' link to Pocket Core (" + core.ScopeHomelab + ") on Core's Links page, then pull."
		writeJSON(w, http.StatusOK, resp)
		return
	}
	sc := admin.ComputeScorecard(d, from, now, 7)
	resp["available"] = true
	resp["scorecard"] = sc
	if len(sc.Measured) == 0 {
		resp["readiness"] = "No signal source is linked yet: every release shows as having no signals. Switch on Monitoring, Errors or Alerts."
	} else if len(sc.Releases) == 0 {
		resp["readiness"] = "No release recorded in the period yet: Pocket Core notes a new version each time an app starts with one."
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /admin/homelab/upkeep?days=30
func (s *Server) handleHomelabUpkeep(w http.ResponseWriter, r *http.Request) {
	if !s.requireHomelab(w, r) {
		return
	}
	ctx, u := r.Context(), userFrom(r.Context())
	days := clampInt(r.URL.Query().Get("days"), 30, 7, 400)
	now := time.Now().UTC()
	to := now.AddDate(0, 0, -1).Format("2006-01-02")
	from := now.AddDate(0, 0, -days).Format("2006-01-02")
	d, allowed, why, err := s.adminData(ctx, u, from)
	if err != nil {
		s.fail(w, err, "upkeep")
		return
	}
	costs, err := s.admin.Costs(ctx)
	if err != nil {
		s.fail(w, err, "costs")
		return
	}
	resp := map[string]any{"allowed": allowed, "hidden": why}
	if !hasStr(allowed, "core") {
		resp["available"] = false
		resp["missing"] = "Use per app comes from Pocket Core: switch on Insights' link to Pocket Core (" + core.ScopeHomelab + ") on Core's Links page, then pull."
		writeJSON(w, http.StatusOK, resp)
		return
	}
	up := admin.ComputeUpkeep(d, costs, from, to)
	resp["available"] = true
	resp["upkeep"] = up
	if up.Cost == nil {
		resp["cost_missing"] = "No hosting cost is shared. The cost side stays empty until the person who keeps it in Pocket Money shares that category (Insights → Settings → Share with admins)."
	}
	writeJSON(w, http.StatusOK, resp)
}

func clampInt(v string, def, lo, hi int) int {
	n := def
	if v != "" {
		if _, err := fmt.Sscan(v, &n); err != nil {
			n = def
		}
	}
	if n < lo {
		n = lo
	}
	if n > hi {
		n = hi
	}
	return n
}

func hasStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ---- sharing a Money category with the admins (any person) ----

// moneyTxs reads a person's current Money transactions, or why not.
func (s *Server) moneyTxs(ctx context.Context, u *store.User) ([]intake.Tx, string, string, error) {
	_, ok, why := s.readable(ctx, u, appMoney.slug)
	if !ok {
		return nil, "", why, nil
	}
	fl := s.fileLock(u.ID, appMoney.slug)
	fl.RLock()
	defer fl.RUnlock()
	src, err := s.store.GetSource(ctx, u.ID, appMoney.slug)
	if err != nil || src.SnapshotID == nil || src.Hidden {
		return nil, "", "switched off a moment ago", nil
	}
	sn, err := s.store.GetSnapshot(ctx, u.ID, *src.SnapshotID)
	if err != nil {
		return nil, "", "", err
	}
	meta, _ := s.lake.ReadMeta(sn.Dir)
	hide, err := s.store.Tombstones(ctx, u.ID, appMoney.slug)
	if err != nil {
		return nil, "", "", err
	}
	txs, err := s.lake.Txs(ctx, sn.Dir, hide)
	return txs, meta.HomeCurrency, "", err
}

func inCategory(t intake.Tx, cat string) bool {
	return t.Category == cat || strings.HasPrefix(t.Category, cat+" › ")
}

func txHome(t intake.Tx, home string) (int64, bool) {
	if t.AmountHome != 0 {
		return abs64(t.AmountHome), true
	}
	if home == "" || strings.EqualFold(t.Currency, home) {
		return abs64(t.Amount), true
	}
	return 0, false
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// GET /admin-share: the person's Money categories and what they share.
func (s *Server) handleAdminShareGet(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	shares, err := s.store.AdminShares(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "shares")
		return
	}
	txs, home, why, err := s.moneyTxs(ctx, u)
	if err != nil {
		s.fail(w, err, "money")
		return
	}
	type cat struct {
		Name    string `json:"name"`
		Records int    `json:"records"`
		Shared  bool   `json:"shared"`
	}
	shared := map[string]bool{}
	for _, sh := range shares {
		shared[sh.Category] = true
	}
	counts := map[string]int{}
	for _, t := range txs {
		if t.Kind != "expense" || t.Category == "" {
			continue
		}
		counts[t.Category]++
		if top, _, ok := strings.Cut(t.Category, " › "); ok {
			counts[top]++
		}
	}
	for c := range shared {
		if _, ok := counts[c]; !ok {
			counts[c] = 0
		}
	}
	cats := []cat{}
	for n, c := range counts {
		cats = append(cats, cat{n, c, shared[n]})
	}
	sort.Slice(cats, func(i, j int) bool { return cats[i].Name < cats[j].Name })
	writeJSON(w, http.StatusOK, map[string]any{"money": why == "", "why": why, "currency": home, "categories": cats, "shares": shares})
}

// PUT /admin-share {"categories": [...]}: exactly these are shared from now on.
func (s *Server) handleAdminSharePut(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		Categories []string `json:"categories"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(in.Categories) > 0 {
		if _, _, why, err := s.moneyTxs(ctx, u); err != nil || why != "" {
			writeErr(w, http.StatusConflict, "Pocket Money must be linked to share one of its categories: "+why)
			return
		}
	}
	removed, err := s.store.SetAdminShares(ctx, u.ID, in.Categories)
	if err != nil {
		s.fail(w, err, "shares")
		return
	}
	if s.admin != nil {
		if err := s.admin.DropCosts(ctx, removed...); len(removed) > 0 && err != nil {
			s.fail(w, err, "withdraw")
			return
		}
		if err := s.adminCostsFor(ctx, u); err != nil {
			s.log.Warn("homelab costs", "err", err)
		}
	}
	s.handleAdminShareGet(w, r)
}

// adminCostsRefresh recomputes every share's monthly totals.
func (s *Server) adminCostsRefresh(ctx context.Context) error {
	if s.admin == nil {
		return nil
	}
	shares, err := s.store.AdminShares(ctx, 0)
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, sh := range shares {
		if seen[sh.UserID] {
			continue
		}
		seen[sh.UserID] = true
		u, err := s.store.GetUser(ctx, sh.UserID)
		if err != nil {
			continue
		}
		if err := s.adminCostsFor(ctx, u); err != nil {
			return err
		}
	}
	return nil
}

// adminCostsFor writes one person's shared categories as monthly totals; when
// their Money is not readable now, their totals are deleted instead.
func (s *Server) adminCostsFor(ctx context.Context, u *store.User) error {
	shares, err := s.store.AdminShares(ctx, u.ID)
	if err != nil || len(shares) == 0 {
		return err
	}
	txs, home, why, err := s.moneyTxs(ctx, u)
	if err != nil {
		return err
	}
	for _, sh := range shares {
		if why != "" {
			if err := s.admin.DropCosts(ctx, sh.ID); err != nil {
				return err
			}
			continue
		}
		months := map[string]*admin.Cost{}
		for _, t := range txs {
			if t.Kind != "expense" || len(t.Date) < 7 || !inCategory(t, sh.Category) {
				continue
			}
			amt, ok := txHome(t, home)
			if !ok {
				continue
			}
			m := t.Date[:7]
			if months[m] == nil {
				months[m] = &admin.Cost{ShareID: sh.ID, Month: m, Currency: home, Label: sh.Category + " (shared by " + sh.UserName + ")"}
			}
			months[m].Amount += amt
			months[m].Records++
		}
		rows := []admin.Cost{}
		for _, c := range months {
			rows = append(rows, *c)
		}
		if err := s.admin.SetCosts(ctx, sh.ID, rows); err != nil {
			return err
		}
	}
	return nil
}

// adminForgetPerson runs when a person's Money link goes off (or they are
// removed): their shared totals leave the admin store at once.
func (s *Server) adminForgetPerson(ctx context.Context, uid int64) {
	if s.admin == nil {
		return
	}
	shares, err := s.store.AdminShares(ctx, uid)
	if err != nil {
		return
	}
	ids := []int64{}
	for _, sh := range shares {
		ids = append(ids, sh.ID)
	}
	if len(ids) > 0 {
		if err := s.admin.DropCosts(ctx, ids...); err != nil {
			s.log.Error("homelab: drop shared costs", "user", uid, "err", err)
		}
	}
}

// openAdmin opens the admin store, refusing a folder inside the lake (the
// notebooks' sandbox may read under the lake; the admin store must stay out).
func openAdmin(cfg *config.Config, log *slog.Logger) (*admin.Store, string) {
	if cfg.AdminDir == "" {
		cfg.AdminDir = filepath.Join(cfg.DataDir, "admin")
	}
	lakeAbs, _ := filepath.Abs(cfg.LakeDir)
	adminAbs, _ := filepath.Abs(cfg.AdminDir)
	if rel, err := filepath.Rel(lakeAbs, adminAbs); err == nil && !strings.HasPrefix(rel, "..") {
		msg := "ADMIN_DIR must not be inside LAKE_DIR"
		log.Error("admin store", "err", msg)
		return nil, msg
	}
	st, err := admin.Open(cfg.AdminDir)
	if err != nil {
		log.Error("admin store", "err", err)
		return nil, err.Error()
	}
	return st, ""
}
