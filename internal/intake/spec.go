package intake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// Apps read through a route that filters at the source (plan stage 7).
//
// The apps added after the first analyses are never read through their full
// export. Each one serves GET /api/v1/pocket/records under its own link
// scope, pocket:records (Pocket Core SDK, docs/records.md): every record of
// the person, cut down in the app to the fields it lists, so file contents,
// message bodies and notes never cross the link. The answer has the change
// feed's shape, always a full listing, so it goes through the same mirror,
// inspection, checks and atomic publish as the change feed.
//
// Each app is one declaration (a Spec): the kinds of record it sends, the
// fields Insights keeps from each, the clean tables they become and the
// ready-made view. One generic adapter reads them all. Each Spec names the
// export contract versions it reads (schema_version in the answer's meta);
// any other version is refused with a notice rather than misread.

// RecordsFormat is the SDK's listed-fields format.
const RecordsFormat = "pocket-records/1"

// Field is one column of a spec table and where it comes from.
type Field struct {
	Col  string // column name
	From string // field path in the record: "title", "folder.name", "tags[]", "items[].name"
	// Type is the column's DuckDB type (VARCHAR, BIGINT, DOUBLE, BOOLEAN) or
	// one of the conversions:
	//   DATE   a date or timestamp kept as YYYY-MM-DD (VARCHAR)
	//   MINOR  money in major units (12.50) kept in minor units (BIGINT); more than two decimals fails the checks
	//   COUNT  the number of entries in a list (BIGINT)
	//   LIST   a list of plain values joined with ", " (VARCHAR)
	Type string
}

func (f Field) duck() string {
	switch f.Type {
	case "DATE", "LIST":
		return "VARCHAR"
	case "MINOR", "COUNT":
		return "BIGINT"
	case "":
		return "VARCHAR"
	}
	return f.Type
}

// TableSpec is one kind of record and the clean table it becomes.
type TableSpec struct {
	Kind   string // the record kind in the answer ("note")
	Name   string // clean table name: <app>_<name>
	Doc    string
	Prefix string // record_id prefix; default "<kind>:"
	IDFrom string // field holding the id; default "id"
	// Path is the page that opens the record in its app, with {field}
	// placeholders from the record ("/notes/{id}"); "" = the app's home.
	Path string
	// Date is the field that says when it happened (a date or a
	// timestamp); "" = the records are not dated (not in the coverage).
	Date string
	// Skip drops a record when this field is true (an archived template,
	// a record in the trash the app still lists).
	Skip string
	Cols []Field
}

// ViewSpec is the app's ready-made view, over one of its tables.
type ViewSpec struct {
	Table      string // spec table name
	Title      string // column (SQL expression allowed) for a record's title
	Fallback   string // title when empty
	Group      string // column for the first grouping
	Group2     string // column for the second grouping ("" = none)
	Value      string // column summed (minor units for money, minutes…); "" = count records
	Unit       string // money | minutes | count
	Currency   string // column with the currency (money only)
	LeftOut    string // SQL condition that leaves a record out, with its reason in LeftOutWhy
	LeftOutWhy string
	Measure    string // what the total is ("Notes written")
	GroupTitle string
	Group2Name string
	Review     string // the line under "to review"
}

// Spec is one app read through pocket:records.
type Spec struct {
	App     string   // slug ("notes")
	Name    string   // "Pocket Notes"
	AppID   string   // meta.app the answer must carry ("pocket-notes"); "" = not checked
	Reason  string   // why Insights asks for the link (shown in Core)
	Schemas []string // the contract versions this spec reads
	Tier    string   // default privacy tier (A, B, C)
	Icon    string   // icon name in the web app
	Tables  []TableSpec
	View    ViewSpec
	// Area is the plan section-13 area that brought the app in.
	Area string
	// Mentions are the places, people and things its tables name, for
	// matching them across apps (package match).
	Mentions []MentionSpec
}

// MentionSpec is one source of mentions in a spec table: SQL expressions
// over its columns (see model.Mention).
type MentionSpec struct {
	Class string // place | person | thing
	Table string // spec table name
	Name  string
	// optional
	City, Country, Lat, Lng, Email, Detail, Amount, Currency, Where, Unnest string
	// Link: "<app>:<record_id>" of another app's record this one names
	Link string
}

// Specs are the apps read through pocket:records, by slug.
var Specs = map[string]*Spec{}

// specOrder keeps registration order (for lists).
var specOrder []string

// SpecApps lists the record-route apps in the order they were declared.
func SpecApps() []string { return append([]string(nil), specOrder...) }

var (
	pendingSpecs []*Spec
	builtinsDone bool
)

// Declare adds one app (from an init in its app_<slug>.go). Specs are
// registered after the built-in tables, so the table order stays fixed.
func Declare(s *Spec) {
	if builtinsDone {
		RegisterSpec(s)
		return
	}
	pendingSpecs = append(pendingSpecs, s)
}

func registerPending() {
	builtinsDone = true
	sort.SliceStable(pendingSpecs, func(i, j int) bool { return pendingSpecs[i].App < pendingSpecs[j].App })
	for _, s := range pendingSpecs {
		RegisterSpec(s)
	}
	pendingSpecs = nil
}

// RegisterSpec declares one app: its clean tables, its adapter and its
// change-feed mapping (the records route has the feed's shape).
func RegisterSpec(s *Spec) {
	if _, dup := Specs[s.App]; dup {
		panic("intake: spec registered twice: " + s.App)
	}
	if len(s.Schemas) == 0 {
		s.Schemas = []string{"1"}
	}
	Specs[s.App] = s
	specOrder = append(specOrder, s.App)
	paths := map[string]string{}
	for i := range s.Tables {
		t := &s.Tables[i]
		if t.Prefix == "" {
			t.Prefix = t.Kind + ":"
		}
		if t.IDFrom == "" {
			t.IDFrom = "id"
		}
		cs := []Col{{"app", "VARCHAR"}, {"record_id", "VARCHAR"}}
		if t.Date != "" {
			cs = append(cs, Col{"date", "VARCHAR"})
		}
		cs = append(cs, Col{"path", "VARCHAR"})
		for _, f := range t.Cols {
			cs = append(cs, Col{f.Col, f.duck()})
		}
		addSchema(Schema{App: s.App, Name: t.Name, Records: true, Dated: t.Date != "", Doc: t.Doc, Cols: cs})
		paths[t.Kind] = t.Kind + "[]"
	}
	Adapters[s.App] = SpecAdapter{s}
	Feeds[s.App] = FeedSpec{Paths: paths}
}

// Kept are the field paths the spec keeps (for the report and the mirror).
func (s *Spec) Kept() []string {
	out := []string{"app", "version", "schema_version", "exported_at"}
	for _, t := range s.Tables {
		base := t.Kind + "[]"
		seen := map[string]bool{}
		add := func(p string) {
			if p == "" || seen[p] {
				return
			}
			seen[p] = true
			out = append(out, base+"."+p)
		}
		out = append(out, base)
		add(t.IDFrom)
		add(t.Date)
		add(t.Skip)
		for _, ph := range placeholders(t.Path) {
			add(ph)
		}
		for _, f := range t.Cols {
			add(f.From)
		}
	}
	return out
}

// Fields is what the spec reads of each kind (the app must list at least
// these in its pocket:records allowlist).
func (s *Spec) Fields() map[string][]string {
	out := map[string][]string{}
	for _, k := range s.Kept() {
		kind, f, ok := strings.Cut(k, "[].")
		if ok {
			out[kind] = append(out[kind], f)
		}
	}
	return out
}

// SpecAdapter reads the document built from the records route (one array
// per kind, plus the meta).
type SpecAdapter struct{ S *Spec }

func (a SpecAdapter) App() string  { return a.S.App }
func (a SpecAdapter) Name() string { return a.S.Name }

func (a SpecAdapter) Read(r io.Reader, max int64, insp *Inspector) (*Batch, int64, error) {
	s := a.S
	b := &Batch{App: s.App}
	var app, schema string
	raw := map[string][]json.RawMessage{}
	str := func(dst *string) Handler {
		return func(raw json.RawMessage) error { _ = json.Unmarshal(raw, dst); return nil }
	}
	h := map[string]Handler{
		"app":            str(&app),
		"version":        str(&b.AppVersion),
		"exported_at":    str(&b.ExportedAt),
		"schema_version": func(r json.RawMessage) error { schema = strings.Trim(string(r), `"`); return nil },
	}
	for _, t := range s.Tables {
		kind := t.Kind
		h[kind+"[]"] = func(r json.RawMessage) error {
			raw[kind] = append(raw[kind], append(json.RawMessage(nil), r...))
			return nil
		}
	}
	w := &Walker{Inspect: insp, Handlers: h}
	b.Kept = s.Kept()
	if err := w.Walk(r, max); err != nil {
		return nil, w.Bytes, err
	}
	if s.AppID != "" && app != "" && app != s.AppID {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("not a %s answer (app %q)", s.Name, app)}
	}
	if schema == "" {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("%s sent no contract version (schema_version); Insights reads only a versioned contract", s.Name)}
	}
	known := false
	for _, v := range s.Schemas {
		known = known || v == schema
	}
	if !known {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("%s contract %s is one this Insights does not know (it reads %s); update Insights", s.Name, schema, strings.Join(s.Schemas, ", "))}
	}
	b.Schema = s.App + "/" + schema
	for _, t := range s.Tables {
		tab := Table{Schema: Schemas[s.App+"_"+t.Name]}
		type row struct {
			id string
			m  map[string]any
		}
		var rows []row
		for _, rr := range raw[t.Kind] {
			var rec map[string]any
			dec := json.NewDecoder(bytes.NewReader(rr))
			dec.UseNumber()
			if err := dec.Decode(&rec); err != nil {
				return nil, w.Bytes, fmt.Errorf("a %s: %w", t.Kind, err)
			}
			if t.Skip != "" {
				if v, _ := lookup(rec, t.Skip).(bool); v {
					b.Dropped++
					continue
				}
			}
			id := scalarText(lookup(rec, t.IDFrom))
			if id == "" {
				return nil, w.Bytes, fmt.Errorf("a %s without an id", t.Kind)
			}
			m := map[string]any{"app": s.App, "record_id": t.Prefix + id, "path": fillPath(t.Path, rec)}
			if t.Date != "" {
				m["date"] = normDate(scalarText(lookup(rec, t.Date)))
				b.span(m["date"].(string))
			}
			for _, f := range t.Cols {
				v, err := convert(lookup(rec, f.From), f.Type)
				if err != nil {
					b.Inexact = append(b.Inexact, fmt.Sprintf("%s %s %s", t.Kind, id, f.From))
					continue
				}
				m[f.Col] = v
			}
			rows = append(rows, row{id: id, m: m})
		}
		sort.Slice(rows, func(i, j int) bool { return idLess(rows[i].id, rows[j].id) })
		for _, r := range rows {
			tab.Rows = append(tab.Rows, r.m)
			tab.IDs = append(tab.IDs, r.m["record_id"].(string))
		}
		b.Extra = append(b.Extra, tab)
		b.Records += len(rows)
	}
	return b, w.Bytes, nil
}

// lookup follows a field path in a record: "a", "a.b", "a[]" (the list),
// "a[].b" (b of every entry, as a list).
func lookup(v any, path string) any {
	if path == "" {
		return nil
	}
	head, rest, _ := strings.Cut(path, ".")
	list := strings.HasSuffix(head, "[]")
	head = strings.TrimSuffix(head, "[]")
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	x := m[head]
	if !list {
		if rest == "" {
			return x
		}
		return lookup(x, rest)
	}
	arr, _ := x.([]any)
	if rest == "" {
		return arr
	}
	var out []any
	for _, e := range arr {
		if y := lookup(e, rest); y != nil {
			out = append(out, y)
		}
	}
	return out
}

func scalarText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// convert turns a record's value into a column value of type typ.
func convert(v any, typ string) (any, error) {
	switch typ {
	case "COUNT":
		switch x := v.(type) {
		case []any:
			return int64(len(x)), nil
		case json.Number:
			n, _ := x.Int64()
			return n, nil
		}
		return int64(0), nil
	case "LIST":
		arr, ok := v.([]any)
		if !ok {
			return strings.TrimSpace(scalarText(v)), nil
		}
		parts := make([]string, 0, len(arr))
		for _, e := range arr {
			if s := strings.TrimSpace(scalarText(e)); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", "), nil
	case "DATE":
		if d := normDate(scalarText(v)); d != "" {
			return d, nil
		}
		return nil, nil
	case "MINOR":
		n, ok := v.(json.Number)
		if !ok {
			if s, isStr := v.(string); isStr && strings.TrimSpace(s) != "" {
				n, ok = json.Number(strings.TrimSpace(s)), true
			}
		}
		if !ok {
			return nil, nil
		}
		f, err := n.Float64()
		if err != nil {
			return nil, nil
		}
		m, exact := Minor(f)
		if !exact {
			return nil, fmt.Errorf("inexact")
		}
		return m, nil
	case "BIGINT":
		switch x := v.(type) {
		case json.Number:
			if n, err := x.Int64(); err == nil {
				return n, nil
			}
			if f, err := x.Float64(); err == nil {
				return int64(f), nil
			}
		case bool:
			if x {
				return int64(1), nil
			}
			return int64(0), nil
		case string:
			if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
				return n, nil
			}
		}
		return nil, nil
	case "DOUBLE":
		switch x := v.(type) {
		case json.Number:
			if f, err := x.Float64(); err == nil {
				return f, nil
			}
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
				return f, nil
			}
		}
		return nil, nil
	case "BOOLEAN":
		switch x := v.(type) {
		case bool:
			return x, nil
		case json.Number:
			return x.String() != "0", nil
		case string:
			return x == "true" || x == "1" || x == "yes", nil
		}
		return false, nil
	}
	// VARCHAR
	if arr, ok := v.([]any); ok {
		return convert(arr, "LIST")
	}
	return strings.TrimSpace(scalarText(v)), nil
}

func placeholders(p string) []string {
	var out []string
	for {
		i := strings.IndexByte(p, '{')
		if i < 0 {
			return out
		}
		j := strings.IndexByte(p[i:], '}')
		if j < 0 {
			return out
		}
		out = append(out, p[i+1:i+j])
		p = p[i+j+1:]
	}
}

func fillPath(p string, rec map[string]any) string {
	if p == "" {
		return "/"
	}
	for _, ph := range placeholders(p) {
		p = strings.Replace(p, "{"+ph+"}", urlPart(scalarText(lookup(rec, ph))), 1)
	}
	return p
}

func urlPart(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.', r == '~':
			b.WriteRune(r)
		default:
			for _, c := range []byte(string(r)) {
				fmt.Fprintf(&b, "%%%02X", c)
			}
		}
	}
	return b.String()
}
