package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// ---- privacy tiers ----

// AppTiers returns a person's tier choices (app → A | B | C); apps not in
// the map keep their default.
func (s *Store) AppTiers(ctx context.Context, uid int64) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT app, tier FROM app_tiers WHERE user_id = ?`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var app, tier string
		if err := rows.Scan(&app, &tier); err != nil {
			return nil, err
		}
		out[app] = tier
	}
	return out, rows.Err()
}

// SetAppTier stores (or, with tier "", forgets) a person's tier for an app.
func (s *Store) SetAppTier(ctx context.Context, uid int64, app, tier string) error {
	if tier == "" {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM app_tiers WHERE user_id = ? AND app = ?`, uid, app)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO app_tiers (user_id, app, tier, updated_at) VALUES (?, ?, ?, ?) ON CONFLICT(user_id, app) DO UPDATE SET tier = excluded.tier, updated_at = excluded.updated_at`, uid, app, tier, Now())
	return err
}

// ---- corrections: Time project → Invoicing client ----

// ProjectClients returns a person's choices (Time project id → Invoicing
// client id; 0 = not client work).
func (s *Store) ProjectClients(ctx context.Context, uid int64) (map[int64]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT project_id, client_id FROM project_clients WHERE user_id = ? ORDER BY project_id`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var p, c int64
		if err := rows.Scan(&p, &c); err != nil {
			return nil, err
		}
		out[p] = c
	}
	return out, rows.Err()
}

// SetProjectClient stores a choice; clientID < 0 forgets it.
func (s *Store) SetProjectClient(ctx context.Context, uid, projectID, clientID int64) error {
	if clientID < 0 {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM project_clients WHERE user_id = ? AND project_id = ?`, uid, projectID)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO project_clients (user_id, project_id, client_id, decided_at) VALUES (?, ?, ?, ?) ON CONFLICT(user_id, project_id) DO UPDATE SET client_id = excluded.client_id, decided_at = excluded.decided_at`, uid, projectID, clientID, Now())
	return err
}

// ---- model runs ----

// ModelRun is one run of the built-in models.
type ModelRun struct {
	ID          int64           `json:"id"`
	UserID      int64           `json:"-"`
	Fingerprint string          `json:"fingerprint"`
	StartedAt   string          `json:"started_at"`
	FinishedAt  string          `json:"finished_at"`
	State       string          `json:"state"` // running | ok | failed
	Dir         string          `json:"-"`
	Report      json.RawMessage `json:"report"`
}

const runCols = `id, user_id, fingerprint, started_at, finished_at, state, dir, report`

func scanRuns(rows *sql.Rows) ([]ModelRun, error) {
	defer rows.Close()
	out := []ModelRun{}
	for rows.Next() {
		var r ModelRun
		var rep string
		if err := rows.Scan(&r.ID, &r.UserID, &r.Fingerprint, &r.StartedAt, &r.FinishedAt, &r.State, &r.Dir, &rep); err != nil {
			return nil, err
		}
		r.Report = json.RawMessage(rep)
		out = append(out, r)
	}
	return out, rows.Err()
}

// StartModelRun records a run that has begun.
func (s *Store) StartModelRun(ctx context.Context, uid int64, fingerprint string) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO model_runs (user_id, fingerprint, started_at) VALUES (?, ?, ?)`, uid, fingerprint, Now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// FinishModelRun stores how a run ended.
func (s *Store) FinishModelRun(ctx context.Context, uid, id int64, state, dir string, report any) error {
	b, _ := json.Marshal(report)
	_, err := s.DB.ExecContext(ctx, `UPDATE model_runs SET finished_at = ?, state = ?, dir = ?, report = ? WHERE id = ? AND user_id = ?`, Now(), state, dir, string(b), id, uid)
	return err
}

// LatestModelRun is a person's newest finished run (nil = none).
func (s *Store) LatestModelRun(ctx context.Context, uid int64) (*ModelRun, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+runCols+` FROM model_runs WHERE user_id = ? AND state <> 'running' ORDER BY id DESC LIMIT 1`, uid)
	if err != nil {
		return nil, err
	}
	list, err := scanRuns(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// ModelRuns lists a person's runs (newest first); uid 0 = everyone's.
func (s *Store) ModelRuns(ctx context.Context, uid int64) ([]ModelRun, error) {
	q, args := `SELECT `+runCols+` FROM model_runs`, []any{}
	if uid != 0 {
		q += ` WHERE user_id = ?`
		args = append(args, uid)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY id DESC`, args...)
	if err != nil {
		return nil, err
	}
	return scanRuns(rows)
}

// DeleteModelRun forgets one run (its folder is the caller's).
func (s *Store) DeleteModelRun(ctx context.Context, uid, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM model_runs WHERE user_id = ? AND id = ?`, uid, id)
	return err
}

// ---- change lists ----

// Change is what one published pull added and removed.
type Change struct {
	ID         int64    `json:"id"`
	App        string   `json:"app"`
	PullID     int64    `json:"pull_id"`
	Day        string   `json:"day"`
	Added      int      `json:"added"`
	Deleted    int      `json:"deleted"`
	Total      int      `json:"total"`
	AddedIDs   []string `json:"added_ids"`
	DeletedIDs []string `json:"deleted_ids"`
	At         string   `json:"at"`
}

// Changes lists a person's change lists (newest first).
func (s *Store) Changes(ctx context.Context, uid int64, app string, limit int) ([]Change, error) {
	if limit <= 0 || limit > 400 {
		limit = 60
	}
	q, args := `SELECT id, app, pull_id, day, added, deleted, total, added_ids, deleted_ids, at FROM changes WHERE user_id = ?`, []any{uid}
	if app != "" {
		q += ` AND app = ?`
		args = append(args, app)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Change{}
	for rows.Next() {
		var c Change
		var a, d string
		if err := rows.Scan(&c.ID, &c.App, &c.PullID, &c.Day, &c.Added, &c.Deleted, &c.Total, &a, &d, &c.At); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(a), &c.AddedIDs)
		_ = json.Unmarshal([]byte(d), &c.DeletedIDs)
		out = append(out, c)
	}
	return out, rows.Err()
}

// PruneChanges drops change lists older than the given day.
func (s *Store) PruneChanges(ctx context.Context, before string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM changes WHERE day < ?`, before)
	return err
}

// TombstoneCount is how many tombstones a person has for an app, and the
// newest (a model input: a new tombstone makes derived results out of date).
func (s *Store) TombstoneStamp(ctx context.Context, uid int64, app string) (int, string) {
	var n int
	var last sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT count(*), max(deleted_at) FROM tombstones WHERE user_id = ? AND app = ?`, uid, app).Scan(&n, &last)
	return n, last.String
}
