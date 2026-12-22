ALTER TABLE downloads ADD COLUMN partial_tracks INTEGER NOT NULL DEFAULT 0 CHECK (partial_tracks IN (0, 1));
