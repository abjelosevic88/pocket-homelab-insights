package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/admin"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/config"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- a fake Pocket Core: per person and app, the move:export link is on or off ----

type fakeCore struct {
	mu   sync.Mutex
	on   map[string]bool // email/app
	urls map[string]string
	down bool // Core does not answer
	// notes kept through pocket:capture (the weekly review), by request id
	notes    map[string]core.CaptureInput
	notesErr error
	// events published on the bus (day types for Flows)
	events []fakeEvent
	// the admins' homelab links (homelab:admin-read), email/source, and
	// Core's own answer for core
	adminOn  map[string]bool
	coreRep  *core.HomelabReport
	homelabN int // reads of Core's homelab answer
	// a refusal other than off_person for a link that is not on, email/app
	// (needs_confirmation: no admin grant for move:export, Core 0.59.0)
	state map[string]string
}

func (f *fakeCore) setAdmin(email, source string, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.adminOn == nil {
		f.adminOn = map[string]bool{}
	}
	f.adminOn[email+"/"+source] = on
}

func (f *fakeCore) Homelab(ctx context.Context, email, since string) (*core.HomelabReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, fmt.Errorf("connection refused")
	}
	if !f.adminOn[email+"/core"] {
		return nil, &core.LinkError{Reason: "off_person", Message: "off"}
	}
	f.homelabN++
	if f.coreRep == nil {
		return &core.HomelabReport{SchemaVersion: core.HomelabSchema, App: "core", Complete: true, Since: since}, nil
	}
	rep := *f.coreRep
	return &rep, nil
}

type fakeEvent struct {
	Topic, Subject string
	Payload        map[string]any
}

func (f *fakeCore) Publish(ctx context.Context, topic, subject string, payload any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return fmt.Errorf("connection refused")
	}
	p, _ := payload.(map[string]any)
	f.events = append(f.events, fakeEvent{topic, subject, p})
	return nil
}

func newFakeCore() *fakeCore {
	return &fakeCore{on: map[string]bool{}, urls: map[string]string{}, notes: map[string]core.CaptureInput{}}
}

func (f *fakeCore) set(email, app string, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.on[email+"/"+app] = on
}

func (f *fakeCore) Configured() bool { return true }

func (f *fakeCore) ActAs(ctx context.Context, email, target string, scopes ...string) (*core.LinkToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, fmt.Errorf("connection refused")
	}
	if len(scopes) == 1 && scopes[0] == core.ScopeHomelab {
		if !f.adminOn[email+"/"+target] {
			return nil, &core.LinkError{Reason: "off_person", Message: "off"}
		}
		return &core.LinkToken{AccessToken: "pcx_admin_" + target, URL: f.urls[target], App: target}, nil
	}
	if a, _ := sourceBySlug(target); len(scopes) != 1 || (scopes[0] != a.scope() && !(target == destTables && scopes[0] == scopePublish)) {
		return nil, &core.LinkError{Reason: "not_declared", Message: "scope"}
	}
	if !f.on[email+"/"+target] {
		if r := f.state[email+"/"+target]; r != "" {
			return nil, &core.LinkError{Reason: r, Message: r}
		}
		return nil, &core.LinkError{Reason: "off_person", Message: "off"}
	}
	return &core.LinkToken{AccessToken: "pcx_" + target, URL: f.urls[target], PublicURL: "https://" + target + ".test", App: target}, nil
}

func (f *fakeCore) LinkStatus(ctx context.Context, email, target string) ([]core.LinkState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, fmt.Errorf("connection refused")
	}
	for _, s := range admin.Sources {
		if s.Slug == target {
			on := f.adminOn[email+"/"+target]
			st := "on"
			if !on {
				st = "off_person"
			}
			return []core.LinkState{{App: target, Scope: core.ScopeHomelab, State: st, On: on}}, nil
		}
	}
	on := f.on[email+"/"+target]
	st := "on"
	if !on {
		st = "off_person"
		if r := f.state[email+"/"+target]; r != "" {
			st = r
		}
	}
	a, _ := sourceBySlug(target)
	scope := a.scope()
	if target == destNotes {
		scope = core.ScopeCapture
	}
	if target == destTables {
		scope = scopePublish
	}
	return []core.LinkState{{App: target, Scope: scope, State: st, On: on}}, nil
}

// CaptureIn keeps a note in Pocket Notes (pocket:capture): the same request
// id again answers the same note, as Notes does.
func (f *fakeCore) CaptureIn(ctx context.Context, email, app string, in core.CaptureInput) (*core.CaptureResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, fmt.Errorf("connection refused")
	}
	if app != destNotes || !f.on[email+"/"+app] {
		return nil, &core.LinkError{Reason: "off_person", Message: "off"}
	}
	if f.notesErr != nil {
		return nil, f.notesErr
	}
	if prev, ok := f.notes[in.RequestID]; ok && prev.Text != in.Text {
		return nil, &core.CapabilityError{App: app, Status: 400, Message: "this was already kept with other words"}
	}
	f.notes[in.RequestID] = in
	id := fmt.Sprint(len(f.notes))
	return &core.CaptureResult{ID: id, Title: in.Title, URL: "https://notes.test/notes/" + id}, nil
}

// ---- fake Garage and Money: exports in the real shapes, per person ----

type gRecord struct {
	ID, Vehicle int64
	Kind, Date  string
	Desc        string
	Cost        int64
	MoneyTx     int64
	Fuel        bool
}

type mTx struct {
	ID          int64
	Date        string
	Amount      int64
	Currency    string
	Home        int64
	Cat         int64
	Source, Ext string
	Desc        string
}

type fakeApps struct {
	mu      sync.Mutex
	garage  map[string][]gRecord // by person (the token's person is fixed per test)
	money   map[string][]mTx
	who     string // whose export the next request serves
	fail    map[string]int
	hook    map[string]func()
	extra   map[string]string // extra top-level JSON members, e.g. a forbidden blob
	schema  map[string]string
	cutOff  map[string]bool
	gServer *httptest.Server
	mServer *httptest.Server
	// Time and Invoicing serve a whole export document per person
	raw     map[string]map[string]string
	tServer *httptest.Server
	iServer *httptest.Server
	// Calendar, Places and Weather (and Money, when raw["money"] has a
	// document for the person) serve a whole export per person too
	xServer map[string]*httptest.Server
	// the change feed (feed_test.go): apps that have one, and its state
	feeds map[string]*fakeFeed
}

func newFakeApps(t *testing.T) *fakeApps {
	f := &fakeApps{garage: map[string][]gRecord{}, money: map[string][]mTx{}, fail: map[string]int{}, hook: map[string]func(){}, extra: map[string]string{}, schema: map[string]string{}, cutOff: map[string]bool{}}
	f.raw = map[string]map[string]string{"time": {}, "invoicing": {}, "money": {}, "calendar": {}, "places": {}, "weather": {}}
	f.xServer = map[string]*httptest.Server{}
	for _, app := range []string{"calendar", "places", "weather"} {
		app := app
		f.xServer[app] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.serve(w, r, app) }))
		t.Cleanup(f.xServer[app].Close)
	}
	f.gServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.serve(w, r, "garage") }))
	f.mServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.serve(w, r, "money") }))
	f.tServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.serve(w, r, "time") }))
	f.iServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.serve(w, r, "invoicing") }))
	t.Cleanup(f.gServer.Close)
	t.Cleanup(f.mServer.Close)
	t.Cleanup(f.tServer.Close)
	t.Cleanup(f.iServer.Close)
	return f
}

func (f *fakeApps) serve(w http.ResponseWriter, r *http.Request, app string) {
	f.mu.Lock()
	if h := f.hook[app]; h != nil {
		delete(f.hook, app)
		f.mu.Unlock()
		h()
		f.mu.Lock()
	}
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer pcx_"+app {
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	if code := f.fail[app]; code != 0 {
		http.Error(w, "boom", code)
		return
	}
	if r.URL.Path == changesPath {
		f.serveFeed(w, r, app)
		return
	}
	var body string
	switch app {
	case "garage":
		if r.URL.Path != "/api/v1/export.json" {
			http.NotFound(w, r)
			return
		}
		body = f.garageJSON(f.who)
	case "money":
		if r.URL.Path != "/api/v1/export/money.json" {
			http.NotFound(w, r)
			return
		}
		body = f.moneyJSON(f.who)
		if raw := f.raw["money"][f.who]; raw != "" {
			body = raw
		}
	case "time", "invoicing", "places", "weather":
		if r.URL.Path != "/api/v1/export.json" {
			http.NotFound(w, r)
			return
		}
		body = f.raw[app][f.who]
	case "calendar":
		if r.URL.Path != "/api/v1/export.ics" {
			http.NotFound(w, r)
			return
		}
		body = f.raw[app][f.who]
	}
	if f.cutOff[app] {
		body = body[:len(body)/2]
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, body)
}

func (f *fakeApps) garageJSON(who string) string {
	type rec map[string]any
	var recs, fuel []rec
	for _, x := range f.garage[who] {
		m := rec{"id": x.ID, "vehicle_id": x.Vehicle, "date": x.Date, "description": x.Desc, "cost": x.Cost, "currency": "EUR",
			"notes": "private notes that must not be kept", "vendor": "AutoServis", "parts": []rec{{"name": "wiper motor", "qty": 1, "cost": x.Cost}},
			"money_tx_id": nil, "money_user_id": nil, "documents": 2, "updated_at": "2026-11-01T10:00:00Z"}
		if x.MoneyTx != 0 {
			m["money_tx_id"] = x.MoneyTx
		}
		if x.Fuel {
			m["volume"], m["station"], m["lat"], m["lng"] = 42.5, "OMV", 44.8, 20.4
			delete(m, "description")
			fuel = append(fuel, m)
		} else {
			m["kind"] = x.Kind
			recs = append(recs, m)
		}
	}
	if recs == nil {
		recs = []rec{}
	}
	if fuel == nil {
		fuel = []rec{}
	}
	doc := map[string]any{"format": "pocket-garage/vehicles", "version": "0.40.0", "exported_at": "2026-11-30T10:00:00Z",
		"vehicles": []any{map[string]any{"format": "pocket-garage/vehicle", "version": "0.40.0",
			"vehicle": map[string]any{"id": 1, "name": "Octavia", "make": "Skoda", "model": "Octavia", "year": 2019, "currency": "EUR", "vin": "TMB123", "plate": "BG-123-AA", "has_image": true},
			"records": recs, "fuel": fuel, "odometer": []any{}, "reminders": []any{}, "plans": []any{}, "notes": []any{map[string]any{"id": 1, "body": "short note"}},
			"dawarich_days": []any{}}}}
	if v := f.schema["garage"]; v != "" {
		doc["schema_version"] = v
	}
	b, _ := json.Marshal(doc)
	return addExtra(string(b), f.extra["garage"])
}

func (f *fakeApps) moneyJSON(who string) string {
	var txs []map[string]any
	for _, x := range f.money[who] {
		cur := x.Currency
		if cur == "" {
			cur = "EUR"
		}
		home := x.Home
		if home == 0 && cur == "EUR" {
			home = x.Amount
		}
		txs = append(txs, map[string]any{"id": x.ID, "kind": "expense", "date": x.Date, "time": "12:00", "account_id": 1, "amount": x.Amount, "amount_home": home,
			"currency": cur, "category_id": x.Cat, "description": x.Desc, "payee": "AutoServis", "notes": "private", "source": x.Source, "external_id": x.Ext,
			"attachments": []any{map[string]any{"id": 9, "name": "receipt.jpg", "mime": "image/jpeg", "size": 120000}}, "attachment_count": 1, "splits": []any{}, "tags": []string{}})
	}
	if txs == nil {
		txs = []map[string]any{}
	}
	doc := map[string]any{"app": "pocket-money", "version": "1.9.0", "exported_at": "2026-11-30T10:00:00Z", "home_currency": "EUR",
		"accounts":   []any{map[string]any{"id": 1, "name": "Card", "currency": "EUR"}},
		"categories": []any{map[string]any{"id": 1, "name": "Groceries", "kind": "expense"}, map[string]any{"id": 3, "name": "Car", "kind": "expense"}},
		"tags":       []any{}, "transactions": txs, "subscriptions": []any{}, "budgets": []any{}, "goals": []any{}, "templates": []any{}, "rules": []any{},
		"receipts":  []any{map[string]any{"id": 1, "journal": strings.Repeat("=== FISCAL RECEIPT ===\n", 40), "items": []any{map[string]any{"name": "bread", "total": 120}}}},
		"merchants": []any{}, "product_groups": []any{}}
	if v := f.schema["money"]; v != "" {
		doc["schema_version"] = v
	}
	b, _ := json.Marshal(doc)
	return addExtra(string(b), f.extra["money"])
}

func addExtra(doc, extra string) string {
	if extra == "" {
		return doc
	}
	return strings.TrimSuffix(doc, "}") + "," + extra + "}"
}

// ---- the Insights under test ----

type harness struct {
	t    *testing.T
	dir  string
	cfg  *config.Config
	st   *store.Store
	s    *Server
	h    http.Handler
	core *fakeCore
	apps *fakeApps
	tok  map[string]string // email → API token
	user map[string]*store.User
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	return startHarness(t, dir, newFakeCore(), newFakeApps(t), nil)
}

func startHarness(t *testing.T, dir string, fc *fakeCore, fa *fakeApps, prev *harness) *harness {
	t.Helper()
	cfg := testConfig(dir)
	cfg.PullMaxBytes, cfg.PullWindowHours, cfg.RestoreGap = 1<<20, 4, 15*time.Minute
	st, err := store.Open(cfg.DBPath, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	fc.urls["garage"], fc.urls["money"] = fa.gServer.URL, fa.mServer.URL
	fc.urls["time"], fc.urls["invoicing"] = fa.tServer.URL, fa.iServer.URL
	for app, srv := range fa.xServer {
		fc.urls[app] = srv.URL
	}
	s.links = fc
	s.events = fc
	h := &harness{t: t, dir: dir, cfg: cfg, st: st, s: s, h: s.Router(), core: fc, apps: fa, tok: map[string]string{}, user: map[string]*store.User{}}
	t.Cleanup(func() { s.Close(); st.Close() })
	if prev != nil {
		h.tok, h.user = prev.tok, prev.user
	}
	return h
}

// person creates (once) an account with an API token.
func (h *harness) person(email string) *store.User {
	h.t.Helper()
	if u, ok := h.user[email]; ok {
		return u
	}
	ctx := context.Background()
	role := "member"
	if len(h.user) == 0 {
		role = "admin"
	}
	u := &store.User{Email: email, Name: strings.Split(email, "@")[0], Role: role, PasswordHash: "x"}
	if err := h.st.CreateUser(ctx, u); err != nil {
		h.t.Fatal(err)
	}
	plain, _, err := h.st.CreateAPIToken(ctx, u.ID, "test")
	if err != nil {
		h.t.Fatal(err)
	}
	h.tok[email], h.user[email] = plain, u
	return u
}

func (h *harness) do(email, method, path string, body any) (int, map[string]any) {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Authorization", "Bearer "+h.tok[email])
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// pull runs a pull synchronously as the person.
func (h *harness) pull(email, app string) *store.Pull {
	h.t.Helper()
	h.apps.mu.Lock()
	h.apps.who = email
	h.apps.mu.Unlock()
	p, err := h.s.pull(context.Background(), h.person(email), app, "manual")
	if err != nil {
		h.t.Fatal(err)
	}
	return p
}

func (h *harness) view(email string) map[string]any {
	h.t.Helper()
	code, out := h.do(email, "GET", "/api/v1/views/car-costs", nil)
	if code != 200 {
		h.t.Fatalf("car costs: %d %v", code, out)
	}
	return out
}

func num(v any) int64 {
	f, _ := v.(float64)
	return int64(f)
}

func viewOf(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	if out["available"] != true {
		t.Fatalf("view not available: %v", out["blocked"])
	}
	return out["view"].(map[string]any)
}

// doList GETs a JSON array.
func (h *harness) doList(email, path string) ([]map[string]any, int) {
	h.t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("Authorization", "Bearer "+h.tok[email])
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	var out []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out, rec.Code
}
