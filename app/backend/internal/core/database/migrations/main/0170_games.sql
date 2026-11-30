-- Games (the games module): games looked up on IGDB or RAWG and kept for
-- one platform each, the Releases a search found for them, and the
-- Releases sent to a Downloader. Games are not Library titles and have no
-- Slots, so their downloads are followed here, not in downloads.
-- Create-only.
CREATE TABLE games (
    id             INTEGER PRIMARY KEY,
    source         TEXT NOT NULL CHECK (source IN ('igdb', 'rawg')),
    source_id      TEXT NOT NULL,
    name           TEXT NOT NULL,
    year           INTEGER,
    released       TEXT NOT NULL DEFAULT '',
    summary        TEXT NOT NULL DEFAULT '',
    cover_url      TEXT NOT NULL DEFAULT '',
    genres         TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(genres)),
    platforms      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(platforms)),
    platform       TEXT NOT NULL,
    state          TEXT NOT NULL DEFAULT 'wanted' CHECK (state IN ('wanted', 'downloading', 'have')),
    auto_search    INTEGER NOT NULL DEFAULT 1,
    folder         TEXT NOT NULL DEFAULT '',
    note           TEXT NOT NULL DEFAULT '',
    last_search_at TEXT,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL,
    UNIQUE (source, source_id, platform)
);
CREATE INDEX games_state ON games(state, auto_search);

CREATE TABLE game_releases (
    id          INTEGER PRIMARY KEY,
    game_id     INTEGER NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    source_id   INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    source_name TEXT NOT NULL DEFAULT '',
    name        TEXT NOT NULL,
    link_ref    TEXT NOT NULL,
    info_url    TEXT NOT NULL DEFAULT '',
    protocol    TEXT NOT NULL CHECK (protocol IN ('torrent', 'usenet')),
    size        INTEGER NOT NULL DEFAULT 0,
    seeders     INTEGER,
    peers       INTEGER,
    info_hash   TEXT NOT NULL DEFAULT '',
    published   TEXT,
    score       INTEGER NOT NULL DEFAULT 0,
    reasons     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(reasons)),
    refused     TEXT NOT NULL DEFAULT '',
    turned_down INTEGER NOT NULL DEFAULT 0,
    found_at    TEXT NOT NULL,
    UNIQUE (game_id, source_id, name)
);
CREATE INDEX game_releases_game ON game_releases(game_id);
CREATE INDEX game_releases_source ON game_releases(source_id);

CREATE TABLE game_downloads (
    id            INTEGER PRIMARY KEY,
    game_id       INTEGER NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    downloader_id INTEGER NOT NULL REFERENCES downloaders(id) ON DELETE CASCADE,
    external_id   TEXT NOT NULL,
    release_name  TEXT NOT NULL,
    protocol      TEXT NOT NULL CHECK (protocol IN ('torrent', 'usenet')),
    size          INTEGER NOT NULL DEFAULT 0,
    state         TEXT NOT NULL DEFAULT 'sent' CHECK (state IN ('sent', 'downloading', 'placing', 'placed', 'failed')),
    progress      REAL NOT NULL DEFAULT 0,
    detail        TEXT NOT NULL DEFAULT '',
    sent_at       TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    finished_at   TEXT
);
CREATE INDEX game_downloads_game ON game_downloads(game_id);
CREATE INDEX game_downloads_downloader ON game_downloads(downloader_id);
CREATE INDEX game_downloads_state ON game_downloads(state);
