-- ===== Stage 3: what each export costs =====

-- Per pull: how long the sending app took to start answering (it builds the
-- export), how long reading it through intake took, and how much the
-- snapshot takes on disk. Together with bytes and records, the export cost
-- of each connected app: whether it needs the "only what changed" feed.
ALTER TABLE pulls ADD COLUMN wait_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pulls ADD COLUMN read_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pulls ADD COLUMN stored_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pulls ADD COLUMN heap_bytes INTEGER NOT NULL DEFAULT 0;
