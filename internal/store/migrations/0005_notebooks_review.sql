-- ===== Stage 5: notebooks, the weekly review, the data quality loop =====

-- A person's notebook: cells of SQL (run on the server, in the person's own
-- read-only sandbox), charts of a SQL cell's result, and text. Only the
-- cells are kept; results are computed again on every run, so there is no
-- cached result to delete when a link goes off.
CREATE TABLE notebooks (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  title      TEXT NOT NULL DEFAULT '',
  cells      TEXT NOT NULL DEFAULT '[]',   -- JSON: [{id, type: sql|chart|text, source, chart}]
  pinned     INTEGER NOT NULL DEFAULT 0,   -- shown with the views
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX notebooks_user ON notebooks(user_id, id);

-- A recurring output the person approved: what (kind), where to (the
-- destination app, through its Core link), when (schedule), and the apps
-- it may read, each with its tier at approval. A wider scope (an app not
-- listed, a tier loosened since) is not sent until the person approves
-- again. No row = never sent.
CREATE TABLE outputs (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind        TEXT NOT NULL,                -- weekly_review
  dest_app    TEXT NOT NULL,                -- notes
  schedule    TEXT NOT NULL,                -- "sun 18:00"
  apps        TEXT NOT NULL DEFAULT '{}',   -- {"money":"A", ...}
  enabled     INTEGER NOT NULL DEFAULT 1,
  approved_at TEXT NOT NULL,
  next_at     TEXT NOT NULL DEFAULT '',
  UNIQUE (user_id, kind, dest_app)
);

-- Every time Insights wrote something into another app (or tried to): what,
-- where it landed (so the person can delete it there), which apps' data it
-- carried and at what tier. A link switched off lists these.
CREATE TABLE output_sends (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  output_id INTEGER NOT NULL,
  kind      TEXT NOT NULL,
  dest_app  TEXT NOT NULL,
  period    TEXT NOT NULL,                  -- the last day it covers (YYYY-MM-DD)
  trigger   TEXT NOT NULL,                  -- schedule | manual
  at        TEXT NOT NULL,
  state     TEXT NOT NULL,                  -- sent | failed | skipped
  title     TEXT NOT NULL DEFAULT '',
  item_id   TEXT NOT NULL DEFAULT '',
  url       TEXT NOT NULL DEFAULT '',
  apps      TEXT NOT NULL DEFAULT '[]',     -- the apps whose data it carried
  tier      TEXT NOT NULL DEFAULT '',
  detail    TEXT NOT NULL DEFAULT '',
  attempts  INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX output_sends_user ON output_sends(user_id, id);
