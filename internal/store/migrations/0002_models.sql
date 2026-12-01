-- ===== Stage 2: models, counting rules, durable state =====

-- The privacy tier of each app for a person (A: AI may see details, B: AI
-- sees approved totals only, C: never leaves this box). No row = the app's
-- default. Every table, view and result carries the strictest tier of the
-- tables it reads. Vault and Wallet are never pulled and have no row.
CREATE TABLE app_tiers (
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  app        TEXT NOT NULL,
  tier       TEXT NOT NULL,            -- A | B | C
  updated_at TEXT NOT NULL,
  PRIMARY KEY (user_id, app)
);

-- The person's corrections: which Invoicing client a Pocket Time project is
-- for (Time keeps a client name, not an id). Applied on every rebuild.
CREATE TABLE project_clients (
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  project_id INTEGER NOT NULL,         -- Pocket Time project id
  client_id  INTEGER NOT NULL,         -- Pocket Invoicing client id (0 = not client work)
  decided_at TEXT NOT NULL,
  PRIMARY KEY (user_id, project_id)
);

-- One run of the built-in models for a person: the SQL steps in order, the
-- checks after each, and where the derived Parquet files are. The newest
-- run in state ok whose fingerprint matches the inputs is what views read;
-- any change to the inputs (a publish, a tombstone, a link switched off, a
-- correction) makes it out of date and it is built again.
CREATE TABLE model_runs (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  fingerprint TEXT NOT NULL,
  started_at  TEXT NOT NULL,
  finished_at TEXT NOT NULL DEFAULT '',
  state       TEXT NOT NULL DEFAULT 'running',  -- running | ok | failed
  dir         TEXT NOT NULL DEFAULT '',
  report      TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX model_runs_user ON model_runs(user_id, id);

-- Compact daily change lists: what each published pull added and removed
-- (counts, plus the first ids). Kept for a year; enough to see how records
-- move without keeping every daily snapshot.
CREATE TABLE changes (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  app         TEXT NOT NULL,
  pull_id     INTEGER NOT NULL,
  day         TEXT NOT NULL,
  added       INTEGER NOT NULL DEFAULT 0,
  deleted     INTEGER NOT NULL DEFAULT 0,
  total       INTEGER NOT NULL DEFAULT 0,
  added_ids   TEXT NOT NULL DEFAULT '[]',
  deleted_ids TEXT NOT NULL DEFAULT '[]',
  at          TEXT NOT NULL
);
CREATE INDEX changes_user ON changes(user_id, app, id);
