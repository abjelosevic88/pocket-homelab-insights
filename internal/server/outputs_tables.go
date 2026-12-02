package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-core/sdk/appkit"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// ---- analyses kept in Pocket Tables ----
//
// The person picks analyses to keep in Pocket Tables, to see them on the
// phone. Nothing is sent until they approve it: the analyses, the time of
// day, and the apps those analyses read, each at its tier then. It goes
// through one Core link, Insights → Tables with the scope tables:publish:
// Insights makes a base of its own there ("Pocket Insights", one table per
// analysis) and only ever adds, changes and removes the rows it put there;
// the person's other bases stay out of its reach.
//
// Pocket Tables is Tier A (Pocket AI may read tables in detail), so only an
// analysis whose result is Tier A goes there: one that reads a Tier B or C
// app (its tier travels along the model graph), or an app the approval does
// not name at Tier A, is left out until the person approves again, and the
// page says why. Every sync is logged; a link switched off later removes
// the rows that carried that app's data from Pocket Tables (or lists them
// when the link to Tables is off too).

const (
	outTables    = "analyses_tables"
	destTables   = "tables"
	scopePublish = "tables:publish"
	tablesBase   = "Pocket Insights"
)

type tablesConfig struct {
	Analyses []string         `json:"analyses"`
	BaseID   int64            `json:"base_id,omitempty"`
	Tables   map[string]int64 `json:"tables,omitempty"` // analysis → table id
	Gone     map[string]bool  `json:"gone,omitempty"`   // tables deleted in Pocket Tables
}

func readTablesConfig(o *store.Output) tablesConfig {
	var c tablesConfig
	if o != nil {
		_ = json.Unmarshal(o.Config, &c)
	}
	if c.Tables == nil {
		c.Tables = map[string]int64{}
	}
	if c.Gone == nil {
		c.Gone = map[string]bool{}
	}
	return c
}

// linkOn asks Core whether the person's link from Insights to target with
// scope is on right now.
func (s *Server) linkOn(ctx context.Context, u *store.User, target, scope, name string) (bool, string) {
	if !s.links.Configured() {
		return false, "there is no Pocket Core on this box; Insights writes into other apps only through it"
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list, err := s.links.LinkStatus(c, u.Email, target)
	if err != nil {
		return false, "Pocket Core did not answer: " + err.Error()
	}
	for _, l := range list {
		if l.Scope == scope {
			if l.On {
				return true, ""
			}
			return false, firstNonEmpty(appkit.LinkReason("Insights", name, l.State), l.State)
		}
	}
	return false, firstNonEmpty(appkit.LinkReason("Insights", name, "not_declared"), "not declared")
}

// tablesPart is one analysis as the Tables output sees it now.
type tablesPart struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Area     string   `json:"area"`
	Tier     string   `json:"tier"`
	Apps     []string `json:"apps"` // whose data it holds now
	Chosen   bool     `json:"chosen"`
	Included bool     `json:"included"`
	Why      string   `json:"why,omitempty"`
	TableID  int64    `json:"table_id,omitempty"`
}

// tablesScope decides analysis by analysis what may be kept in Tables now.
func (s *Server) tablesScope(ms *modelState, chosen map[string]string, o *store.Output, cfg tablesConfig) []tablesPart {
	pick := map[string]bool{}
	for _, id := range cfg.Analyses {
		pick[id] = true
	}
	out := []tablesPart{}
	for _, a := range wide.All() {
		if !a.Output {
			continue
		}
		t, apps := wideTier(ms, chosen, a)
		p := tablesPart{ID: a.ID, Name: a.Name, Area: a.Area, Tier: t, Apps: apps, Chosen: pick[a.ID], TableID: cfg.Tables[a.ID]}
		switch {
		case ms.file(a.Table()) == "":
			p.Why = "nothing to send now: " + firstNonEmpty(ms.failed()[a.Table()], "it has no result yet")
		case len(apps) == 0:
			p.Why = "nothing to send now: none of the apps it reads holds data"
		case t != tier.A:
			p.Why = "Tier " + t + ": it reads " + strictApps(apps, chosen) + ", and Pocket Tables is Tier A (Pocket AI may read it in detail)"
		case cfg.Gone[a.ID]:
			p.Why = "its table was deleted in Pocket Tables; approve again to make it again"
		case o != nil && pick[a.ID]:
			for _, app := range apps {
				if o.Apps[app] == "" {
					p.Why = "it now reads " + appName(app) + ", which was not in what you approved: approve again to include it"
					break
				}
				if o.Apps[app] != tier.A {
					p.Why = appName(app) + " was Tier " + o.Apps[app] + " when you approved; approve again to include it"
					break
				}
			}
			p.Included = p.Why == ""
		}
		if !p.Chosen && p.Why == "" {
			p.Why = "not chosen"
		}
		out = append(out, p)
	}
	return out
}

func strictApps(apps []string, chosen map[string]string) string {
	var out []string
	for _, a := range apps {
		if t := tier.Of(a, chosen); t != tier.A {
			out = append(out, appName(a)+" (Tier "+t+")")
		}
	}
	return strings.Join(out, ", ")
}

// ---- talking to Pocket Tables ----

type tablesClient struct {
	base, public, token string
	run                 string // this sync
	hc                  *http.Client
}

func (s *Server) tablesClient(ctx context.Context, u *store.User) (*tablesClient, error) {
	tok, err := s.links.ActAs(ctx, u.Email, destTables, scopePublish)
	if err != nil {
		return nil, err
	}
	return &tablesClient{base: strings.TrimRight(tok.URL, "/"), public: strings.TrimRight(firstNonEmpty(tok.PublicURL, tok.URL), "/"), token: tok.AccessToken,
		run: strconv.FormatInt(time.Now().UnixNano(), 36), hc: &http.Client{Timeout: 30 * time.Second}}, nil
}

type tablesErr struct {
	Status int
	Msg    string
}

func (e *tablesErr) Error() string {
	return fmt.Sprintf("Pocket Tables answered %d: %s", e.Status, e.Msg)
}

func (c *tablesClient) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return &tablesErr{res.StatusCode, firstNonEmpty(e.Error, http.StatusText(res.StatusCode))}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func isGone(err error) bool {
	var te *tablesErr
	return errors.As(err, &te) && (te.Status == http.StatusNotFound || te.Status == http.StatusForbidden)
}

// field is one column of an analysis's table in Pocket Tables.
type tField struct {
	Name string `json:"name"`
	Type string `json:"type"`
	key  string
	kind string
}

// tablesFields are the fields an analysis's table gets.
func tablesFields(a *wide.Analysis) []tField {
	fs := []tField{{Name: "Name", Type: "text", key: "title", kind: wide.Text}}
	seen := map[string]bool{"name": true}
	money := false
	for _, c := range a.Columns {
		if c.Key == "title" {
			fs[0].Name = firstNonEmpty(c.Label, "Name")
			seen[strings.ToLower(fs[0].Name)] = true
			continue
		}
		f := tField{Name: c.Label, Type: "number", key: c.Key, kind: c.Kind}
		switch c.Kind {
		case wide.Text, wide.Tags:
			f.Type = "text"
		case wide.Date:
			f.Type = "date"
		case wide.Minutes:
			f.Name += " (hours)"
		case wide.Pct:
			f.Name += " (%)"
		case wide.Money:
			money = true
		}
		if seen[strings.ToLower(f.Name)] {
			continue
		}
		seen[strings.ToLower(f.Name)] = true
		fs = append(fs, f)
	}
	if money {
		fs = append(fs, tField{Name: "Currency", Type: "text", key: "currency", kind: "currency"})
	}
	if len(a.Sections) > 1 {
		fs = append(fs, tField{Name: "List", Type: "text", key: "section", kind: "section"})
	}
	fs = append(fs, tField{Name: "Open", Type: "url", key: "url", kind: "url"}, tField{Name: "Records", Type: "longtext", key: "refs", kind: "refs"})
	return fs
}

// tablesValues is one row's values by field name.
func tablesValues(a *wide.Analysis, fs []tField, row map[string]any, home string) map[string]any {
	sections := map[string]string{}
	for _, s := range a.Sections {
		sections[s.Key] = s.Title
	}
	out := map[string]any{}
	for _, f := range fs {
		v := row[f.key]
		switch f.kind {
		case "currency":
			out[f.Name] = firstNonEmpty(fmt.Sprint(nz(row["currency"])), home)
			continue
		case "section":
			out[f.Name] = firstNonEmpty(sections[fmt.Sprint(nz(v))], fmt.Sprint(nz(v)))
			continue
		case "url":
			if u, _ := v.(string); strings.HasPrefix(u, "http") {
				out[f.Name] = u
			}
			continue
		case "refs":
			var parts []string
			if list, ok := v.([]wideRef); ok {
				for _, r := range list {
					parts = append(parts, appName(r.App)+": "+r.Label+func() string {
						if r.URL != "" {
							return " " + r.URL
						}
						return ""
					}())
				}
			}
			if len(parts) > 0 {
				out[f.Name] = strings.Join(parts, "\n")
			}
			continue
		}
		if v == nil {
			continue
		}
		switch f.kind {
		case wide.Money:
			out[f.Name] = wide.F(v) / 100
		case wide.Minutes:
			out[f.Name] = float64(int64(wide.F(v)/60*10+0.5)) / 10
		case wide.Pct:
			out[f.Name] = float64(int64(wide.F(v)*1000+0.5)) / 10
		case wide.Int, wide.Num, wide.Days, wide.Score:
			out[f.Name] = wide.F(v)
		case wide.Tags:
			if l, ok := v.([]any); ok {
				var p []string
				for _, x := range l {
					p = append(p, fmt.Sprint(x))
				}
				out[f.Name] = strings.Join(p, ", ")
			} else {
				out[f.Name] = fmt.Sprint(v)
			}
		default:
			out[f.Name] = fmt.Sprint(v)
		}
	}
	return out
}

func nz(v any) any {
	if v == nil {
		return ""
	}
	return v
}

// rowRef is a row's key in its analysis: its own key column, else what it
// is about (section, title and the record it opens).
func rowRef(row map[string]any) string {
	if k, ok := row["key"]; ok && k != nil {
		return fmt.Sprint(k)
	}
	h := sha256.Sum256([]byte(fmt.Sprint(nz(row["section"])) + "\x00" + fmt.Sprint(nz(row["title"])) + "\x00" + fmt.Sprint(nz(row["app"])) + "\x00" + fmt.Sprint(nz(row["path"]))))
	return hex.EncodeToString(h[:10])
}

func hashOf(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:10])
}

// syncCount is what one sync did.
type syncCount struct{ added, changed, removed, same int }

// sendTables keeps every included analysis's table in Pocket Tables in step
// with its result now.
func (s *Server) sendTables(ctx context.Context, u *store.User, o *store.Output, period, trigger string) (*store.Send, error) {
	rec := &store.Send{OutputID: o.ID, Kind: o.Kind, DestApp: o.DestApp, Period: period, Trigger: trigger, Apps: []string{}, Title: "Analyses in Pocket Tables"}
	if on, why := s.linkOn(ctx, u, destTables, scopePublish, "Pocket Tables"); !on {
		rec.State, rec.Detail = "skipped", "the link to Pocket Tables is not on: "+why
		return rec, s.store.AddSend(ctx, u.ID, rec)
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		return nil, err
	}
	defer ms.release()
	epochs := map[string]int64{}
	for app := range ms.apps {
		epochs[app] = s.epochOf(u.ID, app)
	}
	cfg := readTablesConfig(o)
	chosen := s.tiers(ctx, u.ID)
	parts := s.tablesScope(ms, chosen, o, cfg)
	cl, err := s.tablesClient(ctx, u)
	if err != nil {
		rec.State, rec.Detail = "failed", err.Error()
		if r := linkReasonOf(err); r != "" && isOffReason(r) {
			rec.State = "skipped"
		}
		return rec, s.store.AddSend(ctx, u.ID, rec)
	}
	home := firstNonEmpty(ms.meta["money"].HomeCurrency, "EUR")
	var notes []string
	var total syncCount
	carried := map[string]bool{}
	sent := 0
	for _, p := range parts {
		if !p.Included {
			if p.Chosen {
				notes = append(notes, p.Name+": "+p.Why)
			}
			continue
		}
		for a, e := range epochs {
			if s.epochOf(u.ID, a) != e {
				rec.State, rec.Detail = "skipped", appName(a)+" was switched off while the analyses were sent"
				return rec, s.store.AddSend(ctx, u.ID, rec)
			}
		}
		a, _ := wide.ByID(p.ID)
		n, err := s.syncPart(ctx, u, o, &cfg, cl, ms, a, p.Apps, home)
		if err != nil {
			notes = append(notes, p.Name+": "+err.Error())
			continue
		}
		sent++
		for _, app := range p.Apps {
			carried[app] = true
		}
		total.added += n.added
		total.changed += n.changed
		total.removed += n.removed
		total.same += n.same
	}
	// analyses no longer chosen (or no longer allowed): their rows go
	for _, p := range parts {
		if p.Included || cfg.Tables[p.ID] == 0 {
			continue
		}
		n, _ := s.removePart(ctx, u, o, cl, p.ID)
		total.removed += n
	}
	b, _ := json.Marshal(cfg)
	_ = s.store.SetOutputConfig(ctx, u.ID, o.ID, b)
	for app := range carried {
		rec.Apps = append(rec.Apps, app)
	}
	sort.Strings(rec.Apps)
	rec.Tier = tier.A
	if cfg.BaseID != 0 {
		rec.URL = cl.public + "/b/" + strconv.FormatInt(cfg.BaseID, 10)
	}
	rec.Detail = fmt.Sprintf("%d %s: %d rows added, %d changed, %d removed, %d unchanged", sent, plural(sent, "analysis", "analyses"), total.added, total.changed, total.removed, total.same)
	if len(notes) > 0 {
		rec.Detail += ". Not sent: " + strings.Join(notes, "; ")
	}
	rec.State = "sent"
	if sent == 0 {
		rec.State = "skipped"
		if len(notes) == 0 {
			rec.Detail = "nothing to send: no analysis is chosen and allowed at Tier A"
		}
	}
	return rec, s.store.AddSend(ctx, u.ID, rec)
}

// syncPart keeps one analysis's table in step.
func (s *Server) syncPart(ctx context.Context, u *store.User, o *store.Output, cfg *tablesConfig, cl *tablesClient, ms *modelState, a *wide.Analysis, apps []string, home string) (syncCount, error) {
	var n syncCount
	fs := tablesFields(a)
	tid := cfg.Tables[a.ID]
	have := map[string]bool{}
	if tid != 0 {
		var page struct {
			Fields []struct {
				Name string `json:"name"`
			} `json:"fields"`
		}
		if err := cl.do(ctx, http.MethodGet, "/api/v1/tables/"+strconv.FormatInt(tid, 10), nil, &page); err != nil {
			if isGone(err) {
				cfg.Gone[a.ID] = true
				delete(cfg.Tables, a.ID)
				_ = s.store.DropOutputPart(ctx, u.ID, o.ID, a.ID)
				return n, errors.New("its table was deleted in Pocket Tables; approve again to make it again")
			}
			return n, err
		}
		for _, f := range page.Fields {
			have[f.Name] = true
		}
	} else {
		spec := map[string]any{"name": tablesBase, "icon": "📊", "description": "Kept up to date by Pocket Insights: the analyses you chose there. Insights changes only the rows it added.",
			"tables": []any{map[string]any{"name": a.Name, "description": a.Doc, "fields": fs}}}
		var b struct {
			ID     int64 `json:"id"`
			Tables []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"tables"`
		}
		err := cl.do(ctx, http.MethodPost, "/api/v1/bases/build", map[string]any{"spec": spec, "base_id": cfg.BaseID}, &b)
		if err != nil && cfg.BaseID != 0 && isGone(err) {
			// the base was deleted: make a new one
			cfg.BaseID, cfg.Tables = 0, map[string]int64{}
			err = cl.do(ctx, http.MethodPost, "/api/v1/bases/build", map[string]any{"spec": spec}, &b)
		}
		if err != nil {
			return n, err
		}
		cfg.BaseID = b.ID
		for _, t := range b.Tables {
			if t.Name == a.Name && t.ID > tid {
				tid = t.ID
			}
		}
		if tid == 0 {
			return n, errors.New("Pocket Tables did not make its table")
		}
		cfg.Tables[a.ID] = tid
		for _, f := range fs {
			have[f.Name] = true
		}
		_ = s.store.DropOutputPart(ctx, u.ID, o.ID, a.ID)
	}
	file := ms.file(a.Table())
	rows, _, err := s.wideRows(ctx, ms, a, file)
	if err != nil {
		return n, err
	}
	old, err := s.store.OutputRows(ctx, u.ID, o.ID, a.ID)
	if err != nil {
		return n, err
	}
	known := map[string]store.OutputRow{}
	for _, r := range old {
		known[r.Ref] = r
	}
	seen := map[string]bool{}
	path := "/api/v1/tables/" + strconv.FormatInt(tid, 10) + "/records"
	for _, row := range rows {
		ref := a.ID + ":" + rowRef(row)
		if seen[ref] {
			continue
		}
		seen[ref] = true
		vals := tablesValues(a, fs, row, home)
		for k := range vals {
			if !have[k] {
				delete(vals, k) // a field the person removed, or one added since the table was made
			}
		}
		h := hashOf(vals)
		if k, ok := known[ref]; ok {
			if k.Hash == h {
				n.same++
				continue
			}
			err := cl.do(ctx, http.MethodPut, "/api/v1/records/"+k.DestID, map[string]any{"values": vals}, nil)
			if err == nil {
				n.changed++
				_ = s.store.PutOutputRow(ctx, u.ID, o.ID, store.OutputRow{Part: a.ID, Ref: ref, DestID: k.DestID, Hash: h, Apps: apps})
				continue
			}
			if !isGone(err) {
				return n, err
			}
			// deleted there by the person: add it again
		}
		var made struct {
			ID int64 `json:"id"`
		}
		// the ref names this sync, so a row removed earlier (kept in Tables'
		// bin with its ref) never stands in for a new one
		if err := cl.do(ctx, http.MethodPost, path, map[string]any{"values": vals, "ref": ref + ":" + h + ":" + cl.run}, &made); err != nil {
			if isGone(err) {
				cfg.Gone[a.ID] = true
				delete(cfg.Tables, a.ID)
				_ = s.store.DropOutputPart(ctx, u.ID, o.ID, a.ID)
				return n, errors.New("its table was deleted in Pocket Tables; approve again to make it again")
			}
			return n, err
		}
		n.added++
		_ = s.store.PutOutputRow(ctx, u.ID, o.ID, store.OutputRow{Part: a.ID, Ref: ref, DestID: strconv.FormatInt(made.ID, 10), Hash: h, Apps: apps})
	}
	for _, k := range old {
		if seen[k.Ref] {
			continue
		}
		if err := cl.do(ctx, http.MethodDelete, "/api/v1/records/"+k.DestID, nil, nil); err != nil && !isGone(err) {
			return n, err
		}
		_ = s.store.DropOutputRow(ctx, u.ID, o.ID, a.ID, k.Ref)
		n.removed++
	}
	return n, nil
}

// removePart removes every row Insights put in one analysis's table.
func (s *Server) removePart(ctx context.Context, u *store.User, o *store.Output, cl *tablesClient, part string) (int, error) {
	rows, err := s.store.OutputRows(ctx, u.ID, o.ID, part)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, k := range rows {
		if err := cl.do(ctx, http.MethodDelete, "/api/v1/records/"+k.DestID, nil, nil); err != nil && !isGone(err) {
			return n, err
		}
		_ = s.store.DropOutputRow(ctx, u.ID, o.ID, part, k.Ref)
		n++
	}
	return n, nil
}

// removeTablesRowsWith runs when a link goes off: the rows Insights keeps in
// Pocket Tables that carried that app's data are removed there (when the
// link to Tables is on; else the notice says where they are).
func (s *Server) removeTablesRowsWith(uid int64, app string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	u, err := s.store.GetUser(ctx, uid)
	if err != nil {
		return
	}
	o, err := s.store.GetOutput(ctx, uid, outTables, destTables)
	if err != nil || o == nil {
		return
	}
	rows, err := s.store.OutputRows(ctx, uid, o.ID, "")
	if err != nil {
		return
	}
	parts := map[string]bool{}
	for _, r := range rows {
		for _, a := range r.Apps {
			if a == app {
				parts[r.Part] = true
			}
		}
	}
	if len(parts) == 0 {
		return
	}
	names := []string{}
	for p := range parts {
		if a, ok := wide.ByID(p); ok {
			names = append(names, a.Name)
		} else {
			names = append(names, p)
		}
	}
	sort.Strings(names)
	cl, err := s.tablesClient(ctx, u)
	if err != nil {
		s.notice(ctx, uid, app, "output", fmt.Sprintf("%s is off. Insights keeps %s in Pocket Tables with its data, but could not reach Pocket Tables to remove them (%v); delete those rows there, or switch the link to Tables on so Insights removes them.", appName(app), strings.Join(names, ", "), err))
		return
	}
	n := 0
	for p := range parts {
		k, _ := s.removePart(ctx, u, o, cl, p)
		n += k
	}
	s.notice(ctx, uid, app, "output", fmt.Sprintf("%s is off, so Insights removed the %d %s it had put in Pocket Tables with its data (%s).", appName(app), n, plural(n, "row", "rows"), strings.Join(names, ", ")))
}

// sendOther sends an output of a kind this build does not know.
func (s *Server) sendOther(ctx context.Context, u *store.User, o *store.Output, period, trigger string) (*store.Send, error) {
	if f, ok := outputSenders[o.Kind]; ok {
		return f(s, ctx, u, o, period, trigger)
	}
	rec := &store.Send{OutputID: o.ID, Kind: o.Kind, DestApp: o.DestApp, Period: period, Trigger: trigger, Apps: []string{}, State: "skipped", Detail: "this kind of output is not known"}
	return rec, s.store.AddSend(ctx, u.ID, rec)
}

// outputSenders are the other outputs (day types to Pocket Flows).
var outputSenders = map[string]func(s *Server, ctx context.Context, u *store.User, o *store.Output, period, trigger string) (*store.Send, error){}

// ---- the person's side ----

// GET /outputs/tables: the approval, the link, every analysis that can be
// kept in Pocket Tables and why not, and what was sent.
func (s *Server) handleTablesOutput(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	o, err := s.store.GetOutput(ctx, u.ID, outTables, destTables)
	if err != nil {
		s.fail(w, err, "tables")
		return
	}
	on, why := s.linkOn(ctx, u, destTables, scopePublish, "Pocket Tables")
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "tables")
		return
	}
	cfg := readTablesConfig(o)
	parts := s.tablesScope(ms, s.tiers(ctx, u.ID), o, cfg)
	ms.release()
	all, err := s.store.Sends(ctx, u.ID, 60)
	if err != nil {
		s.fail(w, err, "tables")
		return
	}
	sends := []store.Send{}
	for _, x := range all {
		if x.Kind == outTables {
			sends = append(sends, x)
		}
	}
	rows := 0
	if o != nil {
		if list, err := s.store.OutputRows(ctx, u.ID, o.ID, ""); err == nil {
			rows = len(list)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"output": o, "config": cfg, "rows": rows, "parts": parts, "sends": sends,
		"destination": map[string]any{"app": destTables, "name": "Pocket Tables", "on": on, "why": why, "tier": tier.A}})
}

// PUT /outputs/tables {analyses, time, enabled}: approve (or approve again)
// the analyses kept in Pocket Tables, every day at a time. Only {enabled}
// switches an approved output on or off without widening it.
func (s *Server) handleTablesOutputSave(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		Analyses []string `json:"analyses"`
		Time     string   `json:"time"`
		Enabled  bool     `json:"enabled"`
	}
	keys, err := decodeKeys(r, &in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	cur, err := s.store.GetOutput(ctx, u.ID, outTables, destTables)
	if err != nil {
		s.fail(w, err, "tables")
		return
	}
	if len(keys) == 1 && keys["enabled"] {
		if cur == nil {
			writeErr(w, http.StatusConflict, "approve the analyses first")
			return
		}
		next := ""
		if in.Enabled {
			next = utcStamp(nextRun(cur.Schedule, s.now()))
		}
		if err := s.store.SetOutputEnabled(ctx, u.ID, cur.ID, in.Enabled, next); err != nil {
			s.fail(w, err, "tables")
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
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "tables")
		return
	}
	defer ms.release()
	chosen := s.tiers(ctx, u.ID)
	cfg := readTablesConfig(cur)
	cfg.Analyses = nil
	apps := map[string]string{}
	seen := map[string]bool{}
	for _, id := range in.Analyses {
		a, ok := wide.ByID(id)
		if !ok || !a.Output {
			writeErr(w, http.StatusBadRequest, "no such analysis to keep in Pocket Tables: "+id)
			return
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		t, used := wideTier(ms, chosen, a)
		if t != tier.A {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("%s is Tier %s (it reads %s): only Tier A results are kept in Pocket Tables", a.Name, t, strictApps(used, chosen)))
			return
		}
		// it may read every app it reads, each at its tier now
		for _, app := range modelApps(a) {
			if tier.Of(app, chosen) == tier.A {
				apps[app] = tier.A
			}
		}
		cfg.Analyses = append(cfg.Analyses, id)
		delete(cfg.Gone, id)
	}
	if len(cfg.Analyses) == 0 {
		writeErr(w, http.StatusBadRequest, "choose at least one analysis")
		return
	}
	b, _ := json.Marshal(cfg)
	o := &store.Output{Kind: outTables, DestApp: destTables, Schedule: sch, Apps: apps, Enabled: !keys["enabled"] || in.Enabled, Config: b}
	if o.Enabled {
		o.NextAt = utcStamp(nextRun(sch, s.now()))
	}
	if err := s.store.SaveOutput(ctx, u.ID, o); err != nil {
		s.fail(w, err, "tables")
		return
	}
	_ = s.store.CacheDelete(ctx, fmt.Sprintf("output:%d:due", o.ID))
	writeJSON(w, http.StatusOK, o)
}

// DELETE /outputs/tables[?remove=1]: withdraw the approval; with remove,
// Insights also removes every row it put in Pocket Tables.
func (s *Server) handleTablesOutputDelete(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	o, err := s.store.GetOutput(ctx, u.ID, outTables, destTables)
	if err != nil || o == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	removed := 0
	if r.URL.Query().Get("remove") == "1" {
		cl, err := s.tablesClient(ctx, u)
		if err != nil {
			writeErr(w, http.StatusConflict, "Pocket Tables cannot be reached to remove the rows: "+err.Error())
			return
		}
		cfg := readTablesConfig(o)
		parts := map[string]bool{}
		for id := range cfg.Tables {
			parts[id] = true
		}
		if rows, err := s.store.OutputRows(ctx, u.ID, o.ID, ""); err == nil {
			for _, x := range rows {
				parts[x.Part] = true
			}
		}
		for p := range parts {
			n, err := s.removePart(ctx, u, o, cl, p)
			removed += n
			if err != nil {
				writeErr(w, http.StatusBadGateway, err.Error())
				return
			}
		}
	}
	if err := s.store.DeleteOutput(ctx, u.ID, o.ID); err != nil {
		s.fail(w, err, "tables")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
}

// POST /outputs/tables/send: keep the tables in step now.
func (s *Server) handleTablesOutputSend(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	o, err := s.store.GetOutput(ctx, u.ID, outTables, destTables)
	if err != nil || o == nil {
		writeErr(w, http.StatusConflict, "approve the analyses first")
		return
	}
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
	defer cancel()
	rec, err := s.sendTables(c, u, o, s.now().Format("2006-01-02"), "manual")
	if err != nil {
		s.fail(w, err, "tables")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// modelApps are the apps an analysis's result reads.
func modelApps(a *wide.Analysis) []string { return model.Apps(a.Table()) }
