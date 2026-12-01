package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// ---- Pocket AI: the switch, consents per connection, waiting connections, the log ----

// AIConsent is a person's consent for one AI connection.
type AIConsent struct {
	ClientID   string            `json:"client_id"`
	ClientName string            `json:"client_name"`
	Provider   string            `json:"provider"`
	Location   string            `json:"location"` // server | outside
	Tiers      string            `json:"tiers"`    // A | AB
	Apps       map[string]string `json:"apps"`     // app → its tier when the person allowed it
	MinGroup   int               `json:"min_group"`
	CreatedAt  string            `json:"created_at"`
}

// AIPending is a connection that asked without a consent that covers it.
type AIPending struct {
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	Why        string `json:"why"`
	Asks       int    `json:"asks"`
	FirstAt    string `json:"first_at"`
	LastAt     string `json:"last_at"`
}

// AILog is one question an AI connection asked.
type AILog struct {
	ID         int64  `json:"id"`
	At         string `json:"at"`
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	Tool       string `json:"tool"`
	Asked      string `json:"asked"`
	Outcome    string `json:"outcome"`
	Mode       string `json:"mode,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// AIEnabled reports whether the person switched AI on.
func (s *Store) AIEnabled(ctx context.Context, uid int64) (bool, error) {
	var on int
	err := s.DB.QueryRowContext(ctx, `SELECT enabled FROM ai_settings WHERE user_id = ?`, uid).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return on == 1, err
}

// SetAIEnabled switches AI on or off for the person.
func (s *Store) SetAIEnabled(ctx context.Context, uid int64, on bool) error {
	v := 0
	if on {
		v = 1
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO ai_settings (user_id, enabled, updated_at) VALUES (?, ?, ?)
ON CONFLICT(user_id) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at`, uid, v, Now())
	return err
}

// AIConsents lists the person's consents.
func (s *Store) AIConsents(ctx context.Context, uid int64) ([]AIConsent, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT client_id, client_name, provider, location, tiers, apps, min_group, created_at FROM ai_consents WHERE user_id = ? ORDER BY created_at`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AIConsent{}
	for rows.Next() {
		var c AIConsent
		var apps string
		if err := rows.Scan(&c.ClientID, &c.ClientName, &c.Provider, &c.Location, &c.Tiers, &apps, &c.MinGroup, &c.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(apps), &c.Apps)
		if c.Apps == nil {
			c.Apps = map[string]string{}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// AIConsent returns the consent for one connection (nil when there is none).
func (s *Store) AIConsent(ctx context.Context, uid int64, clientID string) (*AIConsent, error) {
	list, err := s.AIConsents(ctx, uid)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if c.ClientID == clientID {
			c := c
			return &c, nil
		}
	}
	return nil, nil
}

// SaveAIConsent stores (replaces) a consent; the connection no longer waits.
func (s *Store) SaveAIConsent(ctx context.Context, uid int64, c AIConsent) error {
	if c.CreatedAt == "" {
		c.CreatedAt = Now()
	}
	apps, _ := json.Marshal(c.Apps)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO ai_consents (user_id, client_id, client_name, provider, location, tiers, apps, min_group, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(user_id, client_id) DO UPDATE SET client_name = excluded.client_name, provider = excluded.provider, location = excluded.location, tiers = excluded.tiers,
  apps = excluded.apps, min_group = excluded.min_group, created_at = excluded.created_at`,
		uid, c.ClientID, c.ClientName, c.Provider, c.Location, c.Tiers, string(apps), c.MinGroup, c.CreatedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ai_pending WHERE user_id = ? AND client_id = ?`, uid, c.ClientID); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteAIConsent withdraws a consent.
func (s *Store) DeleteAIConsent(ctx context.Context, uid int64, clientID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM ai_consents WHERE user_id = ? AND client_id = ?`, uid, clientID)
	return err
}

// NoteAIPending records a connection that asked without a consent covering it.
func (s *Store) NoteAIPending(ctx context.Context, uid int64, clientID, name, why string) error {
	now := Now()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO ai_pending (user_id, client_id, client_name, why, asks, first_at, last_at) VALUES (?, ?, ?, ?, 1, ?, ?)
ON CONFLICT(user_id, client_id) DO UPDATE SET client_name = excluded.client_name, why = excluded.why, asks = asks + 1, last_at = excluded.last_at`, uid, clientID, name, why, now, now)
	return err
}

// AIPendingList lists the connections waiting for the person.
func (s *Store) AIPendingList(ctx context.Context, uid int64) ([]AIPending, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT client_id, client_name, why, asks, first_at, last_at FROM ai_pending WHERE user_id = ? ORDER BY last_at DESC`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AIPending{}
	for rows.Next() {
		var p AIPending
		if err := rows.Scan(&p.ClientID, &p.ClientName, &p.Why, &p.Asks, &p.FirstAt, &p.LastAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteAIPending forgets a waiting connection.
func (s *Store) DeleteAIPending(ctx context.Context, uid int64, clientID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM ai_pending WHERE user_id = ? AND client_id = ?`, uid, clientID)
	return err
}

// AddAILog records a question (the person's last 1000 are kept).
func (s *Store) AddAILog(ctx context.Context, uid int64, l AILog) error {
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO ai_log (user_id, at, client_id, client_name, tool, asked, outcome, mode, detail) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uid, Now(), l.ClientID, l.ClientName, l.Tool, l.Asked, l.Outcome, l.Mode, l.Detail); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM ai_log WHERE user_id = ? AND id <= (SELECT id FROM ai_log WHERE user_id = ? ORDER BY id DESC LIMIT 1 OFFSET 1000)`, uid, uid)
	return err
}

// AILogList is the person's latest questions, newest first.
func (s *Store) AILogList(ctx context.Context, uid int64, limit int) ([]AILog, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, at, client_id, client_name, tool, asked, outcome, mode, detail FROM ai_log WHERE user_id = ? ORDER BY id DESC LIMIT ?`, uid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AILog{}
	for rows.Next() {
		var l AILog
		if err := rows.Scan(&l.ID, &l.At, &l.ClientID, &l.ClientName, &l.Tool, &l.Asked, &l.Outcome, &l.Mode, &l.Detail); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
