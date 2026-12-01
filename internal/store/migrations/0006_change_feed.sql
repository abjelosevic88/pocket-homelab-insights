-- ===== Stage 6: only what changed =====

-- How each pull read the app: its full export, a full listing through the
-- change feed (with a complete inventory), or only what changed since the
-- last pull (deletions included).
ALTER TABLE pulls ADD COLUMN mode TEXT NOT NULL DEFAULT 'export';
