-- ===== Stage 8: the wider analyses =====

-- A person's settings of the wider analyses (plan 9.2 to 9.7): what an
-- analysis cannot know from the records, such as the minutes a flow saves
-- each time it runs. Keyed "<analysis>.<setting>" or, for a setting per
-- row, "<analysis>.<setting>.<row>". They go into every model run (as
-- state_meta "wide.<key>") and into its fingerprint, so a change rebuilds.
CREATE TABLE wide_settings (
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  key        TEXT NOT NULL,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (user_id, key)
);

-- An output's settings beyond the schedule and apps: for the analyses kept
-- in Pocket Tables, which analyses and the base and tables made for them.
ALTER TABLE outputs ADD COLUMN config TEXT NOT NULL DEFAULT '{}';

-- Every row Insights keeps in another app for an output (Pocket Tables):
-- the row's key in the analysis, its id there and a hash of what was sent,
-- so a sync changes only what changed and removes what is gone, and a link
-- switched off removes the rows that carried that app's data.
CREATE TABLE output_rows (
  user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  output_id INTEGER NOT NULL,
  part      TEXT NOT NULL,                 -- the analysis
  ref       TEXT NOT NULL,                 -- the row's key
  dest_id   TEXT NOT NULL,                 -- its id in the other app
  hash      TEXT NOT NULL,
  apps      TEXT NOT NULL DEFAULT '[]',    -- the apps whose data it carries
  at        TEXT NOT NULL,
  PRIMARY KEY (user_id, output_id, part, ref)
);
