// Package lake keeps the pulled records as Parquet snapshots and reads them
// back through DuckDB (built in; this is why Insights is built with cgo).
//
// Layout: <root>/<user id>/<app>/p<pull id>/{costs,transactions,categories}.parquet
// plus meta.json. A snapshot is written into a ".staging-p<pull>" folder and
// renamed into place only when the pull's checks have passed; the SQLite
// snapshot row that points at it is committed after the rename, so a crash
// leaves at most an orphan folder, which the janitor removes.
//
// DuckDB runs in memory, may touch files only under the lake root
// (allowed_directories + enable_external_access=false), never installs or
// loads extensions, and its configuration is locked after start.
package lake

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	duckdb "github.com/duckdb/duckdb-go/v2"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
)

// Lake is the Parquet store under one root folder.
type Lake struct {
	Root string
	db   *sql.DB
}

// Open creates the root and the locked DuckDB engine.
func Open(root string) (*Lake, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("lake folder: %w", err)
	}
	quoted := strings.ReplaceAll(abs, "'", "''")
	conn, err := duckdb.NewConnector("", func(ex driver.ExecerContext) error {
		for _, q := range []string{
			"SET allowed_directories=['" + quoted + "']",
			"SET enable_external_access=false",
			"SET autoinstall_known_extensions=false",
			"SET autoload_known_extensions=false",
			"SET memory_limit='512MB'",
			"SET threads=2",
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
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("duckdb: %w", err)
	}
	return &Lake{Root: abs, db: db}, nil
}

// Close closes the engine.
func (l *Lake) Close() error { return l.db.Close() }

// Version is DuckDB's version (About page, CI smoke test).
func (l *Lake) Version(ctx context.Context) string {
	var v string
	_ = l.db.QueryRowContext(ctx, `SELECT version()`).Scan(&v)
	return v
}

// Meta is the small JSON next to the Parquet files.
type Meta struct {
	App          string `json:"app"`
	Schema       string `json:"schema"`
	AppVersion   string `json:"app_version"`
	ExportedAt   string `json:"exported_at"`
	HomeCurrency string `json:"home_currency"`
	Records      int    `json:"records"`
	DateMin      string `json:"date_min"`
	DateMax      string `json:"date_max"`
	// PublicURL is where the app's pages open for this person (record links).
	PublicURL string `json:"public_url"`
	// Tables are the snapshot's record tables (inventory, tombstones,
	// compaction) and Dated those counted in the coverage calendar. Empty in
	// the first-proof snapshots (Garage: costs, Money: transactions).
	Tables []string `json:"tables,omitempty"`
	Dated  []string `json:"dated,omitempty"`
	// Files are every Parquet file of the snapshot, by table name.
	Files []string `json:"files,omitempty"`
}

// Dir is a snapshot folder relative to the root.
func Dir(uid int64, app string, pullID int64) string {
	return filepath.Join(fmt.Sprint(uid), app, fmt.Sprintf("p%d", pullID))
}

func (l *Lake) abs(rel string) (string, error) {
	p := filepath.Join(l.Root, rel)
	if !strings.HasPrefix(p, l.Root+string(os.PathSeparator)) {
		return "", errors.New("lake: path outside the root")
	}
	return p, nil
}

var (
	costCols = intake.Schemas["garage_costs"].DuckColumns()
	txCols   = intake.Schemas["money_transactions"].DuckColumns()
	catCols  = intake.Schemas["money_categories"].DuckColumns()
)

// Stage writes a batch into a staging folder and returns it (relative). The
// caller promotes it with Promote once the grant is checked, or drops it.
func (l *Lake) Stage(ctx context.Context, uid int64, pullID int64, b *intake.Batch, publicURL string) (string, error) {
	final := Dir(uid, b.App, pullID)
	stage := filepath.Join(filepath.Dir(final), ".staging-"+filepath.Base(final))
	dir, err := l.abs(stage)
	if err != nil {
		return "", err
	}
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	write := func(name, cols string, rows func(enc *json.Encoder) error) error {
		nd := filepath.Join(dir, name+".ndjson")
		f, err := os.Create(nd)
		if err != nil {
			return err
		}
		bw := bufio.NewWriter(f)
		if err := rows(json.NewEncoder(bw)); err != nil {
			f.Close()
			return err
		}
		if err := bw.Flush(); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		defer os.Remove(nd)
		out := filepath.Join(dir, name+".parquet")
		_, err = l.db.ExecContext(ctx, fmt.Sprintf(`COPY (SELECT * FROM read_json(%s, format='newline_delimited', columns=%s)) TO %s (FORMAT parquet, COMPRESSION zstd)`, lit(nd), cols, lit(out)))
		return err
	}
	switch b.App {
	case "garage":
		if err := write("costs", costCols, func(enc *json.Encoder) error {
			for i := range b.Costs {
				if err := enc.Encode(&b.Costs[i]); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return "", err
		}
	case "money":
		if err := write("transactions", txCols, func(enc *json.Encoder) error {
			for i := range b.Txs {
				if err := enc.Encode(&b.Txs[i]); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return "", err
		}
		if err := write("categories", catCols, func(enc *json.Encoder) error {
			for i := range b.Categories {
				if err := enc.Encode(&b.Categories[i]); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return "", err
		}
	default:
		if len(b.Extra) == 0 {
			return "", fmt.Errorf("lake: no layout for %s", b.App)
		}
		for _, t := range b.Extra {
			rows := t.Rows
			if err := write(t.Schema.Name, t.Schema.DuckColumns(), func(enc *json.Encoder) error {
				for i := range rows {
					if err := enc.Encode(rows[i]); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return "", err
			}
		}
	}
	meta := Meta{App: b.App, Schema: b.Schema, AppVersion: b.AppVersion, ExportedAt: b.ExportedAt, HomeCurrency: b.HomeCurrency,
		Records: b.Records, DateMin: b.DateMin, DateMax: b.DateMax, PublicURL: publicURL}
	meta.Tables, meta.Dated = b.RecordTables()
	for _, sc := range intake.SchemasOf(b.App) {
		meta.Files = append(meta.Files, sc.Name)
	}
	mb, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), mb, 0o640); err != nil {
		return "", err
	}
	return stage, nil
}

// Promote renames a staging folder into its final place.
func (l *Lake) Promote(stage string) (string, error) {
	src, err := l.abs(stage)
	if err != nil {
		return "", err
	}
	finalRel := filepath.Join(filepath.Dir(stage), strings.TrimPrefix(filepath.Base(stage), ".staging-"))
	dst, err := l.abs(finalRel)
	if err != nil {
		return "", err
	}
	_ = os.RemoveAll(dst)
	if err := os.Rename(src, dst); err != nil {
		return "", err
	}
	return finalRel, nil
}

// Remove deletes a snapshot (or staging) folder.
func (l *Lake) Remove(rel string) error {
	p, err := l.abs(rel)
	if err != nil {
		return err
	}
	return os.RemoveAll(p)
}

// RemovePerson deletes a person's whole lake folder (or one app's).
func (l *Lake) RemovePerson(uid int64, app string) error {
	rel := fmt.Sprint(uid)
	if app != "" {
		rel = filepath.Join(rel, app)
	}
	return l.Remove(rel)
}

// Folders lists every snapshot and staging folder on disk, relative.
func (l *Lake) Folders() ([]string, error) {
	var out []string
	users, err := os.ReadDir(l.Root)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		if !u.IsDir() {
			continue
		}
		apps, _ := os.ReadDir(filepath.Join(l.Root, u.Name()))
		for _, a := range apps {
			if !a.IsDir() {
				continue
			}
			snaps, _ := os.ReadDir(filepath.Join(l.Root, u.Name(), a.Name()))
			for _, s := range snaps {
				if s.IsDir() {
					out = append(out, filepath.Join(u.Name(), a.Name(), s.Name()))
				}
			}
		}
	}
	return out, nil
}

// ReadMeta reads a snapshot's meta.json.
func (l *Lake) ReadMeta(rel string) (Meta, error) {
	var m Meta
	p, err := l.abs(rel)
	if err != nil {
		return m, err
	}
	b, err := os.ReadFile(filepath.Join(p, "meta.json"))
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

func tableFor(app string) string {
	if app == "garage" {
		return "costs"
	}
	return "transactions"
}

// recordTables are a snapshot's record tables (from its meta; the
// first-proof snapshots have one).
func (l *Lake) recordTables(rel, app string) []string {
	if m, err := l.ReadMeta(rel); err == nil && len(m.Tables) > 0 {
		return m.Tables
	}
	return []string{tableFor(app)}
}

func (l *Lake) datedTables(rel, app string) []string {
	if m, err := l.ReadMeta(rel); err == nil && len(m.Tables) > 0 {
		return m.Dated
	}
	return []string{tableFor(app)}
}

// File is the absolute path of one table of a snapshot ("" when the
// snapshot has no such file).
func (l *Lake) File(rel, table string) string {
	p, err := l.abs(rel)
	if err != nil {
		return ""
	}
	f := filepath.Join(p, table+".parquet")
	if _, err := os.Stat(f); err != nil {
		return ""
	}
	return f
}

// IDs reads the record ids of a snapshot.
func (l *Lake) IDs(ctx context.Context, rel, app string) ([]string, error) {
	p, err := l.abs(rel)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range l.recordTables(rel, app) {
		rows, err := l.db.QueryContext(ctx, `SELECT record_id FROM read_parquet(`+lit(filepath.Join(p, t+".parquet"))+`)`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Costs reads Garage cost rows from a snapshot, without the tombstoned ids.
func (l *Lake) Costs(ctx context.Context, rel string, hide []string) ([]intake.Cost, error) {
	p, err := l.abs(rel)
	if err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT app, record_id, date, path, kind, vehicle_id, vehicle, title, amount, currency, money_tx_id, updated_at
		FROM read_parquet(`+lit(filepath.Join(p, "costs.parquet"))+`) WHERE NOT list_contains(?::VARCHAR[], record_id) ORDER BY date, record_id`, nonNil(hide))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []intake.Cost{}
	for rows.Next() {
		var c intake.Cost
		var vid, tx sql.NullInt64
		var app, rid, date, path, kind, veh, title, cur, upd sql.NullString
		var amt sql.NullInt64
		if err := rows.Scan(&app, &rid, &date, &path, &kind, &vid, &veh, &title, &amt, &cur, &tx, &upd); err != nil {
			return nil, err
		}
		c = intake.Cost{App: app.String, RecordID: rid.String, Date: date.String, Path: path.String, Kind: kind.String, VehicleID: vid.Int64,
			Vehicle: veh.String, Title: title.String, Amount: amt.Int64, Currency: cur.String, MoneyTxID: tx.Int64, UpdatedAt: upd.String}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Txs reads Money transactions from a snapshot, without the tombstoned ids.
func (l *Lake) Txs(ctx context.Context, rel string, hide []string) ([]intake.Tx, error) {
	p, err := l.abs(rel)
	if err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT app, record_id, date, path, kind, amount, currency, amount_home, category_id, category, payee, description, source, external_id, updated_at
		FROM read_parquet(`+lit(filepath.Join(p, "transactions.parquet"))+`) WHERE NOT list_contains(?::VARCHAR[], record_id) ORDER BY date, record_id`, nonNil(hide))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []intake.Tx{}
	for rows.Next() {
		var app, rid, date, path, kind, cur, cat, payee, desc, src, ext, upd sql.NullString
		var amt, home, cid sql.NullInt64
		if err := rows.Scan(&app, &rid, &date, &path, &kind, &amt, &cur, &home, &cid, &cat, &payee, &desc, &src, &ext, &upd); err != nil {
			return nil, err
		}
		out = append(out, intake.Tx{App: app.String, RecordID: rid.String, Date: date.String, Path: path.String, Kind: kind.String, Amount: amt.Int64,
			Currency: cur.String, AmountHome: home.Int64, CategoryID: cid.Int64, Category: cat.String, Payee: payee.String, Description: desc.String,
			Source: src.String, ExternalID: ext.String, UpdatedAt: upd.String})
	}
	return out, rows.Err()
}

// Categories reads Money's categories from a snapshot.
func (l *Lake) Categories(ctx context.Context, rel string) ([]intake.Category, error) {
	p, err := l.abs(rel)
	if err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT id, parent_id, name, kind FROM read_parquet(`+lit(filepath.Join(p, "categories.parquet"))+`) ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []intake.Category{}
	for rows.Next() {
		var c intake.Category
		var pid sql.NullInt64
		var name, kind sql.NullString
		if err := rows.Scan(&c.ID, &pid, &name, &kind); err != nil {
			return nil, err
		}
		c.ParentID, c.Name, c.Kind = pid.Int64, name.String, kind.String
		out = append(out, c)
	}
	return out, rows.Err()
}

// DayCounts counts a snapshot's records per date (the coverage calendar),
// without the tombstoned ids, between from and to.
func (l *Lake) DayCounts(ctx context.Context, rel, app string, hide []string, from, to string) (map[string]int, error) {
	p, err := l.abs(rel)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, t := range l.datedTables(rel, app) {
		rows, err := l.db.QueryContext(ctx, `SELECT date, count(*) FROM read_parquet(`+lit(filepath.Join(p, t+".parquet"))+`)
		WHERE NOT list_contains(?::VARCHAR[], record_id) AND date >= ? AND date <= ? GROUP BY date`, nonNil(hide), from, to)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var d string
			var n int
			if err := rows.Scan(&d, &n); err != nil {
				rows.Close()
				return nil, err
			}
			out[d] += n
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Compact rewrites a snapshot's Parquet files without the given ids, so a
// deleted record is physically gone from old snapshots too. It reports how
// many rows it removed.
func (l *Lake) Compact(ctx context.Context, rel, app string, drop []string) (int, error) {
	if len(drop) == 0 {
		return 0, nil
	}
	p, err := l.abs(rel)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, t := range l.recordTables(rel, app) {
		file := filepath.Join(p, t+".parquet")
		var n int
		if err := l.db.QueryRowContext(ctx, `SELECT count(*) FROM read_parquet(`+lit(file)+`) WHERE list_contains(?::VARCHAR[], record_id)`, drop).Scan(&n); err != nil {
			return total, err
		}
		if n == 0 {
			continue
		}
		tmp := file + ".compact"
		if _, err := l.db.ExecContext(ctx, `COPY (SELECT * FROM read_parquet(`+lit(file)+`) WHERE NOT list_contains(?::VARCHAR[], record_id)) TO `+lit(tmp)+` (FORMAT parquet, COMPRESSION zstd)`, drop); err != nil {
			_ = os.Remove(tmp)
			return total, err
		}
		if err := os.Rename(tmp, file); err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// Size is the bytes a person's lake folder takes.
func (l *Lake) Size(uid int64) int64 { return l.dirSize(filepath.Join(l.Root, fmt.Sprint(uid))) }

// SizeOf is the bytes one folder (relative) takes.
func (l *Lake) SizeOf(rel string) int64 {
	p, err := l.abs(rel)
	if err != nil {
		return 0
	}
	return l.dirSize(p)
}

// SizeByApp is the bytes a person's lake folder takes per app (the
// derived results of the models under "_models").
func (l *Lake) SizeByApp(uid int64) map[string]int64 {
	out := map[string]int64{}
	entries, _ := os.ReadDir(filepath.Join(l.Root, fmt.Sprint(uid)))
	for _, e := range entries {
		if e.IsDir() {
			out[e.Name()] = l.dirSize(filepath.Join(l.Root, fmt.Sprint(uid), e.Name()))
		}
	}
	return out
}

func (l *Lake) dirSize(root string) int64 {
	var n int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// ---- derived results (the built-in models) ----

// ModelsApp is the folder name of a person's derived results.
const ModelsApp = "_models"

// ModelDir is one model run's folder, relative.
func ModelDir(uid, runID int64) string {
	return filepath.Join(fmt.Sprint(uid), ModelsApp, fmt.Sprintf("r%d", runID))
}

// Abs is the absolute path of a folder inside the lake.
func (l *Lake) Abs(rel string) (string, error) { return l.abs(rel) }

// Conn is one DuckDB connection (temp tables live as long as it does).
func (l *Lake) Conn(ctx context.Context) (*sql.Conn, error) { return l.db.Conn(ctx) }

// DB is the locked engine, for reads of derived Parquet files.
func (l *Lake) DB() *sql.DB { return l.db }

// Lit quotes a string for DuckDB SQL.
func Lit(s string) string { return lit(s) }

func lit(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
