// Package config loads runtime configuration from environment variables.
//
// Every option has a sensible default so that `docker run` with a single
// volume works out of the box. See docs/configuration.md for the full list.
package config

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime settings.
type Config struct {
	Host           string
	Port           int
	BaseURL        string
	DataDir        string
	DBPath         string
	LakeDir        string // per person Parquet snapshots (derived from the pulls)
	AdminDir       string // the admins' separate store (box-wide numbers, plan 4b); never inside LakeDir
	LogLevel       string
	LogFormat      string // text | json
	TrustProxy     bool
	MetricsEnabled bool

	// MaxBodyBytes caps a JSON request (an export being imported).
	MaxBodyBytes int64

	AuthMode             string // local | proxy | none
	AuthProxyHeader      string
	AuthProxyEmailHeader string
	SessionTTL           time.Duration
	SecureCookies        bool
	AdminEmail           string
	AdminPassword        string
	AdminName            string

	// Sign in with an OpenID Connect provider. On a box with Pocket Core none
	// of these are needed: the app uses the client Core issues on registration.
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	OIDCName         string // button label
	OIDCAutoCreate   bool   // unknown emails get a member account

	// The owner's notification target, copied once into the owner's own
	// settings; the value saved under Settings wins.
	NotifyURL    string
	NotifyFormat string // apprise | ntfy | json

	// Intake: how big one app's export may be (bytes, compressed or not)
	// before the pull is stopped and marked "cut short".
	PullMaxBytes int64
	// ChangeFeed: read an app's "only what changed" feed when it has one
	// (Pocket SDK change feed); a full listing at least every FeedFullDays.
	ChangeFeed   bool
	FeedFullDays int

	// Notebooks: each cell's time limit, memory limit and the rows sent back.
	NotebookTimeout time.Duration
	NotebookMemory  string
	NotebookRows    int
	// Python cells (plan stage 8) run in the browser with Pyodide, loaded
	// from PythonURL ("off" switches Python cells off); PythonTimeout stops
	// a cell that runs too long.
	PythonURL     string
	PythonTimeout time.Duration
	// The nightly pulls are spread over this window (local time, hours).
	PullWindowStart int
	PullWindowHours int
	// A gap this long between the last heartbeat in the database and now
	// means the data folder may have come back from a backup: every
	// person's data stays hidden until Core and a fresh pull say what is
	// still allowed and still exists (the restore gate).
	RestoreGap time.Duration

	// History: the latest snapshot of each day is kept for RetainDays, then
	// the latest of each month for RetainMonths (0 = every month); the
	// current snapshot is always kept. Change lists stay ChangeDays.
	RetainDays   int
	RetainMonths int
	ChangeDays   int
	// DiskCap is each person's lake budget (snapshots and derived results).
	// Near it the person is told which apps use the most; past it old
	// snapshots are thinned and, if that is not enough, a pull is not kept.
	DiskCap int64

	// Outbound lookups identify as this.
	UserAgent string

	// Pocket Core: when CORE_URL is set the app registers itself on start,
	// publishes events and accepts the tokens Core hands to paired phones.
	CoreURL             string
	CoreRegistrationKey string
	CoreAppURL          string // how Core reaches this app; defaults to BASE_URL

	DemoData bool
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func envBool(key string, def bool) bool {
	switch strings.ToLower(env(key, "")) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

func envInt(key string, def int) int {
	if v := env(key, ""); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envInt64(key string, def int64) int64 {
	if v := env(key, ""); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	if v := env(key, ""); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

// Load reads configuration from the environment.
func Load() (*Config, error) {
	dataDir := env("DATA_DIR", "./data")
	c := &Config{
		Host:           env("HOST", "0.0.0.0"),
		Port:           envInt("PORT", 8080),
		BaseURL:        strings.TrimRight(env("BASE_URL", ""), "/"),
		DataDir:        dataDir,
		DBPath:         env("DB_PATH", dataDir+"/pocket-insights.db"),
		LakeDir:        env("LAKE_DIR", dataDir+"/lake"),
		AdminDir:       env("ADMIN_DIR", dataDir+"/admin"),
		LogLevel:       strings.ToLower(env("LOG_LEVEL", "info")),
		LogFormat:      strings.ToLower(env("LOG_FORMAT", "text")),
		TrustProxy:     envBool("TRUST_PROXY", true),
		MetricsEnabled: envBool("METRICS_ENABLED", true),

		MaxBodyBytes: envInt64("MAX_BODY_BYTES", 64<<20),

		AuthMode:             strings.ToLower(env("AUTH_MODE", "local")),
		AuthProxyHeader:      env("AUTH_PROXY_HEADER", "Remote-User"),
		AuthProxyEmailHeader: env("AUTH_PROXY_EMAIL_HEADER", "Remote-Email"),
		SessionTTL:           envDuration("SESSION_TTL", 720*time.Hour),
		SecureCookies:        envBool("SECURE_COOKIES", false),
		AdminEmail:           strings.ToLower(env("ADMIN_EMAIL", "")),
		AdminPassword:        env("ADMIN_PASSWORD", ""),
		AdminName:            env("ADMIN_NAME", "Admin"),
		OIDCIssuer:           strings.TrimRight(env("OIDC_ISSUER", ""), "/"),
		OIDCClientID:         env("OIDC_CLIENT_ID", ""),
		OIDCClientSecret:     env("OIDC_CLIENT_SECRET", ""),
		OIDCName:             env("OIDC_NAME", "single sign-on"),
		OIDCAutoCreate:       envBool("OIDC_AUTO_CREATE", true),

		NotifyURL:    env("NOTIFY_URL", ""),
		NotifyFormat: strings.ToLower(env("NOTIFY_FORMAT", "")),

		PullMaxBytes:    envInt64("PULL_MAX_BYTES", 256<<20),
		ChangeFeed:      envBool("CHANGE_FEED", true),
		FeedFullDays:    envInt("FEED_FULL_DAYS", 7),
		PullWindowStart: envInt("PULL_WINDOW_START", 1),
		PullWindowHours: envInt("PULL_WINDOW_HOURS", 4),
		RestoreGap:      envDuration("RESTORE_GAP", 15*time.Minute),
		RetainDays:      envInt("RETAIN_DAILY_DAYS", 30),
		RetainMonths:    envInt("RETAIN_MONTHS", 24),
		ChangeDays:      envInt("CHANGE_LIST_DAYS", 400),
		DiskCap:         envInt64("DISK_CAP_BYTES", 1<<30),

		UserAgent: env("USER_AGENT", "PocketInsights/1.0 (+https://github.com/abjelosevic88/pocket-homelab-insights)"),

		CoreURL:             strings.TrimRight(env("CORE_URL", ""), "/"),
		CoreRegistrationKey: env("CORE_REGISTRATION_KEY", ""),
		CoreAppURL:          strings.TrimRight(env("CORE_APP_URL", ""), "/"),

		DemoData: envBool("DEMO_DATA", false),

		NotebookTimeout: envDuration("NOTEBOOK_TIMEOUT", 20*time.Second),
		NotebookMemory:  strings.ToUpper(env("NOTEBOOK_MEMORY", "256MB")),
		NotebookRows:    envInt("NOTEBOOK_MAX_ROWS", 1000),
		PythonURL:       env("PYODIDE_URL", "https://cdn.jsdelivr.net/pyodide/v314.0.8/full/"),
		PythonTimeout:   envDuration("PYTHON_TIMEOUT", 60*time.Second),
	}
	if c.CoreAppURL == "" {
		c.CoreAppURL = c.BaseURL
	}
	switch c.AuthMode {
	case "local", "proxy", "none":
	default:
		return nil, fmt.Errorf("AUTH_MODE must be one of local, proxy, none (got %q)", c.AuthMode)
	}
	if c.PullWindowHours < 1 || c.PullWindowHours > 24 || c.PullWindowStart < 0 || c.PullWindowStart > 23 {
		return nil, fmt.Errorf("PULL_WINDOW_START must be 0-23 and PULL_WINDOW_HOURS 1-24")
	}
	if c.RetainDays < 1 || c.RetainMonths < 0 || c.ChangeDays < 7 {
		return nil, fmt.Errorf("RETAIN_DAILY_DAYS must be at least 1, RETAIN_MONTHS 0 or more, CHANGE_LIST_DAYS at least 7")
	}
	if c.DiskCap < 16<<20 {
		return nil, fmt.Errorf("DISK_CAP_BYTES must be at least 16 MiB")
	}
	if c.NotebookTimeout < time.Second || c.NotebookTimeout > 10*time.Minute || c.NotebookRows < 10 || c.NotebookRows > 100000 || !notebookMem.MatchString(c.NotebookMemory) {
		return nil, fmt.Errorf("NOTEBOOK_TIMEOUT must be 1s-10m, NOTEBOOK_MAX_ROWS 10-100000 and NOTEBOOK_MEMORY like 256MB")
	}
	if c.PythonURL != "off" {
		u, err := url.Parse(c.PythonURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || !strings.HasSuffix(u.Path, "/") {
			return nil, fmt.Errorf("PYODIDE_URL must be an http(s) folder URL ending in / (or off)")
		}
	}
	if c.PythonTimeout < 5*time.Second || c.PythonTimeout > 10*time.Minute {
		return nil, fmt.Errorf("PYTHON_TIMEOUT must be 5s-10m")
	}
	if c.FeedFullDays < 1 || c.FeedFullDays > 90 {
		return nil, fmt.Errorf("FEED_FULL_DAYS must be 1-90")
	}
	if c.PullMaxBytes < 1<<20 {
		return nil, fmt.Errorf("PULL_MAX_BYTES must be at least 1 MiB")
	}
	if c.Port <= 0 || c.Port > 65535 {
		return nil, fmt.Errorf("PORT out of range: %d", c.Port)
	}
	if c.OIDCIssuer != "" && (c.OIDCClientID == "" || c.BaseURL == "") {
		return nil, fmt.Errorf("OIDC_ISSUER needs OIDC_CLIENT_ID and BASE_URL (the callback is BASE_URL/api/v1/auth/oidc/callback)")
	}
	return c, nil
}

var notebookMem = regexp.MustCompile(`^\d+(KB|MB|GB)$`)

// Addr returns host:port.
func (c *Config) Addr() string { return fmt.Sprintf("%s:%d", c.Host, c.Port) }
