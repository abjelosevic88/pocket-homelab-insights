-- ===== Stage 4: Pocket AI tools, opt-in, consent per provider and scope =====

-- AI is off until the person switches it on. Nothing below is read by an
-- AI connection while this says off (no row = off).
CREATE TABLE ai_settings (
  user_id    INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  enabled    INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL
);

-- The person's consent for one AI connection (a Pocket Core MCP client:
-- Claude Code, Codex, Pocket AI…): which provider and where it runs, as the
-- person confirmed it, and the scope: which tiers and which apps (with each
-- app's tier at the time), and the smallest Tier B group. A connection whose
-- name changes, an app whose tier loosens, or a scope that would widen asks
-- again: the consent no longer covers it.
CREATE TABLE ai_consents (
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  client_id   TEXT NOT NULL,
  client_name TEXT NOT NULL,
  provider    TEXT NOT NULL,          -- who runs the model, as the person named it
  location    TEXT NOT NULL,          -- server (on this box) | outside (an outside provider)
  tiers       TEXT NOT NULL,          -- A | AB
  apps        TEXT NOT NULL,          -- JSON {app: tier at consent}
  min_group   INTEGER NOT NULL DEFAULT 5,
  created_at  TEXT NOT NULL,
  PRIMARY KEY (user_id, client_id)
);

-- AI connections that asked without a consent that covers them, so the
-- person can allow (or ignore) them by name.
CREATE TABLE ai_pending (
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  client_id   TEXT NOT NULL,
  client_name TEXT NOT NULL,
  why         TEXT NOT NULL,
  asks        INTEGER NOT NULL DEFAULT 1,
  first_at    TEXT NOT NULL,
  last_at     TEXT NOT NULL,
  PRIMARY KEY (user_id, client_id)
);

-- What each AI connection asked and what it got (never the numbers): the
-- person sees every question, answered or refused.
CREATE TABLE ai_log (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  at          TEXT NOT NULL,
  client_id   TEXT NOT NULL,
  client_name TEXT NOT NULL,
  tool        TEXT NOT NULL,          -- status | measure
  asked       TEXT NOT NULL,          -- the query, as asked
  outcome     TEXT NOT NULL,          -- answered | refused | unavailable
  mode        TEXT NOT NULL DEFAULT '', -- details | totals
  detail      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ai_log_user ON ai_log(user_id, id);
