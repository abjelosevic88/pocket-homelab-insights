package intake

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Only what changed (plan stage 6). An app built with the Pocket SDK's
// change feed (GET /api/v1/pocket/changes, same link scope as the export)
// says which of the person's records changed since a cursor, deletions
// included, and can list everything at once (full=1). Insights keeps a
// mirror of each app's records, only the fields its adapter declares, merges
// the changes into it and runs the very same adapter over a document built
// from the mirror in the export's shape. A pull through the feed therefore
// yields exactly the batch a full export would, and everything after intake
// (checks, the inspection, atomic publish, tombstones) is unchanged.

// FeedFormat is the SDK feed's document format.
const FeedFormat = "pocket-changes/1"

// FeedSpec maps one app's feed onto its export.
type FeedSpec struct {
	// Paths: kind → where its records sit in the export ("transactions[]").
	Paths map[string]string
	// Synth builds the export-shaped document from the mirror; nil = one
	// top-level array per kind plus the meta.
	Synth func(m *Mirror) ([]byte, error)
	// Filter keeps the declared fields of one record (kept = the adapter's
	// Kept paths); nil = by those paths. Meta is filtered with kind "".
	Filter func(kind string, rec json.RawMessage, kept []string) (json.RawMessage, error)
}

// Feeds are the apps whose change feed Insights reads.
var Feeds = map[string]FeedSpec{
	"garage": {Paths: map[string]string{"vehicle": "vehicles[].vehicle", "record": "vehicles[].records[]", "fuel": "vehicles[].fuel[]"}, Synth: garageSynth},
	"money":  {Paths: map[string]string{"category": "categories[]", "transaction": "transactions[]"}},
	"time":   {Paths: map[string]string{"project": "projects[]", "entry": "entries[]"}},
	"invoicing": {Paths: map[string]string{"client": "clients[]", "invoice": "invoices[]", "payment": "payments[]",
		"time_entry": "time_entries[]"}},
	"places":   {Paths: map[string]string{"place": "places[]", "visit": "visits[]"}},
	"weather":  {Paths: map[string]string{"location": "locations[]", "day": "days[]"}},
	"calendar": {Paths: map[string]string{"event": "VCALENDAR.VEVENT"}, Synth: calendarSynth, Filter: calendarFilter},
}

// Mirror is what Insights holds of one app for one person between pulls:
// the cursor to ask with next, the export's meta and every record, each cut
// down to the fields the adapter declares.
type Mirror struct {
	App    string                                `json:"app"`
	Cursor string                                `json:"cursor"`
	FullAt string                                `json:"full_at"` // the last complete listing (RFC 3339)
	Meta   json.RawMessage                       `json:"meta"`
	Units  map[string]map[string]json.RawMessage `json:"units"`
}

// Records counts the records held.
func (m *Mirror) Records() int {
	n := 0
	for _, u := range m.Units {
		n += len(u)
	}
	return n
}

// Clone is a copy that can be changed without touching m (a pull that fails
// leaves the mirror as it was).
func (m *Mirror) Clone() *Mirror {
	c := *m
	c.Units = map[string]map[string]json.RawMessage{}
	for k, u := range m.Units {
		cu := make(map[string]json.RawMessage, len(u))
		for id, r := range u {
			cu[id] = r
		}
		c.Units[k] = cu
	}
	return &c
}

// FeedPage is one answer of the feed.
type FeedPage struct {
	Format string
	Since  string
	Cursor string
	Reset  bool
	Reason string
	Full   bool
	More   bool
	// Filtered: cut down at the source to the fields the app lists
	// (pocket:records); never set by the change feed.
	Filtered bool
	Meta     json.RawMessage
	Changes  []FeedChange
}

// FeedChange is one entry: an upsert with its record, or a deletion.
type FeedChange struct {
	Kind   string          `json:"kind"`
	ID     string          `json:"id"`
	Op     string          `json:"op"`
	Record json.RawMessage `json:"record"`
}

// ReadFeed streams one answer of the feed (at most max bytes). The
// inspector sees each record under its export path, so the report of what
// crossed the link reads the same as for the export.
func (spec FeedSpec) ReadFeed(r io.Reader, max int64, insp *Inspector) (*FeedPage, int64, error) {
	pg := &FeedPage{}
	str := func(dst *string) Handler {
		return func(raw json.RawMessage) error { _ = json.Unmarshal(raw, dst); return nil }
	}
	boolean := func(dst *bool) Handler {
		return func(raw json.RawMessage) error { _ = json.Unmarshal(raw, dst); return nil }
	}
	w := &Walker{Handlers: map[string]Handler{
		"format": str(&pg.Format), "since": str(&pg.Since), "cursor": str(&pg.Cursor), "reason": str(&pg.Reason),
		"reset": boolean(&pg.Reset), "full": boolean(&pg.Full), "more": boolean(&pg.More), "filtered": boolean(&pg.Filtered),
		"complete": func(json.RawMessage) error { return nil },
		"meta": func(raw json.RawMessage) error {
			pg.Meta = append(json.RawMessage(nil), raw...)
			if spec.Filter != nil {
				return insp.Raw("meta", raw)
			}
			return insp.Raw("", raw) // the export's top-level fields
		},
		"changes[]": func(raw json.RawMessage) error {
			var c FeedChange
			if err := json.Unmarshal(raw, &c); err != nil {
				return fmt.Errorf("a change: %w", err)
			}
			if c.Op != "upsert" && c.Op != "delete" || c.Kind == "" || c.ID == "" {
				return fmt.Errorf("a change without kind, id or a known op (%q)", c.Op)
			}
			if c.Op == "upsert" {
				p, ok := spec.Paths[c.Kind]
				if !ok {
					p = "changes[].record" // a kind Insights does not read: inspected, not kept
				}
				if err := insp.Raw(p, c.Record); err != nil {
					return err
				}
				if !ok {
					return nil
				}
			}
			pg.Changes = append(pg.Changes, c)
			return nil
		},
	}}
	if err := w.Walk(r, max); err != nil {
		return nil, w.Bytes, err
	}
	if pg.Format == RecordsFormat {
		// the filtered route: always a full listing, no cursor
		if !pg.Full || pg.More {
			return nil, w.Bytes, errors.New("the records route gave no complete listing")
		}
		return pg, w.Bytes, nil
	}
	if pg.Format != FeedFormat {
		return nil, w.Bytes, &SchemaError{fmt.Sprintf("not a Pocket change feed (format %q)", pg.Format)}
	}
	if pg.Cursor == "" {
		return nil, w.Bytes, errors.New("the change feed gave no cursor")
	}
	return pg, w.Bytes, nil
}

// Apply merges one answer into m: a full listing replaces every record, a
// page of changes upserts and deletes.
func (m *Mirror) Apply(pg *FeedPage) {
	if m.Units == nil || pg.Full {
		m.Units = map[string]map[string]json.RawMessage{}
	}
	if len(pg.Meta) > 0 {
		m.Meta = pg.Meta
	}
	for _, c := range pg.Changes {
		u := m.Units[c.Kind]
		if u == nil {
			u = map[string]json.RawMessage{}
			m.Units[c.Kind] = u
		}
		if c.Op == "delete" {
			delete(u, c.ID)
		} else {
			u[c.ID] = c.Record
		}
	}
	m.Cursor = pg.Cursor
}

// Document is the export-shaped document the adapter reads.
func (spec FeedSpec) Document(m *Mirror) ([]byte, error) {
	if spec.Synth != nil {
		return spec.Synth(m)
	}
	doc := map[string]json.RawMessage{}
	if len(m.Meta) > 0 {
		if err := json.Unmarshal(m.Meta, &doc); err != nil {
			return nil, fmt.Errorf("the feed's meta: %w", err)
		}
	}
	for kind, path := range spec.Paths {
		key := strings.TrimSuffix(path, "[]")
		arr, err := json.Marshal(sortedUnits(m.Units[kind]))
		if err != nil {
			return nil, err
		}
		doc[key] = arr
	}
	return json.Marshal(doc)
}

// Trim cuts every record and the meta down to what the adapter keeps (its
// Kept paths): nothing else is ever written to disk.
func (spec FeedSpec) Trim(m *Mirror, kept []string) error {
	filter := spec.Filter
	if filter == nil {
		f := newKeptFilter(kept)
		filter = func(kind string, rec json.RawMessage, _ []string) (json.RawMessage, error) {
			return f.trim(rec, spec.Paths[kind])
		}
	}
	if len(m.Meta) > 0 {
		meta, err := filter("", m.Meta, kept)
		if err != nil {
			return err
		}
		m.Meta = meta
	}
	for kind, u := range m.Units {
		for id, rec := range u {
			t, err := filter(kind, rec, kept)
			if err != nil {
				return fmt.Errorf("%s %s: %w", kind, id, err)
			}
			u[id] = t
		}
	}
	return nil
}

// keptFilter keeps the values at the declared paths: a path that is kept
// and has nothing kept below it is kept whole; one with kept paths below is
// walked into.
type keptFilter struct{ whole, inner map[string]bool }

func newKeptFilter(kept []string) keptFilter {
	f := keptFilter{whole: map[string]bool{}, inner: map[string]bool{}}
	for _, p := range kept {
		f.whole[p] = true
		for i := 1; i < len(p); i++ {
			if p[i] == '.' {
				f.inner[p[:i]] = true
			} else if p[i] == '[' {
				f.inner[p[:i]] = true
			} else if p[i] == ']' {
				f.inner[p[:i+1]] = true
			}
		}
	}
	return f
}

func (f keptFilter) trim(raw json.RawMessage, path string) (json.RawMessage, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	out, _ := f.walk(v, path)
	return json.Marshal(out)
}

func (f keptFilter) walk(v any, path string) (any, bool) {
	if path != "" && !f.inner[path] {
		return v, path == "" || f.whole[path]
	}
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, c := range t {
			cp := k
			if path != "" {
				cp = path + "." + k
			}
			if !f.whole[cp] && !f.inner[cp] {
				continue
			}
			if kv, ok := f.walk(c, cp); ok {
				out[k] = kv
			}
		}
		return out, true
	case []any:
		out := make([]any, 0, len(t))
		for _, c := range t {
			if kv, ok := f.walk(c, path+"[]"); ok {
				out = append(out, kv)
			}
		}
		return out, true
	}
	return v, f.whole[path]
}

// sortedUnits are a kind's records in id order (numbers by value).
func sortedUnits(u map[string]json.RawMessage) []json.RawMessage {
	ids := make([]string, 0, len(u))
	for id := range u {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return idLess(ids[i], ids[j]) })
	out := make([]json.RawMessage, 0, len(ids))
	for _, id := range ids {
		out = append(out, u[id])
	}
	return out
}

func idLess(a, b string) bool {
	x, e1 := strconv.ParseInt(a, 10, 64)
	y, e2 := strconv.ParseInt(b, 10, 64)
	if e1 == nil && e2 == nil {
		return x < y
	}
	if (e1 == nil) != (e2 == nil) {
		return e1 == nil
	}
	return a < b
}

// ---- Garage: records sit under their vehicle ----

func garageSynth(m *Mirror) ([]byte, error) {
	doc := map[string]any{}
	if len(m.Meta) > 0 {
		if err := json.Unmarshal(m.Meta, &doc); err != nil {
			return nil, fmt.Errorf("the feed's meta: %w", err)
		}
	}
	type vehicleOf struct {
		VehicleID json.Number `json:"vehicle_id"`
	}
	group := func(kind string) map[string][]json.RawMessage {
		out := map[string][]json.RawMessage{}
		for _, rec := range sortedUnits(m.Units[kind]) {
			var v vehicleOf
			if json.Unmarshal(rec, &v) == nil {
				out[v.VehicleID.String()] = append(out[v.VehicleID.String()], rec)
			}
		}
		return out
	}
	recs, fuel := group("record"), group("fuel")
	ids := make([]string, 0, len(m.Units["vehicle"]))
	for id := range m.Units["vehicle"] {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return idLess(ids[i], ids[j]) })
	// records of a vehicle that is gone are gone with it (as in the export)
	vehicles := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		vehicles = append(vehicles, map[string]any{"vehicle": m.Units["vehicle"][id], "records": nonNilRaw(recs[id]), "fuel": nonNilRaw(fuel[id])})
	}
	doc["vehicles"] = vehicles
	return json.Marshal(doc)
}

func nonNilRaw(v []json.RawMessage) []json.RawMessage {
	if v == nil {
		return []json.RawMessage{}
	}
	return v
}

// ---- Calendar: each record is the event's VEVENTs as iCalendar text ----

type calRecord struct {
	ICS string `json:"ics"`
}

type calMeta struct {
	ProdID string `json:"prodid"`
	Schema string `json:"schema_version"`
}

func calendarSynth(m *Mirror) ([]byte, error) {
	var meta calMeta
	if len(m.Meta) > 0 {
		if err := json.Unmarshal(m.Meta, &meta); err != nil {
			return nil, fmt.Errorf("the feed's meta: %w", err)
		}
	}
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:" + oneLine(meta.ProdID) + "\r\n")
	if meta.Schema != "" {
		b.WriteString("X-POCKET-SCHEMA:" + oneLine(meta.Schema) + "\r\n")
	}
	for _, rec := range sortedUnits(m.Units["event"]) {
		var c calRecord
		if err := json.Unmarshal(rec, &c); err != nil {
			return nil, fmt.Errorf("an event: %w", err)
		}
		b.WriteString(c.ICS)
	}
	b.WriteString("END:VCALENDAR\r\n")
	return []byte(b.String()), nil
}

func oneLine(s string) string { return strings.NewReplacer("\r", "", "\n", "").Replace(s) }

// calendarFilter keeps the VEVENT properties the Calendar adapter reads
// (calEventKept), each VEVENT re-written as plain iCalendar lines.
func calendarFilter(kind string, rec json.RawMessage, _ []string) (json.RawMessage, error) {
	if kind == "" {
		var meta calMeta
		if err := json.Unmarshal(rec, &meta); err != nil {
			return nil, err
		}
		return json.Marshal(meta)
	}
	var c calRecord
	if err := json.Unmarshal(rec, &c); err != nil {
		return nil, err
	}
	keep := map[string]bool{}
	for _, f := range calEventKept {
		keep["VCALENDAR.VEVENT."+f] = true
	}
	var b strings.Builder
	doc := "BEGIN:VCALENDAR\r\n" + c.ICS
	if !strings.HasSuffix(doc, "\n") {
		doc += "\r\n"
	}
	doc += "END:VCALENDAR\r\n"
	_, _, err := readICS(strings.NewReader(doc), int64(len(doc))+1, nil, keep, func(ev *icsComp) error {
		b.WriteString("BEGIN:VEVENT\r\n")
		for _, p := range ev.Props {
			b.WriteString(p.Name)
			pk := make([]string, 0, len(p.Params))
			for k := range p.Params {
				pk = append(pk, k)
			}
			sort.Strings(pk)
			for _, k := range pk {
				v := p.Params[k]
				if strings.ContainsAny(v, ";:,") {
					v = `"` + strings.ReplaceAll(v, `"`, "") + `"`
				}
				b.WriteString(";" + k + "=" + v)
			}
			b.WriteString(":" + p.Value + "\r\n")
		}
		b.WriteString("END:VEVENT\r\n")
		return nil
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(calRecord{ICS: b.String()})
}

// ---- keeping the mirror on disk ----

// LoadMirror reads a mirror; a missing or unreadable file is no mirror
// (the next pull lists everything).
func LoadMirror(path string) *Mirror {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil
	}
	var m Mirror
	if err := json.NewDecoder(zr).Decode(&m); err != nil || m.Cursor == "" {
		return nil
	}
	if m.Units == nil {
		m.Units = map[string]map[string]json.RawMessage{}
	}
	return &m
}

// SaveMirror writes a mirror atomically (temp file, then rename).
func SaveMirror(path string, m *Mirror) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mirror-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	zw := gzip.NewWriter(tmp)
	if err := json.NewEncoder(zw).Encode(m); err != nil {
		tmp.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
