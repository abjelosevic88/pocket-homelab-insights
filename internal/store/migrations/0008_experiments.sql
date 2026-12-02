-- ===== Stage 8: self-experiments (plan 9.4) =====

-- A person's self-experiment: what they changed, the outcome they watch
-- (a column of the daily model step), and the days it ran: every day from
-- start to end (range), or every other day from start (alternate). The
-- baseline is the period given, else worked out (see wide.EvalExperiment).
-- Only the definition is kept; the comparison is made again on every read,
-- over the current model run.
CREATE TABLE experiments (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id        INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name           TEXT NOT NULL,
  change         TEXT NOT NULL DEFAULT '',
  outcome        TEXT NOT NULL,
  mode           TEXT NOT NULL DEFAULT 'range',  -- range | alternate
  start_date     TEXT NOT NULL,
  end_date       TEXT NOT NULL,
  baseline_start TEXT NOT NULL DEFAULT '',
  baseline_end   TEXT NOT NULL DEFAULT '',
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL
);
CREATE INDEX experiments_user ON experiments(user_id, id);
