package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-core/sdk/appkit"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/appview"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- the apps Insights reads ----
//
// Insights reaches other apps only through Pocket Core links, for one person
// at a time, with the scope move:export: the app's own full export, the file
// Pocket Move would carry. Every pull asks Core for a fresh five-minute token
// (never kept), and every read of the stored data asks Core whether the link
// is still on. There is no direct (URL + token) mode: a link the person
// switches off in Core is the one switch that stops everything.
//
// Vault and Wallet are never connected: there is no adapter for them and
// Insights never asks for their links.

const scopeExport = "move:export"

// scopeRecords is the route that filters at the source (Pocket Core SDK,
// docs/records.md): only the fields the app lists, never file contents,
// message bodies or notes. Every app added from stage 7 on is read only
// through it; its export is never asked for.
const scopeRecords = "pocket:records"

// sourceApp is one app Insights reads.
type sourceApp struct {
	slug, name string
	reason     string
	path       string // the KindPocket export (the app's Portable declaration)
	// records: read only through pocket:records (no export, no fallback)
	records bool
}

// scope is the link scope Insights holds for the app.
func (a sourceApp) scope() string {
	if a.records {
		return scopeRecords
	}
	return scopeExport
}

var (
	appGarage  = sourceApp{"garage", "Pocket Garage", "Read your service records, repairs and fill-ups (not their documents) each night, for the car-cost view", "/api/v1/export.json", false}
	appMoney   = sourceApp{"money", "Pocket Money", "Read your transactions and categories (not receipts or attachments) each night, for the car-cost view", "/api/v1/export/money.json", false}
	appTime    = sourceApp{"time", "Pocket Time", "Read your projects and time entries (not their notes) each night, for project economics", "/api/v1/export.json", false}
	appInvoic  = sourceApp{"invoicing", "Pocket Invoicing", "Read your clients' names, invoices, payments and time entries (no addresses, e-mails, notes or attachments) each night, for project economics", "/api/v1/export.json", false}
	appCal     = sourceApp{"calendar", "Pocket Calendar", "Read your own calendars' events (titles, places and times; not descriptions, guests or attachments) each night, as context for unusual spending", "/api/v1/export.ics", false}
	appPlaces  = sourceApp{"places", "Pocket Places", "Read your places and visits (not notes or who you were with) each night, as context for unusual spending", "/api/v1/export.json", false}
	appWeather = sourceApp{"weather", "Pocket Weather", "Read your weather diary (not your notes) each night, as context for unusual spending", "/api/v1/export.json", false}
	sourceApps = []sourceApp{appGarage, appMoney, appTime, appInvoic, appCal, appPlaces, appWeather}
)

// the apps read through pocket:records (intake specs, app_<slug>.go)
func init() {
	for _, slug := range intake.SpecApps() {
		sp := intake.Specs[slug]
		sourceApps = append(sourceApps, sourceApp{slug: sp.App, name: sp.Name, reason: sp.Reason, path: recordsPath, records: true})
		v := sp.View
		appview.Metas[slug] = appview.Meta{Measure: firstNonEmpty(v.Measure, "Records"), Group: firstNonEmpty(v.GroupTitle, "By group"), Group2: v.Group2Name,
			Unresolved: firstNonEmpty(v.Review, "Nothing to review inside "+sp.Name+".")}
	}
}

func sourceBySlug(slug string) (sourceApp, bool) {
	for _, a := range sourceApps {
		if a.slug == slug {
			return a, true
		}
	}
	return sourceApp{}, false
}

// linkUses is the manifest's Uses: the exports it reads, and the one link it
// writes through (a new note in Pocket Notes: the weekly review, sent only
// once the person approves it in Insights too).
func linkUses() []core.Use {
	out := make([]core.Use, 0, len(sourceApps)+1)
	for _, a := range sourceApps {
		out = append(out, core.Use{App: a.slug, Scopes: []string{a.scope()}, Reason: a.reason})
	}
	out = append(out, core.Use{App: destNotes, Scopes: []string{core.ScopeCapture}, Reason: "Write your weekly review into Pocket Notes once a week (only after you approve it in Insights, and only Tier A data)"})
	out = append(out, core.Use{App: destTables, Scopes: []string{scopePublish}, Reason: "Keep the analyses you choose in a base of their own in Pocket Tables, to see them on your phone (only after you approve them in Insights, and only Tier A data)"})
	return append(out, adminUses()...)
}

// linker is what Insights needs from Pocket Core (a fake in tests).
type linker interface {
	Configured() bool
	ActAs(ctx context.Context, email, target string, scopes ...string) (*core.LinkToken, error)
	LinkStatus(ctx context.Context, email, target string) ([]core.LinkState, error)
	CaptureIn(ctx context.Context, email, app string, in core.CaptureInput) (*core.CaptureResult, error)
	Homelab(ctx context.Context, email, since string) (*core.HomelabReport, error)
}

// httpDoer fetches exports: no overall timeout (a big export streams for a
// while), but a header timeout and an idle read guard in the caller.
type httpDoer struct {
	c  *http.Client
	ua string
}

func newHTTPDoer(ua string) *httpDoer {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 2 * time.Minute
	return &httpDoer{c: &http.Client{Transport: tr, Timeout: 30 * time.Minute}, ua: ua}
}

// ---- grants ----

type grant int

const (
	grantOn      grant = iota
	grantOff           // switched off (or never switched on) in Core
	grantUnknown       // Core did not answer: hide, but delete nothing
)

// grantFor asks Core whether the person's link to app is on right now.
func (s *Server) grantFor(ctx context.Context, u *store.User, app string) (grant, string) {
	if src, err := s.store.GetSource(ctx, u.ID, app); err == nil && src.Demo {
		return grantOn, ""
	}
	if !s.links.Configured() {
		return grantOff, "there is no Pocket Core on this box; Insights reads other apps only through it"
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list, err := s.links.LinkStatus(c, u.Email, app)
	if err != nil {
		return grantUnknown, "Pocket Core did not answer: " + err.Error()
	}
	a, _ := sourceBySlug(app)
	for _, l := range list {
		if l.Scope == a.scope() {
			if l.On {
				return grantOn, ""
			}
			if l.State == "needs_confirmation" {
				// an admin's grant for bulk reads is missing (Core 0.59.0): the
				// person never switched anything off, so hide but delete nothing
				return grantUnknown, "an admin has to confirm Insights' nightly read of " + a.name + " in Pocket Core (Links → Bulk export and import)"
			}
			return grantOff, linkText(app, l.State)
		}
	}
	return grantOff, linkText(app, "not_declared")
}

func linkText(app, reason string) string {
	a, _ := sourceBySlug(app)
	if t := appkit.LinkReason("Insights", a.name, reason); t != "" {
		return t
	}
	return reason
}

// isOffReason tells a refusal that means "switched off" from a fault.
func isOffReason(reason string) bool {
	switch reason {
	case "off_admin", "off_person", "not_in_audience", "not_offered", "not_declared", "target_missing", "unknown_user":
		return true
	}
	return false
}

// readable decides, on every read, whether a person's data from app may be
// shown: the restore gate must have run, the link must be on in Core right
// now, and a snapshot must exist. A link found off is cleaned up at once.
func (s *Server) readable(ctx context.Context, u *store.User, app string) (*store.Source, bool, string) {
	src, err := s.store.GetSource(ctx, u.ID, app)
	if err != nil {
		return nil, false, err.Error()
	}
	if src.SnapshotID == nil && !src.Hidden && !src.Demo {
		// Insights holds nothing of this app: nothing to hide or delete, so
		// Core is not asked (with dozens of apps, every page would ask about
		// each). The next pull asks, and a link found off is cleaned up then.
		switch src.State {
		case store.StateRevoked:
			return src, false, firstNonEmpty(src.Detail, "switched off: the link is off in Pocket Core")
		case store.StateMissing:
			return src, false, "the first pull did not finish: " + src.Detail
		}
		return src, false, "not pulled yet"
	}
	g, why := s.grantFor(ctx, u, app)
	switch g {
	case grantOff:
		if src.SnapshotID != nil || src.State != store.StateRevoked {
			s.revoke(context.WithoutCancel(ctx), u.ID, app, why)
			src, _ = s.store.GetSource(ctx, u.ID, app)
		}
		return src, false, "switched off: " + why
	case grantUnknown:
		return src, false, why + " (hidden until it does)"
	}
	if src.Hidden {
		return src, false, firstNonEmpty(src.HiddenReason, "hidden until a fresh pull confirms it")
	}
	if src.SnapshotID == nil {
		if src.State == store.StateMissing {
			return src, false, "the first pull did not finish: " + src.Detail
		}
		return src, false, "not pulled yet"
	}
	return src, true, ""
}

// revoke runs when a link is found off: the app's data for that person is
// blocked at once (epoch: no pull under way may publish), then every
// snapshot, inventory row and tombstone is deleted, and the notice lists
// what Insights already wrote into other apps with that app's data (the
// weekly reviews), so the person can delete it there.
func (s *Server) revoke(ctx context.Context, uid int64, app, why string) {
	s.bumpEpoch(uid, app)
	l := s.lock(uid, app)
	l.Lock()
	defer l.Unlock()
	s.revokeLocked(ctx, uid, app, why)
}

// revokeLocked is revoke for a caller that already holds the app's lock.
func (s *Server) revokeLocked(ctx context.Context, uid int64, app, why string) {
	s.bumpEpoch(uid, app)
	fl := s.fileLock(uid, app)
	fl.Lock()
	snaps, err := s.store.ForgetApp(ctx, uid, app)
	if err != nil {
		fl.Unlock()
		s.log.Error("revoke", "user", uid, "app", app, "err", err)
		return
	}
	if err := s.lake.RemovePerson(uid, app); err != nil {
		s.log.Error("revoke: lake", "user", uid, "app", app, "err", err)
	}
	if app == appMoney.slug {
		s.adminForgetPerson(ctx, uid) // what they shared with the admins goes too
	}
	fl.Unlock()
	if len(snaps) > 0 {
		a, _ := sourceBySlug(app)
		s.notice(ctx, uid, app, "revoked", fmt.Sprintf("The link to %s is off (%s). Insights deleted everything it held from %s: %d snapshot(s) and their cached results. %s", a.name, why, a.name, len(snaps), s.sentElsewhere(ctx, uid, app)))
		s.log.Info("link off: data deleted", "user", uid, "app", app, "snapshots", len(snaps))
		go s.removeTablesRowsWith(uid, app)
	}
}

// sentElsewhere lists what Insights wrote into other apps with data from
// app (the weekly reviews in Pocket Notes), so the person can delete it there.
func (s *Server) sentElsewhere(ctx context.Context, uid int64, app string) string {
	sent, err := s.store.SentWith(ctx, uid, app)
	if err != nil || len(sent) == 0 {
		return "Insights has not written anything with data from it into other apps, so there is nothing to delete elsewhere."
	}
	var parts []string
	notes, tables, days := 0, 0, 0
	var keep []store.Send
	for _, x := range sent {
		switch x.DestApp {
		case destTables:
			tables++
		case destFlows:
			days++
		default:
			keep = append(keep, x)
		}
	}
	flowsNote := ""
	if days > 0 {
		flowsNote = fmt.Sprintf(" %d %s worked out partly from it went to Pocket Flows; events cannot be taken back (the flows they started are in Pocket Flows' runs).", days, plural(days, "day type", "day types"))
	}
	sent = keep
	notes = len(sent)
	if notes == 0 {
		if tables > 0 {
			return "Insights had kept analyses with data from it in Pocket Tables; it removes those rows there now." + flowsNote
		}
		if days > 0 {
			return strings.TrimSpace(flowsNote)
		}
		return "Insights has not written anything with data from it into other apps, so there is nothing to delete elsewhere."
	}
	for i, x := range sent {
		if i == 20 {
			parts = append(parts, fmt.Sprintf("and %d more", len(sent)-20))
			break
		}
		p := fmt.Sprintf("%q in %s (%s)", x.Title, appNameOr(x.DestApp), x.At[:10])
		if x.URL != "" {
			p += " " + x.URL
		}
		parts = append(parts, p)
	}
	out := fmt.Sprintf("Insights had written %d %s with data from it into other apps; they stay there until you delete them: %s.", len(sent), plural(len(sent), "note", "notes"), strings.Join(parts, "; "))
	if tables > 0 {
		out += " The analyses it kept in Pocket Tables with that data are removed there now."
	}
	return out + flowsNote
}

func appNameOr(slug string) string {
	if slug == destNotes {
		return "Pocket Notes"
	}
	if slug == destTables {
		return "Pocket Tables"
	}
	return appName(slug)
}

// linkReasonOf extracts Core's refusal reason ("" if it is not a refusal).
func linkReasonOf(err error) string {
	var le *core.LinkError
	if errors.As(err, &le) {
		return le.Reason
	}
	return ""
}
