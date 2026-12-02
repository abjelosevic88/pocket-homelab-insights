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
