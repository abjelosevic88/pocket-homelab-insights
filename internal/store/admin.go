package store

import (
	"context"
	"strings"
)

// AdminShare is a Money category a person shares with the admins' homelab view.
type AdminShare struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"-"`
	Category  string `json:"category"`
	CreatedAt string `json:"created_at"`
	// filled for the admin view
	UserName string `json:"user_name,omitempty"`
}

// AdminShares lists a person's shares (uid > 0) or everyone's (uid 0).
func (s *Store) AdminShares(ctx context.Context, uid int64) ([]AdminShare, error) {
	q := `SELECT a.id, a.user_id, a.category, a.created_at, COALESCE(NULLIF(u.name, ''), 'someone') FROM admin_shares a JOIN users u ON u.id = a.user_id`
	args := []any{}
	if uid > 0 {
		q += ` WHERE a.user_id = ?`
		args = append(args, uid)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY a.user_id, a.category`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminShare{}
	for rows.Next() {
		var a AdminShare
		if err := rows.Scan(&a.ID, &a.UserID, &a.Category, &a.CreatedAt, &a.UserName); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SetAdminShares makes a person's shares exactly these categories and
// returns the ids of the shares removed.
func (s *Store) SetAdminShares(ctx context.Context, uid int64, cats []string) ([]int64, error) {
	want := map[string]bool{}
	for _, c := range cats {
		if c = strings.TrimSpace(c); c != "" && len(c) <= 200 {
			want[c] = true
		}
	}
	have, err := s.AdminShares(ctx, uid)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	removed := []int64{}
	for _, h := range have {
		if want[h.Category] {
			delete(want, h.Category)
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM admin_shares WHERE id = ?`, h.ID); err != nil {
			return nil, err
		}
		removed = append(removed, h.ID)
	}
	for c := range want {
		if _, err := tx.ExecContext(ctx, `INSERT INTO admin_shares (user_id, category, created_at) VALUES (?, ?, ?)`, uid, c, Now()); err != nil {
			return nil, err
		}
	}
	return removed, tx.Commit()
}

// DropAdminShares deletes a person's shares (uid > 0) or everyone's (0) and
// returns their ids.
func (s *Store) DropAdminShares(ctx context.Context, uid int64) ([]int64, error) {
	have, err := s.AdminShares(ctx, uid)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, h := range have {
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM admin_shares WHERE id = ?`, h.ID); err != nil {
			return nil, err
		}
		ids = append(ids, h.ID)
	}
	return ids, nil
}
