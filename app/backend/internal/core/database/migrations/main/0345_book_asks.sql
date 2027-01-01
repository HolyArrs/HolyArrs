-- holyarrs:foreign-key-rebuild
-- Book requests per form (ebook or audiobook), per-person weekly book limit
-- and Never-add support for books.
-- asks and never_add are rebuilt to widen their kind checks; every row,
-- column and index is kept.

CREATE TABLE asks_new (
    id                INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL, created_by TEXT NOT NULL,
    updated_at TEXT NOT NULL, updated_by TEXT NOT NULL,
    kind              TEXT NOT NULL DEFAULT 'movie' CHECK (kind IN ('movie', 'show', 'artist', 'book')),
    tmdb_id           TEXT NOT NULL,
    name              TEXT NOT NULL,
    year              INTEGER,
    poster            TEXT NOT NULL DEFAULT '',
    state             TEXT NOT NULL CHECK (state IN ('asked', 'approved', 'turned_down', 'available')),
    title_id          INTEGER REFERENCES titles(id) ON DELETE SET NULL,
    asked_by          INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    asked_at          TEXT NOT NULL,
    decided_by        INTEGER REFERENCES users(id) ON DELETE SET NULL,
    decided_at        TEXT,
    note              TEXT NOT NULL DEFAULT '',
    auto_approved     INTEGER NOT NULL DEFAULT 0,
    available_at      TEXT,
    ref               TEXT NOT NULL DEFAULT '',
    source_ids        TEXT NOT NULL DEFAULT '{}',
    seasons           TEXT NOT NULL DEFAULT '[]',
    albums            TEXT NOT NULL DEFAULT '[]',
    future_only       INTEGER NOT NULL DEFAULT 0,
    episodes          TEXT NOT NULL DEFAULT '[]',
    four_k            INTEGER NOT NULL DEFAULT 0,
    quality           TEXT NOT NULL DEFAULT '',
    quality_name      TEXT NOT NULL DEFAULT '',
    quality_rules_id  INTEGER NOT NULL DEFAULT 0,
    quality_extra     INTEGER NOT NULL DEFAULT 0,
    via_plugin        TEXT,
    library_folder_id INTEGER REFERENCES library_folders(id) ON DELETE SET NULL,
    book_format       TEXT NOT NULL DEFAULT '' CHECK (book_format IN ('', 'ebook', 'audiobook'))
);

INSERT INTO asks_new (
    id, created_at, created_by, updated_at, updated_by, kind, tmdb_id, name, year, poster, state, title_id,
    asked_by, asked_at, decided_by, decided_at, note, auto_approved, available_at, ref, source_ids,
    seasons, albums, future_only, episodes, four_k, quality, quality_name, quality_rules_id, quality_extra,
    via_plugin, library_folder_id
)
SELECT
    id, created_at, created_by, updated_at, updated_by, kind, tmdb_id, name, year, poster, state, title_id,
    asked_by, asked_at, decided_by, decided_at, note, auto_approved, available_at, ref, source_ids,
    seasons, albums, future_only, episodes, four_k, quality, quality_name, quality_rules_id, quality_extra,
    via_plugin, library_folder_id
FROM asks ORDER BY id;

DROP TABLE asks;
ALTER TABLE asks_new RENAME TO asks;

CREATE UNIQUE INDEX asks_one_open ON asks(kind, tmdb_id, quality) WHERE state IN ('asked', 'approved') AND kind = 'movie';
CREATE UNIQUE INDEX asks_one_open_book ON asks(ref, book_format) WHERE state IN ('asked', 'approved') AND kind = 'book';
CREATE INDEX asks_state ON asks(state);
CREATE INDEX asks_title ON asks(title_id);
CREATE INDEX asks_library_folder_id ON asks(library_folder_id);

ALTER TABLE user_ask_settings ADD COLUMN books_per_week INTEGER CHECK (books_per_week IS NULL OR books_per_week BETWEEN 0 AND 1000);
ALTER TABLE user_ask_settings ADD COLUMN book_folder_id INTEGER;

CREATE TABLE never_add_new (
    id         INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL, created_by TEXT NOT NULL,
    updated_at TEXT NOT NULL, updated_by TEXT NOT NULL,
    kind       TEXT NOT NULL CHECK (kind IN ('movie', 'show', 'artist', 'book')),
    source_ids TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(source_ids)),
    name       TEXT NOT NULL,
    reason     TEXT NOT NULL DEFAULT ''
);

INSERT INTO never_add_new (id, created_at, created_by, updated_at, updated_by, kind, source_ids, name, reason)
SELECT id, created_at, created_by, updated_at, updated_by, kind, source_ids, name, reason
FROM never_add ORDER BY id;

DROP TABLE never_add;
ALTER TABLE never_add_new RENAME TO never_add;

CREATE INDEX never_add_tmdb ON never_add(json_extract(source_ids, '$.tmdb'));
CREATE INDEX never_add_book ON never_add(json_extract(source_ids, '$.holyarrs'));
