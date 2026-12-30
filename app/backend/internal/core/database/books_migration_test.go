package database

import (
	"database/sql"
	"reflect"
	"strings"
	"testing"
)

// booksStep is the migration that lets titles, items and Library folders be
// books, and beforeBooks the last one before it.
const booksStep, beforeBooks = 339, 338

// booksLibrary is a movie, a show and an artist with what hangs on them.
// Every column of the rebuilt tables holds something other than its default
// in some row, so a column the step forgets to copy shows.
var booksLibrary = []string{
	`INSERT INTO library_folders (id, path, kind, label, created_at, created_by, updated_at, updated_by) VALUES
		(1, '/movies', 'movie', 'Movies', ` + slotIDsMeta + `), (2, '/shows', 'show', 'Shows', ` + slotIDsMeta + `), (5, '/music', 'music', 'Music', ` + slotIDsMeta + `)`,
	`UPDATE library_folders SET default_pick_rules_id = (SELECT min(id) FROM pick_rules), free_space = 77, health = 'read_only', health_checked_at = 'checked',
		same_disk_as = '[1]', health_reason = 'why', copies_expected = 1, new_title_tags = '["kids"]', only_tagged_sources = 2, new_title_audio = '["fr"]',
		look_only = 3, flat = 4, stand_in = 5, process_recipe = '{"keep_audio":true}', marker = 'mark' WHERE id = 2`,
	`INSERT INTO titles (id, kind, name, sort_name, metadata_source, why_added, created_at, created_by, updated_at, updated_by) VALUES
		(1, 'movie', 'A Film', 'Film, A', 'tmdb', 'by_hand', ` + slotIDsMeta + `), (4, 'show', 'The Show', 'Show, The', 'tvdb', 'series_follow', ` + slotIDsMeta + `),
		(9, 'artist', 'Some Band', 'Band, Some', 'musicbrainz', 'import', ` + slotIDsMeta + `)`,
	`UPDATE titles SET original_name = 'Die Serie', year = 2010, overview = 'about', original_language = 'de', aliases = '["Serial"]', source_ids = '{"tvdb":"70"}',
		episode_order = 'dvd', keep_up_to_date = 0, new_parts_policy = 'future_only', release_gate = 'in_cinemas', gate_delay_days = 3, music_types = '["album"]',
		artwork = '["poster.jpg"]', refreshed_at = 'refreshed', status = 'ended', state = 'active', cinema_date = 'cinema', digital_date = 'digital',
		physical_date = 'physical', gate_driver = 'digital', gate_opens_at = 'opens', dropped_at = 'dropped', network = 'net', air_time = '20:15',
		time_zone = 'Europe/Berlin', album_choice = 'latest', music_secondary = '["live"]', music_statuses = '["official"]', artist_type = 'group',
		disambiguation = 'the other', backdrop = '/api/v1/artwork/wide.jpg', logo = 'logo.png', genres = '["Drama"]', runtime_minutes = 45, rating = 'TV-14',
		people = '["Ann"]', future_from = 'from', studio = 'studio', directors = '["Bo"]', tags = '["hd"]', score = 7.5, votes = 11, episode_group_id = 'group',
		pack_window = 6, seasons_differ = 1, imdb_rating = 8.1, imdb_votes = 12, rotten_tomatoes = 91, metacritic = 82, omdb_checked_at = 'omdb',
		trakt_rating = 6.4, trakt_votes = 13, trakt_checked_at = 'trakt', poster_url = 'http://poster', keep = 1, season_choice = 'pilot',
		provider_name = 'Serie', custom_name = 'The Show', season_folders = 'on', search_words = '["word"]', search_added = '["added"]' WHERE id = 4`,
	`INSERT INTO parts (id, title_id, kind, number, name, created_at, created_by, updated_at, updated_by) VALUES
		(3, 4, 'season', 1, 'Season 1', ` + slotIDsMeta + `), (6, 9, 'album', NULL, 'An Album', ` + slotIDsMeta + `)`,
	`INSERT INTO items (id, title_id, part_id, kind, created_at, created_by, updated_at, updated_by) VALUES
		(2, 1, NULL, 'movie', ` + slotIDsMeta + `), (7, 4, 3, 'episode', ` + slotIDsMeta + `), (8, 9, 6, 'track', ` + slotIDsMeta + `)`,
	`UPDATE items SET numbers = '{"season":1,"episode":2}', name = 'Pilot', air_date = 'aired', runtime = 44, keep_up_to_date = 0, last_searched_at = 'searched',
		recording_id = 'rec', air_day = 'day', source_ids = '{"tvdb":"71"}', dropped_at = 'gone', length_ms = 1234, still = 'still.jpg', air_timed = 1 WHERE id = 7`,
	`INSERT INTO versions (id, title_id, label, pick_rules_id, library_folder_id, folder_name, created_at, created_by, updated_at, updated_by)
		SELECT t.id, t.id, 'HD', (SELECT min(id) FROM pick_rules), f.id, t.name, ` + slotIDsMeta + `
		FROM titles t JOIN library_folders f ON f.kind = iif(t.kind = 'artist', 'music', t.kind)`,
	`INSERT INTO slots (item_id, version_id, state, created_at, created_by, updated_at, updated_by) SELECT id, title_id, 'wanted', ` + slotIDsMeta + ` FROM items`,
	`INSERT INTO files (version_id, relative_path, added_at, origin, placed_by, created_at, created_by, updated_at, updated_by)
		SELECT id, 'file', 'a', 'imported', 'copy', ` + slotIDsMeta + ` FROM versions`,
	`INSERT INTO pick_rules_folders SELECT min(id), 'show', 2 FROM pick_rules`,
	`INSERT INTO users (id, name, role, password_hash, created_at, created_by, updated_at, updated_by) VALUES (1, 'u', 'member', '', ` + slotIDsMeta + `)`,
	`INSERT INTO follows (user_id, title_id, created_at) SELECT 1, id, 'a' FROM titles`,
	`INSERT INTO movie_collections (id, source_id, name) VALUES (1, 'tmdb:1', 'Films')`,
	`INSERT INTO movie_collection_titles VALUES (1, 1)`,
	`INSERT INTO media_servers (id, name, kind, url, created_at, created_by, updated_at, updated_by) VALUES (1, 'm', 'plex', '', ` + slotIDsMeta + `)`,
	`INSERT INTO media_artwork (media_server_id, rating_key, kind, title_id, mark, name, pinned, updated_at) VALUES (1, 'k', 'backdrop', 4, '', 'wide.jpg', 1, 'a')`,
}

// booksSchema is the text of every table, index and trigger by name, without
// the spaces and quotes a rebuild may change.
func booksSchema(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, r := range downloaderRows(t, db, "SELECT name, tbl_name || ':' || coalesce(sql, '') FROM sqlite_schema") {
		out[r[0].(string)] = strings.NewReplacer(" ", "", "\n", "", "\t", "", `"`, "").Replace(r[1].(string))
	}
	return out
}

// The step only widens checks and adds: every row, column, key, index and
// trigger there was before it is the same after it, in every table.
func TestBooksStepKeepsTheLibrary(t *testing.T) {
	dir := t.TempDir()
	old := openBooksLibrary(t, dir)
	for _, table := range []string{"titles", "items", "library_folders"} {
		for _, c := range downloaderRows(t, old.Read(), "SELECT name, coalesce(dflt_value, 'NULL') FROM pragma_table_info('"+table+"')") {
			if len(downloaderRows(t, old.Read(), "SELECT 1 FROM "+table+" WHERE "+c[0].(string)+" IS NOT "+c[1].(string))) == 0 {
				t.Errorf("%s.%s holds only its default here, so losing it would not show", table, c[0])
			}
		}
	}
	schema := booksSchema(t, old.Read())
	// The old columns by name: a table may gain some.
	reads, rows := map[string]string{}, map[string][][]any{}
	for _, r := range downloaderRows(t, old.Read(), `SELECT m.name, group_concat('"' || c.name || '"') FROM sqlite_schema m, pragma_table_info(m.name) c
		WHERE m.type = 'table' AND m.name NOT IN ('schema_migrations', 'migrate_snapshots') GROUP BY m.name`) {
		name := r[0].(string)
		reads[name] = "SELECT " + r[1].(string) + " FROM " + name
		rows[name] = downloaderRows(t, old.Read(), reads[name])
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir, Options{MainMigrations: upTo(t, booksStep)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for name, q := range reads {
		if got := downloaderRows(t, s.Read(), q); !reflect.DeepEqual(got, rows[name]) {
			t.Errorf("rows of %s changed:\nbefore %v\nafter  %v", name, rows[name], got)
		}
	}
	after := booksSchema(t, s.Read())
	wider := strings.NewReplacer(
		"'show','artist','book'", "'show','artist'",
		"'episode','track','book'", "'episode','track'",
		"'show','music','book'", "'show','music'",
		"'series_follow','author_follow'", "'series_follow'",
		"length(metadata_source)BETWEEN2AND31ANDmetadata_sourceGLOB'[a-z]*'ANDmetadata_sourceNOTGLOB'*[^a-z0-9-]*'",
		"metadata_sourceIN('tmdb','tvmaze','tvdb','musicbrainz','local')",
		",book_formatTEXTNOTNULLDEFAULT''CHECK(book_formatIN('','ebook','audiobook'))", "",
		",book_edition_idINTEGERREFERENCESbook_editions(id)ONDELETESETNULL", "",
	)
	for name, was := range schema {
		if now := wider.Replace(after[name]); now != was {
			t.Errorf("%s changed:\nbefore %s\nafter  %s", name, was, now)
		}
		delete(after, name)
	}
	for name, now := range after {
		if name != "items_book" && name != "versions_book_edition" && !strings.HasPrefix(now, "book_") {
			t.Errorf("the step also added %s: %s", name, now)
		}
	}
}

// After the step a book fits beside the rest, what was refused still is, and
// search, the pinned backdrop and removing a title still work.
func TestBooksFitAfterTheStep(t *testing.T) {
	dir := t.TempDir()
	old := openBooksLibrary(t, dir)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, Options{MainMigrations: upTo(t, booksStep)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	title := func(kind, source, why string) string {
		return `INSERT INTO titles (kind, name, sort_name, metadata_source, why_added, created_at, created_by, updated_at, updated_by)
			VALUES ('` + kind + `', 'A Novel', 'Novel, A', '` + source + `', '` + why + `', ` + slotIDsMeta + `)`
	}
	item := func(kind string) string {
		return `INSERT INTO items (title_id, kind, created_at, created_by, updated_at, updated_by) SELECT max(id), '` + kind + `', ` + slotIDsMeta + ` FROM titles`
	}
	folder := func(kind string) string {
		return `INSERT INTO library_folders (path, kind, label, created_at, created_by, updated_at, updated_by) VALUES ('/` + kind + `', '` + kind + `', 'x', ` + slotIDsMeta + `)`
	}
	for _, q := range []string{folder("book"), title("book", "a-book-source", "author_follow"), item("book")} {
		if err := booksExec(t, s, q); err != nil {
			t.Error(err)
		}
	}
	for want, qs := range map[string][]string{
		"CHECK": {folder("books"), item("chapter"), title("author", "local", "by_hand"), title("book", "Bad Source", "by_hand"), title("book", "", "by_hand"), title("book", "local", "author")},
		// A book has one Item.
		"UNIQUE": {item("book")},
	} {
		for _, q := range qs {
			if err := booksExec(t, s, q); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("want a %s refusal, got %v for %s", want, err, q)
			}
		}
	}

	if err := booksExec(t, s, `UPDATE titles SET name = 'Renamed Film' WHERE id = 1`, `UPDATE titles SET backdrop = 'other' WHERE id = 4`, `DELETE FROM files WHERE version_id = 9`, `DELETE FROM titles WHERE id = 9`); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]int64{
		`SELECT count(*) FROM title_search`:                                                                   3,
		`SELECT count(*) FROM title_search WHERE title_search MATCH 'novel'`:                                  1,
		`SELECT count(*) FROM title_search WHERE title_search MATCH 'renamed'`:                                1,
		`SELECT count(*) FROM titles WHERE backdrop = '/api/v1/artwork/wide.jpg'`:                             1,
		`SELECT (SELECT count(*) FROM parts) + (SELECT count(*) FROM slots) + (SELECT count(*) FROM follows)`: 1 + 2 + 2,
		`SELECT count(*) FROM items`:                                                                          3,
	} {
		if got := downloaderRows(t, s.Read(), q)[0][0]; got != want {
			t.Errorf("%s: %v, want %d", q, got, want)
		}
	}
}

// openBooksLibrary fills a new Library as it is before the step.
func openBooksLibrary(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir, Options{MainMigrations: upTo(t, beforeBooks)})
	if err != nil {
		t.Fatal(err)
	}
	if err := booksExec(t, s, booksLibrary...); err != nil {
		_ = s.Close()
		t.Fatal(err)
	}
	return s
}

// booksExec runs the statements in one write.
func booksExec(t *testing.T, s *Store, qs ...string) error {
	t.Helper()
	return s.Write(t.Context(), func(tx *sql.Tx) error {
		for _, q := range qs {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
}
