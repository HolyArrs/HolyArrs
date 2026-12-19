-- Theme songs saved beside movies and shows: one row per title HolyArrs
-- looked for a theme for. state: queued, saved (HolyArrs wrote path),
-- present (a theme.mp3 was already there), choose (more than one candidate
-- fits, a person picks), none (no usable audio found), failed.
-- candidates and links are JSON arrays kept for a person to review.
CREATE TABLE theme_songs (
    title_id   INTEGER PRIMARY KEY REFERENCES titles(id) ON DELETE CASCADE,
    state      TEXT NOT NULL CHECK (state IN ('queued', 'saved', 'present', 'choose', 'none', 'failed')),
    path       TEXT NOT NULL DEFAULT '',
    size       INTEGER NOT NULL DEFAULT 0,
    provider   TEXT NOT NULL DEFAULT '',
    source_url TEXT NOT NULL DEFAULT '',
    candidates TEXT NOT NULL DEFAULT '[]',
    links      TEXT NOT NULL DEFAULT '[]',
    note       TEXT NOT NULL DEFAULT '',
    tried_at   TEXT NOT NULL
);
