// Package server wires the HTTP API, auth, the pulls and the embedded SPA.
package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/bcrypt"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-core/sdk/appkit"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/admin"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/config"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/notify"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/spend"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// Version is injected at build time.
var Version = "dev"

// Server holds dependencies.
type Server struct {
	cfg     *config.Config
	store   *store.Store
	lake    *lake.Lake
	lakeErr error
	// admin is the admins' separate store (box-wide numbers, admin.go)
	admin    *admin.Store
	adminErr string
	adminSt  adminState
	log      *slog.Logger
	webFS    fs.FS
	started  time.Time
	requests atomic.Int64
	errors   atomic.Int64
	pulled   atomic.Int64

	// the shared chassis (appkit in the Core SDK): sign-in, request auth
	rp   *appkit.RP
	auth *appkit.Auth[*store.User]

	core    *core.Client
	links   linker    // s.core, a fake in tests
	events  publisher // s.core, a fake in tests: events on the Core bus (day types for Flows)
	coreMu  sync.Mutex
	coreOK  bool
	coreErr string

	// background model rebuilds (rebuildSoon); Close waits for them
	bg sync.WaitGroup

	// one pull, clean-up or compaction at a time per person and app
	locksMu sync.Mutex
	locks   map[string]*sync.Mutex
	// files guards a person's snapshot folders of one app: readers (the
	// views) hold it shared while DuckDB reads; removing a folder holds it
	// alone, so a view never reads a folder that is being deleted.
	files map[string]*sync.RWMutex
	// btFlows caches the money_flow rows of old Money snapshots (for the
	// backtest), per person, by snapshot and what was hidden in it.
	btMu    sync.Mutex
	btFlows map[int64]map[string][]spend.Flow
	// pullSem lets one pull run at a time on the box: the nightly pulls are
	// spread out, and a manual pull waits its turn.
	pullSem chan struct{}
	// nbSem lets a few notebook cells run at a time on the box (each opens
	// an engine of its own, with its own memory limit).
	nbSem chan struct{}
	// epoch counts revocations per person and app; a pull that started
	// before a revocation may not publish (see publish).
	epochMu sync.Mutex
	epoch   map[string]int64
	// httpc fetches the exports.
	httpc *httpDoer
	// introspect asks Core about a token, aiIdentity maps it to the local
	// account (the AI tools; fakes in tests).
	introspect func(ctx context.Context, tok string) (*core.Introspection, error)
	aiIdentity func(ctx context.Context, in *core.Introspection) (*store.User, error)
	// now is the clock of the demo and the AI answers (pinned in tests, so
	// the demo's answers are fixed).
	now func() time.Time
}

// New creates a server.
func New(cfg *config.Config, st *store.Store, log *slog.Logger, webFS fs.FS) *Server {
	s := &Server{cfg: cfg, store: st, log: log, webFS: webFS, started: time.Now(),
		core:    core.New(cfg.CoreURL, core.Options{DB: st.DB, TokenFile: cfg.DataDir + "/core.token", UserAgent: cfg.UserAgent}),
		locks:   map[string]*sync.Mutex{},
		files:   map[string]*sync.RWMutex{},
		pullSem: make(chan struct{}, 1),
		nbSem:   make(chan struct{}, 2),
		epoch:   map[string]int64{},
		httpc:   newHTTPDoer(cfg.UserAgent)}
	s.links = s.core
	s.events = s.core
	s.introspect, s.aiIdentity, s.now = s.core.Introspect, s.aiIdentityDefault, time.Now
	s.lake, s.lakeErr = lake.Open(cfg.LakeDir)
	if s.lakeErr != nil {
		log.Error("lake", "err", s.lakeErr)
	}
	s.admin, s.adminErr = openAdmin(cfg, log)
	s.rp, s.auth = s.newRP(), s.newAuth()
	return s
}

// Close releases the DuckDB engine.
func (s *Server) Close() {
	s.bg.Wait()
	if s.lake != nil {
		_ = s.lake.Close()
	}
	if s.admin != nil {
		_ = s.admin.Close()
	}
}

func (s *Server) lock(uid int64, app string) *sync.Mutex {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	k := fmt.Sprintf("%d/%s", uid, app)
	if s.locks[k] == nil {
		s.locks[k] = &sync.Mutex{}
	}
	return s.locks[k]
}

func (s *Server) fileLock(uid int64, app string) *sync.RWMutex {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	k := fmt.Sprintf("%d/%s", uid, app)
	if s.files[k] == nil {
		s.files[k] = &sync.RWMutex{}
	}
	return s.files[k]
}

func (s *Server) epochOf(uid int64, app string) int64 {
	s.epochMu.Lock()
	defer s.epochMu.Unlock()
	return s.epoch[fmt.Sprintf("%d/%s", uid, app)]
}

func (s *Server) bumpEpoch(uid int64, app string) {
	s.epochMu.Lock()
	defer s.epochMu.Unlock()
	s.epoch[fmt.Sprintf("%d/%s", uid, app)]++
}

// Bootstrap seeds the first admin (if configured), runs the restore check,
// seeds demo data, then starts the background work.
func (s *Server) Bootstrap(ctx context.Context) error {
	if s.lakeErr != nil {
		return s.lakeErr
	}
	if err := s.core.Start(ctx); err != nil {
		return err
	}
	n, err := s.store.CountUsers(ctx)
	if err != nil {
		return err
	}
	if n == 0 && s.cfg.AuthMode == "local" && s.cfg.AdminEmail != "" && s.cfg.AdminPassword != "" {
		if len(s.cfg.AdminPassword) < 8 {
			return errors.New("ADMIN_PASSWORD must be at least 8 characters")
		}
		h, _ := bcrypt.GenerateFromPassword([]byte(s.cfg.AdminPassword), bcrypt.DefaultCost)
		u := &store.User{Email: s.cfg.AdminEmail, Name: s.cfg.AdminName, PasswordHash: string(h), Role: "admin"}
		if err := s.store.CreateUser(ctx, u); err != nil {
			return err
		}
		st, _ := s.store.GetSettings(ctx, 0)
		st.SetupComplete = true
		if err := s.store.SaveBoxSettings(ctx, st); err != nil {
			return err
		}
		s.log.Info("admin user created from environment", "email", u.Email)
	}
	_ = s.store.AbandonRunningPulls(ctx)
	gate := s.restoreCheck(ctx)
	if err := s.sweepOrphans(ctx); err != nil {
		s.log.Warn("lake sweep", "err", err)
	}
	_ = s.store.Beat(ctx)
	if owner := s.store.OwnerID(ctx); owner > 0 {
		if err := s.ownerReady(ctx, owner); err != nil {
			return err
		}
	}
	_ = s.store.PurgeSessions(ctx)
	go s.janitor(ctx)
	if gate {
		go s.runGate(context.WithoutCancel(ctx))
	}
	if s.core.Configured() {
		go s.coreLoop(ctx)
	}
	return nil
}

// restoreCheck decides whether this start found a data folder that came
// back from a backup: a RESTORED marker file, or a heartbeat older than
// RESTORE_GAP. Then every person's data is hidden until the gate has run.
func (s *Server) restoreCheck(ctx context.Context) bool {
	marker := filepath.Join(s.cfg.DataDir, "RESTORED")
	_, statErr := os.Stat(marker)
	why := ""
	if statErr == nil {
		why = "a RESTORED marker was found"
	} else if hb := s.store.Heartbeat(ctx); hb != "" {
		if t, err := time.Parse(time.RFC3339Nano, hb); err == nil && time.Since(t) > s.cfg.RestoreGap {
			why = fmt.Sprintf("the data folder was last running %s ago", time.Since(t).Round(time.Minute))
		}
	}
	if why == "" {
		return false
	}
	n, err := s.store.HideAll(ctx, "Checking with Pocket Core and pulling again after a restore")
	if err != nil {
		s.log.Error("restore gate", "err", err)
	}
	// AI consents come back from the backup as old as it is: one withdrawn
	// since would be back. AI stays off until each person switches it on again.
	if _, err := s.store.DB.ExecContext(ctx, `UPDATE ai_settings SET enabled = 0, updated_at = ?`, store.Now()); err != nil {
		s.log.Error("restore gate: ai off", "err", err)
	}
	// Shares with the admins come back as old as the backup too: one withdrawn
	// since would be back. Every share and the totals it sent are deleted;
	// a person shares again if they still want to.
	if _, err := s.store.DropAdminShares(ctx, 0); err != nil {
		s.log.Error("restore gate: admin shares", "err", err)
	}
	if s.admin != nil {
		if err := s.admin.DropCosts(ctx); err != nil {
			s.log.Error("restore gate: admin costs", "err", err)
		}
	}
	s.log.Warn("restore gate: data hidden until Pocket Core and a fresh pull confirm it", "why", why, "sources", n)
	_ = os.Remove(marker)
	return true
}

// ownerReady runs once the box owner (the first admin) exists: the notify
// target from the environment is the owner's, and demo data lands in the
// owner's account.
func (s *Server) ownerReady(ctx context.Context, owner int64) error {
	st, err := s.store.GetSettings(ctx, owner)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("seeded:%d:notify", owner)
	if _, _, done := s.store.CacheGet(ctx, key); !done && st.NotifyURL == "" && s.cfg.NotifyURL != "" {
		st.NotifyURL = s.cfg.NotifyURL
		if s.cfg.NotifyFormat != "" {
			st.NotifyFormat = s.cfg.NotifyFormat
		}
		if err := s.store.SaveUserSettings(ctx, owner, st); err != nil {
			return err
		}
		_ = s.store.CachePut(ctx, key, "1")
	}
	if s.cfg.DemoData {
		if err := s.seedDemo(ctx, owner); err != nil {
			return err
		}
	}
	return nil
}

// janitor: every minute the heartbeat and the nightly pulls that are due,
// every hour the compaction of deleted records out of old snapshots.
func (s *Server) janitor(ctx context.Context) {
	minute := time.NewTicker(time.Minute)
	hour := time.NewTicker(time.Hour)
	defer minute.Stop()
	defer hour.Stop()
	first := time.NewTimer(30 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-minute.C:
			_ = s.store.Beat(ctx)
			s.schedule(ctx)
			s.runOutputs(ctx)
		case <-first.C:
			s.compactAll(ctx)
			s.housekeeping(ctx)
			s.adminRound(ctx)
		case <-hour.C:
			s.compactAll(ctx)
			s.housekeeping(ctx)
			s.adminRound(ctx)
		}
	}
}

// notice stores a notice for the person and sends it on if they set a target.
func (s *Server) notice(ctx context.Context, uid int64, app, kind, text string) {
	if err := s.store.AddNotice(ctx, uid, app, kind, text); err != nil {
		s.log.Warn("notice", "err", err)
	}
	st, err := s.store.GetSettings(ctx, uid)
	if err != nil || st.NotifyURL == "" {
		return
	}
	go func() {
		c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := notify.New(st.NotifyURL, st.NotifyFormat).Send(c, notify.Message{Title: "Pocket Insights", Body: text, Priority: "warning"}); err != nil {
			s.log.Debug("notify", "err", err)
		}
	}()
}

// ---- Pocket Core ----

// coreLoop registers with Core on start (retrying until it answers) and
// re-registers every 30 minutes so version and last-seen stay fresh.
func (s *Server) coreLoop(ctx context.Context) {
	wait := 5 * time.Second
	for {
		err := s.registerWithCore(ctx)
		s.coreMu.Lock()
		s.coreOK, s.coreErr = err == nil, ""
		if err != nil {
			s.coreErr = err.Error()
		}
		s.coreMu.Unlock()
		if err != nil {
			s.log.Warn("pocket core: registration failed, retrying", "err", err, "in", wait.String())
		} else {
			wait = 30 * time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err != nil && wait < 5*time.Minute {
			wait *= 2
		}
	}
}

// manifest is what Insights tells Core about itself. It reads through the
// links it names in Uses; it writes only what the person approved: the
// weekly review (pocket:capture, Pocket Notes) and analyses kept in Pocket
// Tables (tables:publish). It publishes one event, insights.day_type, so the
// SDK offers events:read: Core hands a person's day types only to an app
// (Pocket Flows) whose events:read link to Insights that person switched on.
// Pocket AI reaches it through Core's AI tools only (ai.go).
func (s *Server) manifest() core.Manifest {
	m := core.Manifest{
		Slug: "insights", Name: "Pocket Insights",
		Description: "Reads your data from your other Pocket apps (only the ones you link), links records that belong together and shows views you can check against the originals. First view: what your car costs, from Garage and Money, counted once.",
		Icon:        "/favicon.svg", Version: s.version(),
		URL: s.cfg.CoreAppURL, PublicURL: s.cfg.BaseURL, HealthPath: "/healthz", EnvPrefix: "INSIGHTS",
		Uses:      linkUses(),
		Publishes: []string{topicDayType},
		Category:  "Insights",
	}
	if s.cfg.BaseURL != "" {
		m.OIDC = &core.OIDCRequest{RedirectURIs: []string{s.oidcCallbackURL()}}
	}
	return m
}

func (s *Server) version() string { return Version }

func (s *Server) registerWithCore(ctx context.Context) error {
	reg, err := s.core.Register(ctx, s.cfg.CoreRegistrationKey, s.manifest())
	if err != nil {
		return err
	}
	if reg.Token != "" {
		s.log.Info("pocket core: registered, app token stored", "core", s.cfg.CoreURL)
	} else {
		s.log.Debug("pocket core: re-registered", "core", s.cfg.CoreURL)
	}
	return nil
}

// coreStatus summarises the Pocket Core link for the About page.
func (s *Server) coreStatus() map[string]any {
	s.coreMu.Lock()
	defer s.coreMu.Unlock()
	return map[string]any{"configured": s.core.Configured(), "url": s.cfg.CoreURL, "registered": s.coreOK, "error": s.coreErr}
}
