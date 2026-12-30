-- holyarrs:foreign-key-rebuild
-- Books. A book is one Title with one Item. Its ebook and its audiobook are
-- Versions of that Title, so each has its own Pick rules, folder and Slot.
-- The checks can only be widened by building the tables again; every row,
-- column, index and trigger is kept.
-- metadata_source becomes a pattern, so a new source needs no other rebuild.

CREATE TABLE titles_new (
    id                INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL, created_by TEXT NOT NULL,
    updated_at TEXT NOT NULL, updated_by TEXT NOT NULL,
    kind              TEXT NOT NULL CHECK (kind IN ('movie', 'show', 'artist', 'book')),
    name              TEXT NOT NULL,
    sort_name         TEXT NOT NULL,
    original_name     TEXT,
    year              INTEGER,
    overview          TEXT,
    original_language TEXT,
    aliases           TEXT NOT NULL DEFAULT '[]',
    source_ids        TEXT NOT NULL DEFAULT '{}',
    metadata_source   TEXT NOT NULL CHECK (length(metadata_source) BETWEEN 2 AND 31 AND metadata_source GLOB '[a-z]*' AND metadata_source NOT GLOB '*[^a-z0-9-]*'),
    episode_order     TEXT CHECK (episode_order IN ('aired', 'absolute', 'dvd', 'daily', 'provider_alt')),
    keep_up_to_date   INTEGER NOT NULL DEFAULT 1,
    new_parts_policy  TEXT NOT NULL DEFAULT 'all' CHECK (new_parts_policy IN ('all', 'future_only', 'none')),
    release_gate      TEXT NOT NULL DEFAULT 'released' CHECK (release_gate IN ('announced', 'in_cinemas', 'released')),
    gate_delay_days   INTEGER NOT NULL DEFAULT 0,
    music_types       TEXT NOT NULL DEFAULT '[]',
    why_added         TEXT NOT NULL CHECK (why_added IN ('by_hand', 'list', 'series_follow', 'author_follow', 'ask', 'import', 'migration')),
    artwork           TEXT NOT NULL DEFAULT '[]',
    refreshed_at      TEXT,
    status            TEXT NOT NULL DEFAULT 'announced' CHECK (status IN ('announced', 'running', 'ended', 'released')),
    state             TEXT NOT NULL DEFAULT 'added' CHECK (state IN ('added', 'looked_up', 'active', 'removed', 'lookup_failed')),
    cinema_date TEXT,
    digital_date TEXT,
    physical_date TEXT,
    gate_driver TEXT NOT NULL DEFAULT 'none' CHECK (gate_driver IN ('announced', 'cinema', 'digital', 'physical', 'cinema_plus_90', 'none')),
    gate_opens_at TEXT,
    dropped_at TEXT,
    network TEXT,
    air_time TEXT,
    time_zone TEXT,
    album_choice TEXT CHECK (album_choice IS NULL OR album_choice IN ('all', 'future', 'missing', 'latest', 'first', 'none')),
    music_secondary TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(music_secondary)),
    music_statuses TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(music_statuses)),
    artist_type TEXT,
    disambiguation TEXT,
    backdrop TEXT NOT NULL DEFAULT '',
    logo TEXT NOT NULL DEFAULT '',
    genres TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(genres)),
    runtime_minutes INTEGER NOT NULL DEFAULT 0,
    rating TEXT NOT NULL DEFAULT '',
    people TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(people)),
    future_from TEXT,
    studio TEXT NOT NULL DEFAULT '',
    directors TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(directors)),
    tags TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags)),
    score REAL,
    votes INTEGER NOT NULL DEFAULT 0,
    episode_group_id TEXT,
    pack_window INTEGER NOT NULL DEFAULT 0,
    seasons_differ INTEGER NOT NULL DEFAULT 0,
    imdb_rating REAL,
    imdb_votes INTEGER NOT NULL DEFAULT 0,
    rotten_tomatoes INTEGER,
    metacritic INTEGER,
    omdb_checked_at TEXT,
    trakt_rating REAL,
    trakt_votes INTEGER NOT NULL DEFAULT 0,
    trakt_checked_at TEXT,
    poster_url TEXT NOT NULL DEFAULT '',
    keep INTEGER NOT NULL DEFAULT 0 CHECK (keep IN (0, 1)),
    season_choice TEXT CHECK (season_choice IS NULL OR season_choice IN ('all', 'future', 'latest', 'pilot', 'none')),
    provider_name TEXT,
    custom_name TEXT,
    season_folders TEXT NOT NULL DEFAULT '',
    search_words TEXT NOT NULL DEFAULT '[]',
    search_added TEXT NOT NULL DEFAULT '[]'
);
INSERT INTO titles_new (
    id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, original_name, year, overview,
    original_language, aliases, source_ids, metadata_source, episode_order, keep_up_to_date,
    new_parts_policy, release_gate, gate_delay_days, music_types, why_added, artwork, refreshed_at, status,
    state, cinema_date, digital_date, physical_date, gate_driver, gate_opens_at, dropped_at, network,
    air_time, time_zone, album_choice, music_secondary, music_statuses, artist_type, disambiguation,
    backdrop, logo, genres, runtime_minutes, rating, people, future_from, studio, directors, tags, score,
    votes, episode_group_id, pack_window, seasons_differ, imdb_rating, imdb_votes, rotten_tomatoes,
    metacritic, omdb_checked_at, trakt_rating, trakt_votes, trakt_checked_at, poster_url, keep,
    season_choice, provider_name, custom_name, season_folders, search_words, search_added
)
SELECT
    id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, original_name, year, overview,
    original_language, aliases, source_ids, metadata_source, episode_order, keep_up_to_date,
    new_parts_policy, release_gate, gate_delay_days, music_types, why_added, artwork, refreshed_at, status,
    state, cinema_date, digital_date, physical_date, gate_driver, gate_opens_at, dropped_at, network,
    air_time, time_zone, album_choice, music_secondary, music_statuses, artist_type, disambiguation,
    backdrop, logo, genres, runtime_minutes, rating, people, future_from, studio, directors, tags, score,
    votes, episode_group_id, pack_window, seasons_differ, imdb_rating, imdb_votes, rotten_tomatoes,
    metacritic, omdb_checked_at, trakt_rating, trakt_votes, trakt_checked_at, poster_url, keep,
    season_choice, provider_name, custom_name, season_folders, search_words, search_added
FROM titles ORDER BY id;
DROP TABLE titles;
ALTER TABLE titles_new RENAME TO titles;
CREATE INDEX titles_name ON titles(sort_name);
CREATE INDEX titles_kind ON titles(kind, state);
CREATE INDEX titles_created ON titles(created_at, id);
CREATE INDEX titles_tmdb ON titles(json_extract(source_ids, '$.tmdb'));
CREATE INDEX titles_tvdb ON titles(json_extract(source_ids, '$.tvdb'));
CREATE INDEX titles_imdb ON titles(json_extract(source_ids, '$.imdb'));
CREATE INDEX titles_tvmaze ON titles(json_extract(source_ids, '$.tvmaze'));
CREATE INDEX titles_musicbrainz ON titles(json_extract(source_ids, '$.musicbrainz'));
CREATE INDEX titles_cinema_date ON titles(cinema_date) WHERE cinema_date IS NOT NULL;
CREATE INDEX titles_digital_date ON titles(digital_date) WHERE digital_date IS NOT NULL;
CREATE INDEX titles_physical_date ON titles(physical_date) WHERE physical_date IS NOT NULL;
CREATE TRIGGER title_search_delete AFTER DELETE ON titles BEGIN
    DELETE FROM title_search WHERE rowid = old.id;
END;
CREATE TRIGGER title_search_insert AFTER INSERT ON titles BEGIN
    INSERT INTO title_search(rowid, name, sort_name, aliases, year)
    VALUES (new.id, new.name, new.sort_name,
        trim(coalesce(new.original_name, '') || ' ' || coalesce((SELECT group_concat(value, ' ') FROM json_each(new.aliases)), '')), new.year);
END;
CREATE TRIGGER title_search_update AFTER UPDATE OF id, name, sort_name, aliases, year, original_name, provider_name, custom_name ON titles
WHEN old.id IS NOT new.id OR old.name IS NOT new.name OR old.sort_name IS NOT new.sort_name
    OR old.aliases IS NOT new.aliases OR old.year IS NOT new.year OR old.original_name IS NOT new.original_name
    OR ((old.custom_name IS NOT NULL OR new.custom_name IS NOT NULL) AND (old.custom_name IS NOT new.custom_name OR old.provider_name IS NOT new.provider_name))
BEGIN
    UPDATE title_search SET rowid = new.id, name = new.name, sort_name = new.sort_name,
        aliases = trim(coalesce(new.original_name, '') || ' '
            || CASE WHEN new.custom_name IS NOT NULL THEN coalesce(new.provider_name, '') || ' ' ELSE '' END
            || coalesce((SELECT group_concat(value, ' ') FROM json_each(new.aliases)), '')), year = new.year
    WHERE rowid = old.id;
END;
CREATE TRIGGER media_artwork_keeps_backdrop AFTER UPDATE OF backdrop ON titles
WHEN EXISTS (SELECT 1 FROM media_artwork WHERE title_id = new.id AND kind = 'backdrop' AND pinned = 1
    AND '/api/v1/artwork/' || name != new.backdrop)
BEGIN
    UPDATE titles SET backdrop = (SELECT '/api/v1/artwork/' || name FROM media_artwork
        WHERE title_id = new.id AND kind = 'backdrop' AND pinned = 1 LIMIT 1) WHERE id = new.id;
END;

CREATE TABLE items_new (
    id               INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL, created_by TEXT NOT NULL,
    updated_at TEXT NOT NULL, updated_by TEXT NOT NULL,
    title_id         INTEGER NOT NULL REFERENCES titles(id) ON DELETE CASCADE,
    part_id          INTEGER REFERENCES parts(id) ON DELETE CASCADE,
    kind             TEXT NOT NULL CHECK (kind IN ('movie', 'episode', 'track', 'book')),
    numbers          TEXT NOT NULL DEFAULT '{}',
    name             TEXT,
    air_date         TEXT,
    runtime          INTEGER,
    keep_up_to_date  INTEGER NOT NULL DEFAULT 1,
    last_searched_at TEXT,
    recording_id     TEXT,
    air_day TEXT,
    source_ids TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(source_ids)),
    dropped_at TEXT,
    length_ms INTEGER,
    still TEXT NOT NULL DEFAULT '',
    air_timed INTEGER NOT NULL DEFAULT 0 CHECK (air_timed IN (0, 1))
);
INSERT INTO items_new (
    id, created_at, created_by, updated_at, updated_by, title_id, part_id, kind, numbers, name, air_date,
    runtime, keep_up_to_date, last_searched_at, recording_id, air_day, source_ids, dropped_at, length_ms,
    still, air_timed
)
SELECT
    id, created_at, created_by, updated_at, updated_by, title_id, part_id, kind, numbers, name, air_date,
    runtime, keep_up_to_date, last_searched_at, recording_id, air_day, source_ids, dropped_at, length_ms,
    still, air_timed
FROM items ORDER BY id;
DROP TABLE items;
ALTER TABLE items_new RENAME TO items;
CREATE INDEX items_title ON items(title_id);
CREATE UNIQUE INDEX items_episode ON items(title_id, json_extract(numbers, '$.season'), json_extract(numbers, '$.episode')) WHERE kind = 'episode';
CREATE INDEX items_part ON items(part_id);
CREATE INDEX items_air ON items(air_date) WHERE kind = 'episode';
CREATE INDEX items_recording ON items(recording_id) WHERE kind = 'track';
CREATE UNIQUE INDEX items_book ON items(title_id) WHERE kind = 'book';

CREATE TABLE library_folders_new (
    id                    INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL, created_by TEXT NOT NULL,
    updated_at TEXT NOT NULL, updated_by TEXT NOT NULL,
    path                  TEXT NOT NULL UNIQUE,
    kind                  TEXT NOT NULL CHECK (kind IN ('movie', 'show', 'music', 'book')),
    label                 TEXT NOT NULL,
    default_pick_rules_id INTEGER REFERENCES pick_rules(id),
    free_space            INTEGER NOT NULL DEFAULT 0,
    health                TEXT NOT NULL DEFAULT 'unknown' CHECK (health IN ('ok', 'missing', 'read_only', 'no_hardlink', 'unknown')),
    health_checked_at     TEXT,
    same_disk_as          TEXT NOT NULL DEFAULT '[]',
    health_reason TEXT NOT NULL DEFAULT '',
    copies_expected INTEGER NOT NULL DEFAULT 0,
    new_title_tags TEXT NOT NULL DEFAULT '[]',
    only_tagged_sources INTEGER NOT NULL DEFAULT 0,
    new_title_audio TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(new_title_audio)),
    look_only INTEGER NOT NULL DEFAULT 0,
    flat INTEGER NOT NULL DEFAULT 0,
    stand_in INTEGER NOT NULL DEFAULT 0,
    process_recipe TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(process_recipe)),
    marker TEXT NOT NULL DEFAULT ''
);
INSERT INTO library_folders_new (
    id, created_at, created_by, updated_at, updated_by, path, kind, label, default_pick_rules_id, free_space,
    health, health_checked_at, same_disk_as, health_reason, copies_expected, new_title_tags,
    only_tagged_sources, new_title_audio, look_only, flat, stand_in, process_recipe, marker
)
SELECT
    id, created_at, created_by, updated_at, updated_by, path, kind, label, default_pick_rules_id, free_space,
    health, health_checked_at, same_disk_as, health_reason, copies_expected, new_title_tags,
    only_tagged_sources, new_title_audio, look_only, flat, stand_in, process_recipe, marker
FROM library_folders ORDER BY id;
DROP TABLE library_folders;
ALTER TABLE library_folders_new RENAME TO library_folders;

-- One published edition of a book in one format; for an audiobook that is
-- one narration. source_id is the metadata source's name and its own id, as
-- on movie_collections, and NULL when only the files are known. The release
-- date is kept as on parts. One recording can have several ASINs. abridged is
-- NULL when it is not stated, which does not mean unabridged. production says
-- how an audiobook was made, such as full_cast, and is empty when not stated;
-- it is a pattern like metadata_source, with an underscore between words.
CREATE TABLE book_editions (
    id                     INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL, created_by TEXT NOT NULL,
    updated_at TEXT NOT NULL, updated_by TEXT NOT NULL,
    title_id               INTEGER NOT NULL REFERENCES titles(id) ON DELETE CASCADE,
    format                 TEXT NOT NULL CHECK (format IN ('ebook', 'audiobook')),
    source_id              TEXT,
    name                   TEXT NOT NULL,
    language               TEXT NOT NULL DEFAULT '',
    release_date           TEXT,
    release_date_precision TEXT CHECK (release_date_precision IN ('day', 'month', 'year')),
    isbns                  TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(isbns)),
    asins                  TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(asins)),
    narrators              TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(narrators)),
    abridged               INTEGER CHECK (abridged IN (0, 1)),
    production             TEXT NOT NULL DEFAULT '' CHECK (production = '' OR (length(production) BETWEEN 2 AND 31 AND production GLOB '[a-z]*' AND production NOT GLOB '*[^a-z0-9_-]*')),
    length_ms              INTEGER,
    dropped_at             TEXT,
    UNIQUE (title_id, source_id)
);

-- What a book's Version holds, and the edition picked for it (NULL: any
-- edition in that format).
ALTER TABLE versions ADD COLUMN book_format TEXT NOT NULL DEFAULT '' CHECK (book_format IN ('', 'ebook', 'audiobook'));
ALTER TABLE versions ADD COLUMN book_edition_id INTEGER REFERENCES book_editions(id) ON DELETE SET NULL;
CREATE INDEX versions_book_edition ON versions(book_edition_id) WHERE book_edition_id IS NOT NULL;

CREATE TABLE book_authors (
    id        INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL, created_by TEXT NOT NULL,
    updated_at TEXT NOT NULL, updated_by TEXT NOT NULL,
    source_id TEXT UNIQUE,
    name      TEXT NOT NULL,
    sort_name TEXT NOT NULL
);
CREATE INDEX book_authors_name ON book_authors(sort_name);

-- position is the order of the names on the cover.
CREATE TABLE book_author_titles (
    author_id INTEGER NOT NULL REFERENCES book_authors(id) ON DELETE CASCADE,
    title_id  INTEGER NOT NULL REFERENCES titles(id) ON DELETE CASCADE,
    position  INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (author_id, title_id)
);
CREATE INDEX book_author_titles_title ON book_author_titles(title_id);

CREATE TABLE book_series (
    id        INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL, created_by TEXT NOT NULL,
    updated_at TEXT NOT NULL, updated_by TEXT NOT NULL,
    source_id TEXT UNIQUE,
    name      TEXT NOT NULL
);

-- position is shown as written (1.5, 1-3) and sort_position orders it, NULL
-- when the book has no number in the series. is_main marks the one series
-- used in folder and file names.
CREATE TABLE book_series_titles (
    series_id     INTEGER NOT NULL REFERENCES book_series(id) ON DELETE CASCADE,
    title_id      INTEGER NOT NULL REFERENCES titles(id) ON DELETE CASCADE,
    position      TEXT NOT NULL DEFAULT '',
    sort_position REAL,
    is_main       INTEGER NOT NULL DEFAULT 0 CHECK (is_main IN (0, 1)),
    PRIMARY KEY (series_id, title_id)
);
CREATE INDEX book_series_titles_title ON book_series_titles(title_id);
CREATE UNIQUE INDEX book_series_titles_main ON book_series_titles(title_id) WHERE is_main = 1;
