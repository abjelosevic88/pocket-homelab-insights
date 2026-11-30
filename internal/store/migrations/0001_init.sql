CREATE TABLE users (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  email         TEXT NOT NULL UNIQUE,
  name          TEXT NOT NULL DEFAULT '',
  password_hash TEXT NOT NULL DEFAULT '',
  role          TEXT NOT NULL DEFAULT 'member',
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at    TEXT
);

CREATE TABLE sessions (
  id         TEXT PRIMARY KEY,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE api_tokens (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name         TEXT NOT NULL DEFAULT '',
  token_hash   TEXT NOT NULL UNIQUE,
  prefix       TEXT NOT NULL DEFAULT '',
  last_used_at TEXT,
  created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- Box-wide settings (title, setup flag); everything else is personal.
CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL DEFAULT ''
);

CREATE TABLE user_settings (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  key     TEXT NOT NULL,
  value   TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (user_id, key)
);

CREATE TABLE cache (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL DEFAULT '',
  fetched_at TEXT NOT NULL
);


-- ===== Pocket Insights =====
-- Durable state lives here; the pulled records live as Parquet snapshots in
-- the lake folder (DATA_DIR/lake/<user>/<app>/s<pull>/), derived and
-- replaceable. Every content row belongs to one person.

-- One connected app for one person. state is the last pull's outcome:
-- never | complete | missing (failed, cut short, unreachable, check failed)
-- | revoked (the link is off in Core). hidden = 1 keeps the app's data out
-- of every view until the restore gate (Core + a full pull) has run.
CREATE TABLE sources (
  user_id          INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  app              TEXT NOT NULL,
  state            TEXT NOT NULL DEFAULT 'never',
  detail           TEXT NOT NULL DEFAULT '',
  hidden           INTEGER NOT NULL DEFAULT 0,
  hidden_reason    TEXT NOT NULL DEFAULT '',
  snapshot_id      INTEGER,
  last_pull_at     TEXT NOT NULL DEFAULT '',
  last_complete_at TEXT NOT NULL DEFAULT '',
  next_pull_at     TEXT NOT NULL DEFAULT '',
  demo             INTEGER NOT NULL DEFAULT 0,  -- invented data (DEMO_DATA), needs no link
  PRIMARY KEY (user_id, app)
);

-- Every pull and how it ended.
CREATE TABLE pulls (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  app         TEXT NOT NULL,
  trigger     TEXT NOT NULL DEFAULT 'schedule',  -- schedule | manual | gate
  started_at  TEXT NOT NULL,
  finished_at TEXT NOT NULL DEFAULT '',
  state       TEXT NOT NULL DEFAULT 'running',   -- running | complete | missing | revoked
  reason      TEXT NOT NULL DEFAULT '',
  bytes       INTEGER NOT NULL DEFAULT 0,
  records     INTEGER NOT NULL DEFAULT 0,
  dropped     INTEGER NOT NULL DEFAULT 0,        -- records whose fields were all dropped at intake
  truncated   INTEGER NOT NULL DEFAULT 0,
  date_min    TEXT NOT NULL DEFAULT '',
  date_max    TEXT NOT NULL DEFAULT '',
  schema      TEXT NOT NULL DEFAULT '',
  snapshot_id INTEGER
);
CREATE INDEX pulls_user_app ON pulls(user_id, app, id);

-- A published snapshot: one folder of Parquet files, made atomically.
CREATE TABLE snapshots (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  app          TEXT NOT NULL,
  pull_id      INTEGER NOT NULL,
  day          TEXT NOT NULL,              -- the date it was taken (local)
  dir          TEXT NOT NULL,              -- relative to the lake folder
  records      INTEGER NOT NULL DEFAULT 0,
  date_min     TEXT NOT NULL DEFAULT '',
  date_max     TEXT NOT NULL DEFAULT '',
  schema       TEXT NOT NULL DEFAULT '',
  published_at TEXT NOT NULL,
  compacted_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX snapshots_user_app ON snapshots(user_id, app, id);

-- The record ids in each person's latest complete pull of an app: the next
-- complete pull compares against it to find deletions.
CREATE TABLE inventory (
  user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  app       TEXT NOT NULL,
  record_id TEXT NOT NULL,
  PRIMARY KEY (user_id, app, record_id)
);

-- A record that no longer exists in its app. It is hidden at once from every
-- snapshot (reads filter it out) and physically removed from old Parquet
-- files by the next compaction (compacted_at).
CREATE TABLE tombstones (
  user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  app          TEXT NOT NULL,
  record_id    TEXT NOT NULL,
  deleted_at   TEXT NOT NULL,
  reason       TEXT NOT NULL DEFAULT 'deleted',  -- deleted | gate
  compacted_at TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (user_id, app, record_id)
);

-- The person's answer to a possible duplicate: "same" (one record, counted
-- once) or "separate" (two real costs). Applied again on every rebuild.
CREATE TABLE decisions (
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  pair       TEXT NOT NULL,          -- "<app>:<id>|<app>:<id>", sorted
  outcome    TEXT NOT NULL,          -- same | separate
  decided_at TEXT NOT NULL,
  PRIMARY KEY (user_id, pair)
);

-- What actually crossed the link on the last pull of an app: every field
-- path seen, how often, the longest value, and anything that looked like
-- file contents or a message body. Stage 0's "inspect what is sent".
CREATE TABLE inspections (
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  app        TEXT NOT NULL,
  pull_id    INTEGER NOT NULL,
  at         TEXT NOT NULL,
  verdict    TEXT NOT NULL,          -- clean | forbidden
  report     TEXT NOT NULL,          -- JSON
  PRIMARY KEY (user_id, app)
);

-- Notices for the person: a failed check, a cut-short pull, a link switched
-- off and what was deleted because of it.
CREATE TABLE notices (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  app        TEXT NOT NULL DEFAULT '',
  kind       TEXT NOT NULL,          -- check | cut_short | revoked | gate | deleted
  text       TEXT NOT NULL,
  created_at TEXT NOT NULL,
  read_at    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX notices_user ON notices(user_id, id);
