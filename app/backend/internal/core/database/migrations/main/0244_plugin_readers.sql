-- Who gets emails from plugins: people with an account, and other addresses.
-- A person's address is their own from My account, so address is empty for them.
-- left_at says that a reader switched it off, not the owner. AUTOINCREMENT so
-- a removed reader's id isn't handed to another one. Only a restored backup can
-- do that.
CREATE TABLE plugin_readers (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    address TEXT NOT NULL DEFAULT '',
    active  INTEGER NOT NULL DEFAULT 0 CHECK (active IN (0, 1)),
    left_at TEXT,
    CHECK ((user_id IS NULL) = (address != ''))
);
CREATE UNIQUE INDEX plugin_readers_address ON plugin_readers(address COLLATE NOCASE) WHERE user_id IS NULL;
