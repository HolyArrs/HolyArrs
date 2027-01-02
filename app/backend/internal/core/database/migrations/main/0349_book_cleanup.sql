-- Clean-up rules for books, ebooks and audiobooks.
CREATE TABLE cleanup_rules_new (
    id                INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL, created_by TEXT NOT NULL,
    updated_at TEXT NOT NULL, updated_by TEXT NOT NULL,
    name              TEXT NOT NULL,
    kind              TEXT NOT NULL CHECK (kind IN ('movie', 'show', 'book')),
    applies_to        TEXT NOT NULL DEFAULT 'titles' CHECK (applies_to IN ('titles', 'episodes', 'ebooks', 'audiobooks')),
    library_folder_id INTEGER REFERENCES library_folders(id) ON DELETE CASCADE,
    conditions        TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(conditions)),
    grace_days        INTEGER NOT NULL DEFAULT 14 CHECK (grace_days BETWEEN 0 AND 365),
    never_add         INTEGER NOT NULL DEFAULT 0 CHECK (never_add IN (0, 1)),
    plex_label        INTEGER NOT NULL DEFAULT 0 CHECK (plex_label IN (0, 1)),
    state             TEXT NOT NULL DEFAULT 'preview' CHECK (state IN ('preview', 'on', 'off')),
    previewed_at      TEXT
);
INSERT INTO cleanup_rules_new (id, created_at, created_by, updated_at, updated_by, name, kind, applies_to, library_folder_id, conditions, grace_days, never_add, plex_label, state, previewed_at)
SELECT id, created_at, created_by, updated_at, updated_by, name, kind, applies_to, library_folder_id, conditions, grace_days, never_add, plex_label, state, previewed_at FROM cleanup_rules;
DROP TABLE cleanup_rules;
ALTER TABLE cleanup_rules_new RENAME TO cleanup_rules;
CREATE INDEX cleanup_rules_folder ON cleanup_rules(library_folder_id);

CREATE TABLE cleanup_version_marks (
    version_id INTEGER PRIMARY KEY REFERENCES versions(id) ON DELETE CASCADE,
    title_id   INTEGER NOT NULL REFERENCES titles(id) ON DELETE CASCADE,
    rule_id    INTEGER NOT NULL REFERENCES cleanup_rules(id) ON DELETE CASCADE,
    why        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(why)),
    bytes      INTEGER NOT NULL DEFAULT 0,
    marked_at  TEXT NOT NULL,
    leaves_at  TEXT NOT NULL
);
CREATE INDEX cleanup_version_marks_rule ON cleanup_version_marks(rule_id);
CREATE INDEX cleanup_version_marks_title ON cleanup_version_marks(title_id);
