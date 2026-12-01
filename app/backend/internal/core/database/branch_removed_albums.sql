-- Keep a person's album removal across metadata refreshes.
ALTER TABLE parts ADD COLUMN user_removed INTEGER NOT NULL DEFAULT 0;
