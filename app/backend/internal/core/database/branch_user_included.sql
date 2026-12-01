-- Keep a person's album include across metadata refreshes, past the artist's album kinds and statuses.
ALTER TABLE parts ADD COLUMN user_included INTEGER NOT NULL DEFAULT 0;
