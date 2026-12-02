// Package wide holds the wider analyses (plan sections 9.2 to 9.7): money
// and things owned, notes and ideas, behaviour, places, the yearbook, and
// measuring other apps' features.
//
// Each analysis is declared once (Register, from an init in its own file):
// the apps it needs, the model steps that build its result (SQL or Go, run
// with every other step on every rebuild, checked, written as Parquet and
// put in the person's notebook database), and how its result is shown:
// columns, tiles, a chart and sections. The server shows every analysis
// with one handler and the browser with one page, so an analysis is its
// declaration and its steps, nothing else.
//
// Its result table is an_<id>. Conventions for its columns:
//
//	section  which list a row belongs to (Sections names them, in order)
//	title    what the row is about
//	app, path  the record it opens (the app's public URL + path)
//	refs     more records it is made of: a list of "app|path|label"
//	currency the currency of its money columns (else the home currency)
//
// Privacy tiers travel as for every step: the result's tier is the
// strictest tier of the apps its steps read (of those readable now).
package wide

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/measure"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// Column kinds.
const (
	Text    = "text"
	Int     = "int"
	Num     = "num"     // a number with one decimal
	Money   = "money"   // minor units
	Minutes = "minutes" // shown as hours and minutes
	Days    = "days"
	Date    = "date"
	Pct     = "pct"   // 0..1
	Score   = "score" // -1..1 (a correlation)
	Tags    = "tags"  // a list
)

// Column is one column of the result, as shown.
type Column struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	// Wide: shown under the title on a phone rather than in a column.
	Wide bool `json:"wide,omitempty"`
}

// Tile is one number above the result, aggregated over its rows.
type Tile struct {
	Label string `json:"label"`
	Agg   string `json:"agg"` // sum | count | max | min | avg | first | distinct
	Col   string `json:"col,omitempty"`
	Kind  string `json:"kind"`
	// Section: only rows of this section count ("" = all).
	Section string `json:"section,omitempty"`
	// Where: only rows whose Col2 equals Value count.
	WhereCol string `json:"where_col,omitempty"`
	WhereVal string `json:"where_val,omitempty"`
	Note     string `json:"note,omitempty"`
}

// Chart is how the result is drawn.
type Chart struct {
	Kind    string `json:"kind"` // hbar | bars | line | heat | scatter
	Title   string `json:"title"`
	X       string `json:"x"`
	Y       string `json:"y"`
	V       string `json:"v,omitempty"`      // heat: the value
	Series  string `json:"series,omitempty"` // line: one line per value
	YKind   string `json:"y_kind"`
	Section string `json:"section,omitempty"`
	Top     int    `json:"top,omitempty"`
}

// Section is one list of rows.
type Section struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Doc   string `json:"doc,omitempty"`
}

// Setting is something the person tells an analysis that the records do
// not say (the minutes a flow saves each run). Its value reaches the steps
// as state_meta "wide.<analysis>.<key>" (per row: "….<key>.<row's PerRow
// column>"); a change rebuilds the models.
type Setting struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Kind  string `json:"kind"` // int | num | text | date | bool
	Doc   string `json:"doc,omitempty"`
	// PerRow: one value per row, keyed by this column of the result.
	PerRow string `json:"per_row,omitempty"`
	// Section: per-row inputs only on rows of this section.
	Section string `json:"section,omitempty"`
}

// Analysis is one wider analysis.
type Analysis struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Area     string   `json:"area"` // the plan's section: 9.2 … 9.7
	Doc      string   `json:"doc"`
	Method   string   `json:"method"`           // how it is worked out, in plain words
	Caveat   string   `json:"caveat,omitempty"` // e.g. patterns worth testing, never causes
	Apps     []string `json:"apps"`             // all needed
	Optional []string `json:"optional"`         // used when there
	// MinRows on the result table (or another) before it is shown.
	MinRows   map[string]int `json:"-"`
	MinDays   int            `json:"-"`
	HistoryOf []string       `json:"-"`
	Steps     []model.Step   `json:"-"`
	Columns   []Column       `json:"columns"`
	Tiles     []Tile         `json:"tiles"`
	Charts    []Chart        `json:"charts"`
	Sections  []Section      `json:"sections"`
	// Sort is the ORDER BY of the rows (SQL over the result table).
	Sort string `json:"-"`
	// Limit: at most this many rows are read (default 500).
	Limit int `json:"-"`
	// Page: a page of its own instead of the generic one (a simulator).
	Page string `json:"page,omitempty"`
	// Output: may be sent to Pocket Tables (when its tier allows).
	Output bool `json:"output"`
	// Settings the person can give it.
	Settings []Setting `json:"settings,omitempty"`
}

// SettingFor finds the setting a stored key ("<analysis>.<key>[.<row>]")
// belongs to.
func SettingFor(full string) (*Analysis, *Setting, bool) {
	for _, a := range registry {
		rest, ok := strings.CutPrefix(full, a.ID+".")
		if !ok {
			continue
		}
		for i := range a.Settings {
			st := &a.Settings[i]
			if rest == st.Key && st.PerRow == "" {
				return a, st, true
			}
			if row, ok := strings.CutPrefix(rest, st.Key+"."); ok && st.PerRow != "" && row != "" && len(row) <= 120 {
				return a, st, true
			}
		}
	}
	return nil, nil, false
}

// MetaKey is the state_meta key of a setting (row "" for a plain one).
func MetaKey(id, key, row string) string {
	k := "wide." + id + "." + key
	if row != "" {
		k += "." + row
	}
	return k
}

// Table is the analysis's result table.
func (a *Analysis) Table() string { return "an_" + strings.ReplaceAll(a.ID, "-", "_") }

// Path is its page.
func (a *Analysis) Path() string {
	if a.Page != "" {
		return a.Page
	}
	return "/analyses/" + a.ID
}

// Need is its readiness check.
func (a *Analysis) Need() measure.Analysis {
	min := a.MinRows
	if min == nil {
		min = map[string]int{a.Table(): 1}
	}
	reads := []string{}
	for _, s := range a.Steps {
		reads = append(reads, s.Name)
	}
	return measure.Analysis{ID: a.ID, Name: a.Name, Path: a.Path(), Apps: a.Apps, Optional: a.Optional, Reads: reads,
		MinRows: min, MinDays: a.MinDays, HistoryOf: a.HistoryOf, Doc: a.Doc}
}

// Areas are the plan's sections, in order.
var Areas = []Section{
	{Key: "9.2", Title: "Money and things owned"},
	{Key: "9.3", Title: "Notes, decisions and ideas"},
	{Key: "9.4", Title: "Behaviour"},
	{Key: "9.5", Title: "Places"},
	{Key: "9.6", Title: "Yearly"},
	{Key: "9.7", Title: "Measuring other apps' features"},
}

var registry []*Analysis

// Register adds an analysis and its steps to the models. Called from init.
func Register(a *Analysis) {
	for _, b := range registry {
		if b.ID == a.ID {
			panic("wide: analysis registered twice: " + a.ID)
		}
	}
	if len(a.Steps) == 0 || a.Steps[len(a.Steps)-1].Name != a.Table() {
		panic("wide: " + a.ID + ": the last step must be " + a.Table())
	}
	if a.Apps == nil {
		a.Apps = []string{}
	}
	if a.Optional == nil {
		a.Optional = []string{}
	}
	if a.Columns == nil {
		a.Columns = []Column{}
	}
	if a.Tiles == nil {
		a.Tiles = []Tile{}
	}
	if a.Charts == nil {
		a.Charts = []Chart{}
	}
	if a.Sections == nil {
		a.Sections = []Section{}
	}
	for i := range a.Steps {
		if a.Steps[i].Layer == "" {
			a.Steps[i].Layer = "output"
		}
	}
	registry = append(registry, a)
	model.Steps = append(model.Steps, a.Steps...)
}

// All is every analysis, by area then name.
func All() []*Analysis {
	out := append([]*Analysis(nil), registry...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Area != out[j].Area {
			return out[i].Area < out[j].Area
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ByID finds an analysis.
func ByID(id string) (*Analysis, bool) {
	for _, a := range registry {
		if a.ID == id {
			return a, true
		}
	}
	return nil, false
}

// ---- helpers for steps built in Go ----

// Col is one column of a table a Go step writes.
type Col struct {
	Name string
	Type string // DuckDB type
}

// Write creates the temp table name with cols and inserts rows.
func Write(ctx context.Context, conn *sql.Conn, name string, cols []Col, rows [][]any) error {
	defs := make([]string, len(cols))
	marks := make([]string, len(cols))
	for i, c := range cols {
		defs[i] = c.Name + " " + c.Type
		marks[i] = "?"
	}
	if _, err := conn.ExecContext(ctx, `CREATE OR REPLACE TEMP TABLE `+name+` (`+strings.Join(defs, ", ")+`)`); err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	st, err := tx.PrepareContext(ctx, `INSERT INTO `+name+` VALUES (`+strings.Join(marks, ", ")+`)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	for _, r := range rows {
		if len(r) != len(cols) {
			st.Close()
			tx.Rollback()
			return fmt.Errorf("%s: a row has %d values for %d columns", name, len(r), len(cols))
		}
		if _, err := st.ExecContext(ctx, r...); err != nil {
			st.Close()
			tx.Rollback()
			return err
		}
	}
	st.Close()
	return tx.Commit()
}

// Query runs q on conn and scans every row into a map by column name.
func Query(ctx context.Context, conn *sql.Conn, q string, args ...any) ([]map[string]any, error) {
	rows, err := conn.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			m[c] = vals[i]
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Str, F and I read a scanned value.
func Str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprint(x)
	}
}

func F(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int64:
		return float64(x)
	case int32:
		return float64(x)
	case int:
		return float64(x)
	case uint64:
		return float64(x)
	case uint32:
		return float64(x)
	case int16:
		return float64(x)
	case int8:
		return float64(x)
	case uint8:
		return float64(x)
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

func I(v any) int64 { return int64(F(v)) }

// Lit is a SQL string literal.
func Lit(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// Ref is one record a row is made of, as a refs entry.
func Ref(app, path, label string) string {
	return app + "|" + path + "|" + strings.ReplaceAll(label, "|", "/")
}
