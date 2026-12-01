// Package notebook runs a person's notebook SQL on the server, in a sandbox
// of its own.
//
// Every model run writes one DuckDB file for its person (Build): the clean
// source tables of the apps readable at that moment, without their
// tombstoned records, and the joined and output tables of the steps that
// passed their checks. It lives in the run's folder, so it goes wherever the
// run goes: a link switched off, a deletion or a correction builds a new run
// and deletes the old one with its file.
//
// A query opens that file read-only in a DuckDB engine of its own (Open):
//
//   - external access off (no files, no URLs, no ATTACH, no COPY), no
//     extensions installed or loaded, no spilling to disk;
//   - the configuration locked after start, so a query cannot switch any of
//     that back;
//   - a memory limit, one thread, a time limit (the caller's context) and a
//     cap on the rows sent back;
//   - one SELECT statement at a time (anything else is refused before it
//     runs).
//
// The engine never sees another person's file, the lake folder or the admin
// store. Insights' own engine (package lake) never runs notebook SQL.
//
// A result carries the privacy tier of the tables it reads (Parse): DuckDB's
// own parser names every table a statement reads; a table function
// (query_table, query, duckdb_tables…) could read any table by a name in a
// string, so a statement with one reads everything.
package notebook

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

// File is the notebook database's name inside a model run's folder.
const File = "notebook.duckdb"

var ident = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Build copies the given tables (temp tables on conn, from a model run) into
// a new DuckDB file at path. The file must be inside the folders conn may
// write (the lake).
func Build(ctx context.Context, conn *sql.Conn, path string, tables []string) error {
	if _, err := conn.ExecContext(ctx, `ATTACH `+lit(path)+` AS nb`); err != nil {
		return fmt.Errorf("notebook database: %w", err)
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `DETACH nb`) //nolint:errcheck
	for _, t := range tables {
		if !ident.MatchString(t) {
			return fmt.Errorf("notebook database: bad table name %q", t)
		}
		if _, err := conn.ExecContext(ctx, `CREATE TABLE nb.main.`+t+` AS SELECT * FROM temp.main.`+t); err != nil {
			return fmt.Errorf("notebook database: %s: %w", t, err)
		}
	}
	return nil
}

// Limits bound one sandbox.
type Limits struct {
	Memory  string // DuckDB memory_limit, e.g. "256MB"
	MaxRows int    // rows sent back per query
}

// DefaultLimits are used when a field is empty.
var DefaultLimits = Limits{Memory: "256MB", MaxRows: 1000}

// Sandbox is one person's notebook database, opened read-only in an engine
// of its own.
type Sandbox struct {
	db  *sql.DB
	lim Limits
}

// Open opens path read-only, locked down (see the package doc).
func Open(path string, lim Limits) (*Sandbox, error) {
	if lim.Memory == "" {
		lim.Memory = DefaultLimits.Memory
	}
	if lim.MaxRows <= 0 {
		lim.MaxRows = DefaultLimits.MaxRows
	}
	if !regexp.MustCompile(`^\d+(KB|MB|GB)$`).MatchString(lim.Memory) {
		return nil, errors.New("notebook: bad memory limit")
	}
	conn, err := duckdb.NewConnector(path+"?access_mode=READ_ONLY", func(ex driver.ExecerContext) error {
		for _, q := range []string{
			"SET enable_external_access=false",
			"SET autoinstall_known_extensions=false",
			"SET autoload_known_extensions=false",
			"SET allow_community_extensions=false",
			"SET memory_limit='" + lim.Memory + "'",
			"SET max_temp_directory_size='0KiB'",
			"SET threads=1",
			"SET lock_configuration=true",
		} {
			if _, err := ex.ExecContext(context.Background(), q, nil); err != nil && !strings.Contains(err.Error(), "locked") {
				return fmt.Errorf("notebook sandbox %s: %w", q, err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(conn)
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("notebook sandbox: %w", err)
	}
	return &Sandbox{db: db, lim: lim}, nil
}

// Close closes the engine.
func (s *Sandbox) Close() error { return s.db.Close() }

// Column is one column of a table or a result.
type Column struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Numeric bool   `json:"numeric"`
	Date    bool   `json:"date,omitempty"`
}

// Table is one table of the notebook database.
type Table struct {
	Name    string   `json:"name"`
	Rows    int64    `json:"rows"`
	Columns []Column `json:"columns"`
}

// Tables lists the database's tables with their columns.
func (s *Sandbox) Tables(ctx context.Context) ([]Table, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT table_name, column_name, data_type FROM duckdb_columns() WHERE schema_name = 'main' AND NOT internal ORDER BY table_name, column_index`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Table
	for rows.Next() {
		var t, c, typ string
		if err := rows.Scan(&t, &c, &typ); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Name != t {
			out = append(out, Table{Name: t, Columns: []Column{}})
		}
		last := &out[len(out)-1]
		last.Columns = append(last.Columns, Column{Name: c, Type: typ, Numeric: numeric(typ), Date: dateType(typ)})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if !ident.MatchString(out[i].Name) {
			continue
		}
		_ = s.db.QueryRowContext(ctx, `SELECT count(*) FROM main.`+out[i].Name).Scan(&out[i].Rows)
	}
	return out, nil
}

// Reads are the tables a statement reads.
type Reads struct {
	Tables []string `json:"tables"` // lower case, as written (CTE names too)
	All    bool     `json:"all"`    // a table function: it could read any table
}

// ErrNotSelect is a statement that is not one SELECT.
var ErrNotSelect = errors.New("a notebook cell runs one SELECT statement (WITH, FROM, SUMMARIZE and DESCRIBE are fine); it cannot change anything")

// safeFuncs are table functions that read no table.
var safeFuncs = map[string]bool{"range": true, "generate_series": true, "unnest": true}

// Parse checks that q is one SELECT statement and names the tables it reads.
func (s *Sandbox) Parse(ctx context.Context, q string) (Reads, error) {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT CAST(json_serialize_sql(?) AS VARCHAR)`, q).Scan(&raw); err != nil {
		return Reads{}, err
	}
	var doc struct {
		Error      bool              `json:"error"`
		ErrorType  string            `json:"error_type"`
		Message    string            `json:"error_message"`
		Statements []json.RawMessage `json:"statements"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return Reads{}, err
	}
	if doc.Error {
		if doc.ErrorType == "not implemented" {
			return Reads{}, ErrNotSelect
		}
		return Reads{}, errors.New(firstLine(doc.Message))
	}
	switch len(doc.Statements) {
	case 0:
		return Reads{}, errors.New("the cell is empty")
	case 1:
	default:
		return Reads{}, errors.New("one statement per cell: split the others into cells of their own")
	}
	var tree any
	if err := json.Unmarshal(doc.Statements[0], &tree); err != nil {
		return Reads{}, err
	}
	seen := map[string]bool{}
	r := Reads{Tables: []string{}}
	var walk func(v any)
	walk = func(v any) {
		switch n := v.(type) {
		case map[string]any:
			switch n["type"] {
			case "BASE_TABLE":
				if name, _ := n["table_name"].(string); name != "" {
					name = strings.ToLower(name)
					if !seen[name] {
						seen[name] = true
						r.Tables = append(r.Tables, name)
					}
				}
			case "TABLE_FUNCTION":
				fn, _ := n["function"].(map[string]any)
				name, _ := fn["function_name"].(string)
				if !safeFuncs[strings.ToLower(name)] {
					r.All = true
				}
			case "SHOW_REF":
				if q, _ := n["query"].(map[string]any); q == nil {
					r.All = true // SHOW TABLES and the like: metadata of every table
				}
			}
			for _, c := range n {
				walk(c)
			}
		case []any:
			for _, c := range n {
				walk(c)
			}
		}
	}
	walk(tree)
	sort.Strings(r.Tables)
	return r, nil
}

// Result is a query's answer.
type Result struct {
	Columns   []Column `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"` // more rows than were sent back
	Ms        int64    `json:"ms"`
}

// Query runs one checked SELECT (call Parse first) and returns at most
// MaxRows rows. The caller's context is the time limit.
func (s *Sandbox) Query(ctx context.Context, q string) (*Result, error) {
	start := time.Now()
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, clean(ctx, err)
	}
	defer rows.Close()
	cts, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	res := &Result{Columns: make([]Column, len(cts)), Rows: [][]any{}}
	for i, ct := range cts {
		typ := ct.DatabaseTypeName()
		res.Columns[i] = Column{Name: ct.Name(), Type: typ, Numeric: numeric(typ), Date: dateType(typ)}
	}
	vals := make([]any, len(cts))
	ptrs := make([]any, len(cts))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if len(res.Rows) >= s.lim.MaxRows {
			res.Truncated = true
			break
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, clean(ctx, err)
		}
		row := make([]any, len(vals))
		for i, v := range vals {
			row[i] = Value(v)
		}
		res.Rows = append(res.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, clean(ctx, err)
	}
	res.Ms = time.Since(start).Milliseconds()
	return res, nil
}

// clean turns an interrupted query into the time limit's words.
func clean(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("the query ran past its time limit and was stopped")
	}
	msg := err.Error()
	if strings.Contains(msg, "Out of Memory") {
		return errors.New("the query needed more memory than a notebook cell may use; narrow it down (fewer rows or columns, or aggregate first)")
	}
	return errors.New(strings.TrimSpace(msg))
}

const maxText = 2000

// Value makes one DuckDB value something JSON can carry.
func Value(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case bool, string:
		if s, ok := x.(string); ok && len(s) > maxText {
			return s[:maxText] + "…"
		}
		return x
	case int, int8, int16, int32, int64, uint8, uint16, uint32, uint64:
		return x
	case float32:
		return finite(float64(x))
	case float64:
		return finite(x)
	case *big.Int:
		if x.IsInt64() {
			return x.Int64()
		}
		return x.String()
	case duckdb.Decimal:
		return finite(x.Float64())
	case time.Time:
		if x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0 {
			return x.Format("2006-01-02")
		}
		return x.Format("2006-01-02 15:04:05")
	case duckdb.Interval:
		return fmt.Sprintf("%d months %d days %ds", x.Months, x.Days, x.Micros/1e6)
	case duckdb.UUID:
		return x.String()
	case []byte:
		return fmt.Sprintf("(%d bytes)", len(x))
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = Value(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = Value(e)
		}
		return out
	case duckdb.Map:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[fmt.Sprint(Value(k))] = Value(e)
		}
		return out
	}
	s := fmt.Sprint(v)
	if len(s) > maxText {
		s = s[:maxText] + "…"
	}
	return s
}

func finite(f float64) any {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Sprint(f)
	}
	return f
}

func numeric(typ string) bool {
	t := strings.ToUpper(typ)
	for _, p := range []string{"TINYINT", "SMALLINT", "INTEGER", "BIGINT", "HUGEINT", "UTINYINT", "USMALLINT", "UINTEGER", "UBIGINT", "UHUGEINT", "FLOAT", "DOUBLE", "DECIMAL", "REAL"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

func dateType(typ string) bool {
	t := strings.ToUpper(typ)
	return t == "DATE" || strings.HasPrefix(t, "TIMESTAMP")
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "\n"); i > 0 {
		return s[:i]
	}
	return s
}

func lit(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
