CREATE TABLE book_set_follows (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	kind TEXT NOT NULL CHECK (kind IN ('author', 'series')),
	source_id TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	auto_add INTEGER NOT NULL DEFAULT 0,
	formats TEXT NOT NULL DEFAULT '["ebook","audiobook"]',
	library_folder_id INTEGER NOT NULL DEFAULT 0,
	ebook_rules_id INTEGER NOT NULL DEFAULT 0,
	audiobook_rules_id INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	UNIQUE(user_id, kind, source_id)
);

CREATE INDEX book_set_follows_user ON book_set_follows(user_id, kind);
CREATE INDEX book_set_follows_kind_source ON book_set_follows(kind, source_id);

CREATE TABLE book_follows (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	book_id TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	PRIMARY KEY (user_id, book_id)
);

CREATE TABLE book_gate_notices (
	title_id INTEGER NOT NULL REFERENCES titles(id) ON DELETE CASCADE,
	book_format TEXT NOT NULL CHECK (book_format IN ('ebook', 'audiobook')),
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	sent_at TEXT NOT NULL,
	PRIMARY KEY (title_id, book_format, user_id)
);
