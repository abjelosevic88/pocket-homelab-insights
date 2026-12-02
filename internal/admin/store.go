// Package admin is Insights' separate store for the box's own numbers (plan
// section 4b): outages, errors, alerts, backups, deployments and how much
// each app is used, read through the admin-only Core link scope
// homelab:admin-read. It lives in its own folder with its own DuckDB file,
// outside the lake, so no person's notebook can open it, and it is never
// joined with any person's data. The only personal numbers in it are the
// monthly totals of a Money category whose owner chose to share it (costs),
// deleted the moment they stop sharing or switch Money off.
package admin

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	duckdb "github.com/duckdb/duckdb-go/v2"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
)

// Store is the admin store: DATA_DIR/admin/admin.duckdb.
type Store struct {
	Dir string
	db  *sql.DB
}

// FileName is the DuckDB file inside Dir.
const FileName = "admin.duckdb"

// Open creates the folder and the database. The engine reads and writes only
// its own file: no external access, no extensions, configuration locked.
func Open(dir string) (*Store, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("admin folder: %w", err)
	}
	conn, err := duckdb.NewConnector(filepath.Join(abs, FileName), func(ex driver.ExecerContext) error {
		for _, q := range []string{
			"SET enable_external_access=false",
			"SET autoinstall_known_extensions=false",
			"SET autoload_known_extensions=false",
			"SET memory_limit='256MB'",
			"SET threads=1",
			"SET lock_configuration=true",
		} {
			if _, err := ex.ExecContext(context.Background(), q, nil); err != nil && !strings.Contains(err.Error(), "locked") {
				return fmt.Errorf("duckdb %s: %w", q, err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(conn)
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS pulls (source VARCHAR PRIMARY KEY, pulled_at VARCHAR, since VARCHAR, until_day VARCHAR, complete BOOLEAN, state VARCHAR, detail VARCHAR, days INTEGER, events INTEGER, metrics VARCHAR)`,
		`CREATE TABLE IF NOT EXISTS days (source VARCHAR, day VARCHAR, target VARCHAR, name VARCHAR, metric VARCHAR, value DOUBLE)`,
		`CREATE TABLE IF NOT EXISTS events (source VARCHAR, at_ts VARCHAR, target VARCHAR, name VARCHAR, kind VARCHAR, value DOUBLE, detail VARCHAR, url VARCHAR)`,
		`CREATE TABLE IF NOT EXISTS apps (slug VARCHAR PRIMARY KEY, name VARCHAR, version VARCHAR, url VARCHAR, public_url VARCHAR, status VARCHAR)`,
		`CREATE TABLE IF NOT EXISTS costs (share_id BIGINT, month VARCHAR, amount BIGINT, currency VARCHAR, label VARCHAR, records INTEGER)`,
	} {
		if _, err := db.Exec(q); err != nil {
			db.Close()
			return nil, fmt.Errorf("admin store: %w", err)
		}
	}
	return &Store{Dir: abs, db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Pull is the state of one source's last pull.
type Pull struct {
	Source   string            `json:"source"`
	PulledAt string            `json:"pulled_at"`
	Since    string            `json:"since"`
	Until    string            `json:"until"`
	Complete bool              `json:"complete"`
	State    string            `json:"state"` // complete | missing
	Detail   string            `json:"detail,omitempty"`
	Days     int               `json:"days"`
	Events   int               `json:"events"`
	Metrics  map[string]string `json:"metrics,omitempty"`
}

// ErrContract is a report Insights does not understand.
var ErrContract = errors.New("unknown contract")

// Ingest keeps a source's answer: within the window it covers, its rows
// replace what was kept; older rows stay (history beyond the source's own
// retention). An incomplete answer is not kept: the previous one stays.
func (s *Store) Ingest(ctx context.Context, source string, rep *core.HomelabReport, now time.Time) error {
	if rep == nil || rep.SchemaVersion != core.HomelabSchema || rep.App != source {
		return ErrContract
	}
	if !rep.Complete {
		return s.markMissing(ctx, source, "the answer was cut short; the previous one stays", now)
	}
	since := rep.Since
	if len(since) != 10 {
		return ErrContract
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM days WHERE source = ? AND day >= ?`, source, since); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE source = ? AND at_ts >= ?`, source, since); err != nil {
		return err
	}
	nd, ne := 0, 0
	for _, d := range rep.Days {
		if len(d.Day) != 10 || d.Day < since || d.Metric == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO days VALUES (?, ?, ?, ?, ?, ?)`, source, d.Day, clip(d.Target, 60), clip(d.Name, 120), clip(d.Metric, 60), d.Value); err != nil {
			return err
		}
		nd++
	}
	for _, e := range rep.Events {
		if len(e.At) < 10 || e.At[:10] < since {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO events VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, source, e.At, clip(e.Target, 60), clip(e.Name, 120), clip(e.Kind, 40), e.Value, clip(e.Detail, 120), safeURL(e.URL)); err != nil {
			return err
		}
		ne++
	}
	if source == "core" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM apps`); err != nil {
			return err
		}
		for _, a := range rep.Apps {
			if a.Slug == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO apps VALUES (?, ?, ?, ?, ?, ?)`, clip(a.Slug, 60), clip(a.Name, 120), clip(a.Version, 60), safeURL(a.URL), safeURL(a.PublicURL), clip(a.Status, 20)); err != nil {
				return err
			}
		}
	}
	metrics := []string{}
	for k, v := range rep.Metrics {
		metrics = append(metrics, clip(k, 60)+"="+strings.ReplaceAll(clip(v, 120), "\n", " "))
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO pulls VALUES (?, ?, ?, ?, true, 'complete', '', ?, ?, ?)`,
		source, now.UTC().Format(time.RFC3339), since, rep.Until, nd, ne, strings.Join(metrics, "\n")); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) markMissing(ctx context.Context, source, detail string, now time.Time) error {
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pulls WHERE source = ?`, source).Scan(&n)
	if n == 0 {
		_, err := s.db.ExecContext(ctx, `INSERT INTO pulls VALUES (?, ?, '', '', false, 'missing', ?, 0, 0, '')`, source, now.UTC().Format(time.RFC3339), detail)
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE pulls SET state = 'missing', detail = ?, complete = false WHERE source = ?`, detail, source)
	return err
}

// Failed notes a pull that did not work; what was kept stays.
func (s *Store) Failed(ctx context.Context, source, detail string, now time.Time) error {
	return s.markMissing(ctx, source, detail, now)
}

// Forget deletes everything kept from a source (its link is off for every admin).
func (s *Store) Forget(ctx context.Context, source string) error {
	for _, q := range []string{`DELETE FROM days WHERE source = ?`, `DELETE FROM events WHERE source = ?`, `DELETE FROM pulls WHERE source = ?`} {
		if _, err := s.db.ExecContext(ctx, q, source); err != nil {
			return err
		}
	}
	if source == "core" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM apps`)
		return err
	}
	return nil
}

// Holds reports whether anything is kept from a source.
func (s *Store) Holds(ctx context.Context, source string) bool {
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM days WHERE source = ?) + (SELECT COUNT(*) FROM events WHERE source = ?)`, source, source).Scan(&n)
	return n > 0
}

// Pulls lists the last pull of every source.
func (s *Store) Pulls(ctx context.Context) (map[string]Pull, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source, pulled_at, since, until_day, complete, state, detail, days, events, metrics FROM pulls`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Pull{}
	for rows.Next() {
		var p Pull
		var metrics string
		if err := rows.Scan(&p.Source, &p.PulledAt, &p.Since, &p.Until, &p.Complete, &p.State, &p.Detail, &p.Days, &p.Events, &metrics); err != nil {
			return nil, err
		}
		p.Metrics = map[string]string{}
		for _, l := range strings.Split(metrics, "\n") {
			if k, v, ok := strings.Cut(l, "="); ok {
				p.Metrics[k] = v
			}
		}
		out[p.Source] = p
	}
	return out, rows.Err()
}

// Cost is one month of a shared Money category.
type Cost struct {
	ShareID  int64  `json:"share_id"`
	Month    string `json:"month"`
	Amount   int64  `json:"amount"` // minor units, positive = spent
	Currency string `json:"currency"`
	Label    string `json:"label"`
	Records  int    `json:"records"`
}

// SetCosts replaces one share's monthly totals.
func (s *Store) SetCosts(ctx context.Context, shareID int64, rows []Cost) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM costs WHERE share_id = ?`, shareID); err != nil {
		return err
	}
	for _, c := range rows {
		if _, err := tx.ExecContext(ctx, `INSERT INTO costs VALUES (?, ?, ?, ?, ?, ?)`, shareID, c.Month, c.Amount, c.Currency, clip(c.Label, 120), c.Records); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DropCosts deletes the totals of the shares listed (all shares when none: a restore).
func (s *Store) DropCosts(ctx context.Context, shareIDs ...int64) error {
	if len(shareIDs) == 0 {
		_, err := s.db.ExecContext(ctx, `DELETE FROM costs`)
		return err
	}
	for _, id := range shareIDs {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM costs WHERE share_id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

// Costs lists every shared month.
func (s *Store) Costs(ctx context.Context) ([]Cost, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT share_id, month, amount, currency, label, records FROM costs ORDER BY month, share_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Cost{}
	for rows.Next() {
		var c Cost
		if err := rows.Scan(&c.ShareID, &c.Month, &c.Amount, &c.Currency, &c.Label, &c.Records); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Row is a kept day row; Event a kept event; App a registered app.
type (
	Row struct {
		Source, Day, Target, Name, Metric string
		Value                             float64
	}
	Event struct {
		Source string  `json:"source"`
		At     string  `json:"at"`
		Target string  `json:"target"`
		Name   string  `json:"name"`
		Kind   string  `json:"kind"`
		Value  float64 `json:"value"`
		Detail string  `json:"detail"`
		URL    string  `json:"url,omitempty"`
	}
	App struct {
		Slug      string `json:"slug"`
		Name      string `json:"name"`
		Version   string `json:"version"`
		URL       string `json:"-"`
		PublicURL string `json:"public_url"`
		Status    string `json:"status"`
	}
)

// Data is everything kept from the sources allowed, from a day on.
type Data struct {
	Rows   []Row
	Events []Event
	Apps   []App
}

// Load reads the kept rows of the sources listed, from a day on.
func (s *Store) Load(ctx context.Context, sources []string, from string) (*Data, error) {
	d := &Data{}
	if len(sources) == 0 {
		return d, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT source, day, target, name, metric, value FROM days WHERE list_contains(?::VARCHAR[], source) AND day >= ? ORDER BY day`, sources, from)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.Source, &r.Day, &r.Target, &r.Name, &r.Metric, &r.Value); err != nil {
			rows.Close()
			return nil, err
		}
		d.Rows = append(d.Rows, r)
	}
	rows.Close()
	ev, err := s.db.QueryContext(ctx, `SELECT source, at_ts, target, name, kind, value, detail, url FROM events WHERE list_contains(?::VARCHAR[], source) AND at_ts >= ? ORDER BY at_ts`, sources, from)
	if err != nil {
		return nil, err
	}
	for ev.Next() {
		var e Event
		if err := ev.Scan(&e.Source, &e.At, &e.Target, &e.Name, &e.Kind, &e.Value, &e.Detail, &e.URL); err != nil {
			ev.Close()
			return nil, err
		}
		d.Events = append(d.Events, e)
	}
	ev.Close()
	for _, src := range sources {
		if src != "core" {
			continue
		}
		ap, err := s.db.QueryContext(ctx, `SELECT slug, name, version, url, public_url, status FROM apps ORDER BY slug`)
		if err != nil {
			return nil, err
		}
		for ap.Next() {
			var a App
			if err := ap.Scan(&a.Slug, &a.Name, &a.Version, &a.URL, &a.PublicURL, &a.Status); err != nil {
				ap.Close()
				return nil, err
			}
			d.Apps = append(d.Apps, a)
		}
		ap.Close()
	}
	return d, nil
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = s[:n]
	}
	return s
}

// safeURL keeps only http(s) addresses.
func safeURL(u string) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		return clip(u, 500)
	}
	return ""
}
