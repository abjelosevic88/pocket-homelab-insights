package store

import (
	"context"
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
