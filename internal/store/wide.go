package store

import (
	"context"
	"encoding/json"
	"time"
)

// WideSettings are a person's settings of the wider analyses, by key.
func (s *Store) WideSettings(ctx context.Context, uid int64) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT key, value FROM wide_settings WHERE user_id = ? ORDER BY key`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetWideSetting stores (or, with value "", forgets) one setting.
func (s *Store) SetWideSetting(ctx context.Context, uid int64, key, value string) error {
	if value == "" {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM wide_settings WHERE user_id = ? AND key = ?`, uid, key)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wide_settings (user_id, key, value, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT (user_id, key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, uid, key, value, time.Now().UTC().Format(time.RFC3339))
	return err
}

// OutputRow is one row Insights keeps in another app for an output.
type OutputRow struct {
	Part   string   `json:"part"`
	Ref    string   `json:"ref"`
	DestID string   `json:"dest_id"`
	Hash   string   `json:"hash"`
	Apps   []string `json:"apps"`
}

// OutputRows are an output's rows in the other app (part "" = all parts).
func (s *Store) OutputRows(ctx context.Context, uid, outputID int64, part string) ([]OutputRow, error) {
	q := `SELECT part, ref, dest_id, hash, apps FROM output_rows WHERE user_id = ? AND output_id = ?`
	args := []any{uid, outputID}
	if part != "" {
		q += ` AND part = ?`
		args = append(args, part)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY part, ref`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutputRow
	for rows.Next() {
		var r OutputRow
		var apps string
		if err := rows.Scan(&r.Part, &r.Ref, &r.DestID, &r.Hash, &apps); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(apps), &r.Apps)
		out = append(out, r)
	}
	return out, rows.Err()
}

// PutOutputRow records (or updates) a row kept in another app.
func (s *Store) PutOutputRow(ctx context.Context, uid, outputID int64, r OutputRow) error {
	b, _ := json.Marshal(r.Apps)
	if r.Apps == nil {
		b = []byte("[]")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO output_rows (user_id, output_id, part, ref, dest_id, hash, apps, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (user_id, output_id, part, ref) DO UPDATE SET dest_id = excluded.dest_id, hash = excluded.hash, apps = excluded.apps, at = excluded.at`,
		uid, outputID, r.Part, r.Ref, r.DestID, r.Hash, string(b), Now())
	return err
}

// DropOutputRow forgets a row (removed from the other app, or found gone).
func (s *Store) DropOutputRow(ctx context.Context, uid, outputID int64, part, ref string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM output_rows WHERE user_id = ? AND output_id = ? AND part = ? AND ref = ?`, uid, outputID, part, ref)
	return err
}

// DropOutputPart forgets every row of one part (its table is gone).
func (s *Store) DropOutputPart(ctx context.Context, uid, outputID int64, part string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM output_rows WHERE user_id = ? AND output_id = ? AND part = ?`, uid, outputID, part)
	return err
}

// SetOutputConfig stores an output's own settings (not an approval).
func (s *Store) SetOutputConfig(ctx context.Context, uid, id int64, cfg []byte) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE outputs SET config = ? WHERE user_id = ? AND id = ?`, string(cfg), uid, id)
	return err
}
