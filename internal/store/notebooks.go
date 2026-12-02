package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// ---- notebooks ----

// Cell is one notebook cell.
type Cell struct {
	ID     string `json:"id"`
	Type   string `json:"type"`   // sql | chart | text | python
	Source string `json:"source"` // the SQL, the Python, or the text (Markdown)
	// Input: a Python cell's data, the result of this SQL cell (as df).
	Input string `json:"input,omitempty"`
	// Chart draws the result of another (SQL) cell.
	Chart *ChartSpec `json:"chart,omitempty"`
}

// ChartSpec is how a chart cell draws a SQL cell's result.
type ChartSpec struct {
	Cell string `json:"cell"`         // the SQL (or Python) cell's id
	Kind string `json:"kind"`         // bar | line | hbar | scatter
	X    string `json:"x"`            // column for the labels / x axis
	Y    string `json:"y"`            // numeric column
	Y2   string `json:"y2,omitempty"` // a second numeric column (line)
}

// Notebook is a person's notebook.
type Notebook struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Cells     []Cell `json:"cells"`
	Pinned    bool   `json:"pinned"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func scanNotebook(row interface{ Scan(...any) error }) (*Notebook, error) {
	var n Notebook
	var cells string
	var pinned int
	if err := row.Scan(&n.ID, &n.Title, &cells, &pinned, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return nil, notFound(err)
	}
	n.Pinned = pinned == 1
	if err := json.Unmarshal([]byte(cells), &n.Cells); err != nil || n.Cells == nil {
		n.Cells = []Cell{}
	}
	return &n, nil
}

const notebookCols = `id, title, cells, pinned, created_at, updated_at`

// Notebooks lists a person's notebooks, newest change first.
func (s *Store) Notebooks(ctx context.Context, uid int64) ([]Notebook, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+notebookCols+` FROM notebooks WHERE user_id = ? ORDER BY pinned DESC, updated_at DESC, id DESC`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Notebook{}
	for rows.Next() {
		n, err := scanNotebook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *n)
	}
	return out, rows.Err()
}

// GetNotebook reads one of the person's notebooks.
func (s *Store) GetNotebook(ctx context.Context, uid, id int64) (*Notebook, error) {
	return scanNotebook(s.DB.QueryRowContext(ctx, `SELECT `+notebookCols+` FROM notebooks WHERE user_id = ? AND id = ?`, uid, id))
}

// CreateNotebook stores a new notebook.
func (s *Store) CreateNotebook(ctx context.Context, uid int64, n *Notebook) error {
	b, _ := json.Marshal(nonNilCells(n.Cells))
	now := Now()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO notebooks (user_id, title, cells, pinned, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		uid, n.Title, string(b), boolInt(n.Pinned), now, now)
	if err != nil {
		return err
	}
	n.ID, _ = res.LastInsertId()
	n.CreatedAt, n.UpdatedAt = now, now
	return nil
}

// SaveNotebook replaces a notebook's title, cells and pin.
func (s *Store) SaveNotebook(ctx context.Context, uid int64, n *Notebook) error {
	b, _ := json.Marshal(nonNilCells(n.Cells))
	n.UpdatedAt = Now()
	res, err := s.DB.ExecContext(ctx, `UPDATE notebooks SET title = ?, cells = ?, pinned = ?, updated_at = ? WHERE user_id = ? AND id = ?`,
		n.Title, string(b), boolInt(n.Pinned), n.UpdatedAt, uid, n.ID)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteNotebook deletes one of the person's notebooks.
func (s *Store) DeleteNotebook(ctx context.Context, uid, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM notebooks WHERE user_id = ? AND id = ?`, uid, id)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return ErrNotFound
	}
	return nil
}

func nonNilCells(c []Cell) []Cell {
	if c == nil {
		return []Cell{}
	}
	return c
}

// ---- recurring outputs and what was sent ----

// Output is a recurring output the person approved.
type Output struct {
	ID         int64             `json:"id"`
	Kind       string            `json:"kind"`
	DestApp    string            `json:"dest_app"`
	Schedule   string            `json:"schedule"`
	Apps       map[string]string `json:"apps"`
	Enabled    bool              `json:"enabled"`
	ApprovedAt string            `json:"approved_at"`
	NextAt     string            `json:"next_at"`
	// Config: the output's own settings (the analyses kept in Pocket Tables…).
	Config json.RawMessage `json:"config"`
	UserID int64           `json:"-"`
}

// Send is one time Insights wrote into another app (or tried to).
type Send struct {
	ID       int64    `json:"id"`
	OutputID int64    `json:"output_id"`
	Kind     string   `json:"kind"`
	DestApp  string   `json:"dest_app"`
	Period   string   `json:"period"`
	Trigger  string   `json:"trigger"`
	At       string   `json:"at"`
	State    string   `json:"state"`
	Title    string   `json:"title"`
	ItemID   string   `json:"item_id"`
	URL      string   `json:"url"`
	Apps     []string `json:"apps"`
	Tier     string   `json:"tier"`
	Detail   string   `json:"detail"`
	Attempts int      `json:"attempts"`
}

func scanOutput(row interface{ Scan(...any) error }) (*Output, error) {
	var o Output
	var apps, cfg string
	var en int
	if err := row.Scan(&o.ID, &o.UserID, &o.Kind, &o.DestApp, &o.Schedule, &apps, &en, &o.ApprovedAt, &o.NextAt, &cfg); err != nil {
		return nil, notFound(err)
	}
	o.Config = json.RawMessage(cfg)
	if !json.Valid(o.Config) {
		o.Config = json.RawMessage(`{}`)
	}
	o.Enabled = en == 1
	if err := json.Unmarshal([]byte(apps), &o.Apps); err != nil || o.Apps == nil {
		o.Apps = map[string]string{}
	}
	return &o, nil
}

const outputCols = `id, user_id, kind, dest_app, schedule, apps, enabled, approved_at, next_at, config`

// GetOutput reads a person's output of a kind to a destination (nil when
// they never approved one).
func (s *Store) GetOutput(ctx context.Context, uid int64, kind, dest string) (*Output, error) {
	o, err := scanOutput(s.DB.QueryRowContext(ctx, `SELECT `+outputCols+` FROM outputs WHERE user_id = ? AND kind = ? AND dest_app = ?`, uid, kind, dest))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return o, err
}

// SaveOutput approves (or approves again) an output: the schedule and the
// apps it may read replace the old ones.
func (s *Store) SaveOutput(ctx context.Context, uid int64, o *Output) error {
	b, _ := json.Marshal(o.Apps)
	o.ApprovedAt = Now()
	cfg := string(o.Config)
	if cfg == "" || !json.Valid(o.Config) {
		cfg = "{}"
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO outputs (user_id, kind, dest_app, schedule, apps, enabled, approved_at, next_at, config) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id, kind, dest_app) DO UPDATE SET schedule = excluded.schedule, apps = excluded.apps, enabled = excluded.enabled,
		approved_at = excluded.approved_at, next_at = excluded.next_at, config = excluded.config`,
		uid, o.Kind, o.DestApp, o.Schedule, string(b), boolInt(o.Enabled), o.ApprovedAt, o.NextAt, cfg)
	if err != nil {
		return err
	}
	return s.DB.QueryRowContext(ctx, `SELECT id FROM outputs WHERE user_id = ? AND kind = ? AND dest_app = ?`, uid, o.Kind, o.DestApp).Scan(&o.ID)
}

// SetOutputEnabled switches an approved output on or off (off keeps the
// approval; on again does not widen it).
func (s *Store) SetOutputEnabled(ctx context.Context, uid, id int64, on bool, next string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE outputs SET enabled = ?, next_at = ? WHERE user_id = ? AND id = ?`, boolInt(on), next, uid, id)
	return err
}

// DeleteOutput withdraws an approval.
func (s *Store) DeleteOutput(ctx context.Context, uid, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM outputs WHERE user_id = ? AND id = ?`, uid, id)
	return err
}

// SetOutputNext sets when an output runs next.
func (s *Store) SetOutputNext(ctx context.Context, id int64, next string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE outputs SET next_at = ? WHERE id = ?`, next, id)
	return err
}

// DueOutputs are the enabled outputs whose time has come.
func (s *Store) DueOutputs(ctx context.Context, now string) ([]Output, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+outputCols+` FROM outputs WHERE enabled = 1 AND next_at <> '' AND next_at <= ? ORDER BY next_at`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Output
	for rows.Next() {
		o, err := scanOutput(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	return out, rows.Err()
}

// AddSend records one send.
func (s *Store) AddSend(ctx context.Context, uid int64, x *Send) error {
	apps, _ := json.Marshal(nonNilStrings(x.Apps))
	if x.At == "" {
		x.At = Now()
	}
	if x.Attempts == 0 {
		x.Attempts = 1
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO output_sends (user_id, output_id, kind, dest_app, period, trigger, at, state, title, item_id, url, apps, tier, detail, attempts)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uid, x.OutputID, x.Kind, x.DestApp, x.Period, x.Trigger, x.At, x.State, x.Title, x.ItemID, x.URL, string(apps), x.Tier, x.Detail, x.Attempts)
	if err != nil {
		return err
	}
	x.ID, _ = res.LastInsertId()
	return nil
}

// Sends lists a person's sends, newest first.
func (s *Store) Sends(ctx context.Context, uid int64, limit int) ([]Send, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, output_id, kind, dest_app, period, trigger, at, state, title, item_id, url, apps, tier, detail, attempts
		FROM output_sends WHERE user_id = ? ORDER BY id DESC LIMIT ?`, uid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Send{}
	for rows.Next() {
		var x Send
		var apps string
		if err := rows.Scan(&x.ID, &x.OutputID, &x.Kind, &x.DestApp, &x.Period, &x.Trigger, &x.At, &x.State, &x.Title, &x.ItemID, &x.URL, &apps, &x.Tier, &x.Detail, &x.Attempts); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(apps), &x.Apps); err != nil || x.Apps == nil {
			x.Apps = []string{}
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SentWith lists what was sent carrying data from app (state sent).
func (s *Store) SentWith(ctx context.Context, uid int64, app string) ([]Send, error) {
	all, err := s.Sends(ctx, uid, 500)
	if err != nil {
		return nil, err
	}
	var out []Send
	for _, x := range all {
		if x.State != "sent" {
			continue
		}
		for _, a := range x.Apps {
			if a == app {
				out = append(out, x)
				break
			}
		}
	}
	return out, nil
}

// SentFor reports whether an output already reached its destination for a
// period on schedule.
func (s *Store) SentFor(ctx context.Context, uid, outputID int64, period string) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM output_sends WHERE user_id = ? AND output_id = ? AND period = ? AND trigger = 'schedule' AND state = 'sent'`, uid, outputID, period).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return n > 0, err
}

// DecisionsSince counts the person's reviews made since a time (RFC 3339).
func (s *Store) DecisionsSince(ctx context.Context, uid int64, since string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM decisions WHERE user_id = ? AND decided_at >= ?`, uid, since).Scan(&n)
	if err != nil {
		return 0, err
	}
	var m int
	_ = s.DB.QueryRowContext(ctx, `SELECT count(*) FROM project_clients WHERE user_id = ? AND decided_at >= ?`, uid, since).Scan(&m)
	return n + m, nil
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
