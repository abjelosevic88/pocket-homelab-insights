-- ===== Stage 9: admin (plan 4b and 9.8) =====

-- A person's choice to share a Money category's monthly totals with the
-- admins' homelab view (hosting costs). Only the monthly totals of these
-- categories reach the admin store, and only while the share exists and the
-- person's Money link is on. Withdrawing deletes them there at once. A
-- restore deletes every share (a list kept in the backup is as old as it).
CREATE TABLE admin_shares (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  category   TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE (user_id, category)
);
