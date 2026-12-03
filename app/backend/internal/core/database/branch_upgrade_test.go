package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func TestBranchMigrationNumbersUpgrade(t *testing.T) {
	for _, test := range []struct {
		version  int
		deployed bool
	}{{163, false}, {164, false}, {166, false}, {167, false}, {164, true}} {
		version := test.version
		t.Run(fmt.Sprintf("%d/deployed=%t", version, test.deployed), func(t *testing.T) {
			legacy := fstest.MapFS{}
			err := fs.WalkDir(migrationsUpTo(t, 162), ".", func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !entry.IsDir() {
					body, err := fs.ReadFile(migrationsUpTo(t, 162), path)
					if err != nil {
						return err
					}
					legacy[path] = &fstest.MapFile{Data: body}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if test.deployed {
				delete(legacy, "0160_plugin_download_types.sql")
				legacy["0160_downloader_import_categories.sql"] = &fstest.MapFile{Data: []byte("-- Legacy branch used this number for imported categories.\n")}
			}
			latest, _ := SchemaVersions()
			current := migrationsUpTo(t, latest)
			for old, name := range map[string]string{
				"0163_after_import_type_categories.sql": "0164_after_import_type_categories.sql",
				"0164_show_pilot.sql":                   "0167_show_pilot.sql",
			} {
				if version == 163 && strings.HasPrefix(old, "0164") {
					continue
				}
				body := []byte(branchPilotSQL)
				if !strings.Contains(name, "show_pilot") {
					body, err = fs.ReadFile(current, name)
					if err != nil {
						t.Fatal(err)
					}
				}
				legacy[old] = &fstest.MapFile{Data: body}
			}
			if version >= 166 {
				for _, name := range []string{"0165_slot_keep_up_to_date.sql", "0166_user_opens_on.sql"} {
					body, err := fs.ReadFile(current, name)
					if err != nil {
						t.Fatal(err)
					}
					legacy[name] = &fstest.MapFile{Data: body}
				}
			}
			if version == 167 {
				legacy["0167_show_pilot.sql"] = &fstest.MapFile{Data: []byte(branchPilotSQL)}
			}
			dir := t.TempDir()
			s, err := Open(dir, Options{MainMigrations: legacy})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Write(context.Background(), func(tx *sql.Tx) error {
				for _, q := range []string{
					`INSERT INTO settings(grp,key,value,created_at,created_by,updated_at,updated_by) VALUES('this_app','branch_upgrade_test','preserved','t','{}','t','{}')`,
					`INSERT INTO downloaders(created_at,created_by,updated_at,updated_by,name,adapter,protocol,url,after_import_per_type,category_after_import_movies) VALUES('t','{}','t','{}','Saved client','qbittorrent','torrent','http://localhost',1,'saved-movies')`,
					`INSERT INTO titles(id,created_at,created_by,updated_at,updated_by,kind,name,sort_name,metadata_source,why_added,season_choice) VALUES(1,'t','{}','t','{}','show','Saved show','saved show','tmdb','by_hand','latest')`,
				} {
					if _, err := tx.Exec(q); err != nil {
						return err
					}
				}
				if version >= 164 {
					_, err := tx.Exec("UPDATE titles SET season_choice='pilot' WHERE id=1")
					return err
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(dir, Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var saved string
			if err := s.Read().QueryRow("SELECT value FROM settings WHERE key='branch_upgrade_test'").Scan(&saved); err != nil || saved != "preserved" {
				t.Fatalf("data lost: %q %v", saved, err)
			}

			var category, choice string
			var perType bool
			if err := s.Read().QueryRow("SELECT category_after_import_movies,after_import_per_type FROM downloaders WHERE name='Saved client'").Scan(&category, &perType); err != nil || category != "saved-movies" || !perType {
				t.Fatalf("category data lost: %q %v %v", category, perType, err)
			}
			wantChoice := "latest"
			if version >= 164 {
				wantChoice = "pilot"
			}
			if err := s.Read().QueryRow("SELECT season_choice FROM titles WHERE id=1").Scan(&choice); err != nil || choice != wantChoice {
				t.Fatalf("season choice changed: %q, want %q: %v", choice, wantChoice, err)
			}
			for _, table := range []string{"sources", "releases", "downloaders"} {
				var schema string
				if err := s.Read().QueryRow("SELECT sql FROM sqlite_master WHERE name=?", table).Scan(&schema); err != nil || !strings.Contains(schema, "length(protocol)") {
					t.Fatalf("missing upstream plugin types on %s: %v", table, err)
				}
			}
			for table, expected := range map[string]string{"subtitles": "transcribed", "titles": "pilot"} {
				var schema string
				if err := s.Read().QueryRow("SELECT sql FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&schema); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(schema, expected) {
					t.Fatalf("%s missing %s", table, expected)
				}
			}

			expected, err := loadMigrations(current)
			if err != nil {
				t.Fatal(err)
			}
			var count int
			if err := s.Read().QueryRow("SELECT count(*) FROM schema_migrations").Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != len(expected) {
				t.Fatalf("history has %d entries, upstream has %d", count, len(expected))
			}
			for _, m := range expected {
				var name string
				if err := s.Read().QueryRow("SELECT name FROM schema_migrations WHERE version=?", m.version).Scan(&name); err != nil || name != m.name {
					t.Fatalf("migration %d: %q, want %q: %v", m.version, name, m.name, err)
				}
			}
			if len(s.CheckedUpdateCopies()) == 0 {
				t.Fatal("repair did not make a checked backup")
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(dir, Options{})
			if err != nil {
				t.Fatalf("reopen: %v", err)
			}
			s.Close()
			future := mainUpTo(t, latest, fstest.MapFS{fmt.Sprintf("%04d_upstream_next.sql", latest+1): &fstest.MapFile{Data: []byte("CREATE TABLE upstream_next(id INTEGER PRIMARY KEY);")}})
			s, err = Open(dir, Options{MainMigrations: future})
			if err != nil {
				t.Fatalf("future upstream upgrade: %v", err)
			}
			s.Close()
			_, err = Open(dir, Options{})
			var newer *NewerDataError
			if !errors.As(err, &newer) {
				t.Fatalf("unknown upstream migration should refuse downgrade, got %v", err)
			}
		})
	}
}

func TestBranchRemovedAlbumsNumberUpgrade(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Options{MainMigrations: mainUpTo(t, 169, nil)})
	if err != nil {
		t.Fatal(err)
	}
	// What a deployed branch build left: its column change recorded as 170
	// (the 169 open already added the column through the branch suffix).
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO schema_migrations(version,name,applied_at) VALUES(170,'0170_removed_albums.sql','t')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var name, parts string
	if err := s.Read().QueryRow("SELECT name FROM schema_migrations WHERE version=170").Scan(&name); err != nil || name != "0170_close_removed_downloader_downloads.sql" {
		t.Fatalf("migration 170: %q %v", name, err)
	}
	if err := s.Read().QueryRow("SELECT sql FROM sqlite_master WHERE name='parts'").Scan(&parts); err != nil || strings.Count(parts, "user_removed") != 1 || strings.Count(parts, "user_included") != 1 {
		t.Fatalf("parts.user_removed: %q %v", parts, err)
	}
}

// A database the branch gave pilot and the album choice columns (as at
// upstream 177) takes upstream's 0179 and 0180 without a duplicate column,
// keeps every removed and included album, and leaves no hand-over table.
func TestBranchAlbumChoicesHandOverToUpstream(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Options{MainMigrations: mainUpTo(t, 177, nil)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO titles (id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, metadata_source, why_added, season_choice) VALUES (1, 't', '{}', 't', '{}', 'show', 'Show', 'show', 'tmdb', 'by_hand', 'pilot'), (2, 't', '{}', 't', '{}', 'artist', 'Band', 'band', 'musicbrainz', 'by_hand', NULL)`); err != nil {
			return err
		}
		for id, choice := range map[int]string{1: "user_removed = 1", 2: "user_included = 1", 3: "user_removed = 0"} {
			if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO parts (id, created_at, created_by, updated_at, updated_by, title_id, kind, name) VALUES (%d, 't', '{}', 't', '{}', 2, 'album', 'Album %d')`, id, id)); err != nil {
				return err
			}
			if _, err := tx.Exec("UPDATE parts SET "+choice+" WHERE id = ?", id); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var top, held int
	var parts, pilot string
	if err := s.Read().QueryRow("SELECT max(version) FROM schema_migrations").Scan(&top); err != nil || top < 180 {
		t.Fatalf("schema at %d: %v", top, err)
	}
	if err := s.Read().QueryRow("SELECT sql FROM sqlite_master WHERE name='parts'").Scan(&parts); err != nil || strings.Count(parts, "user_removed") != 1 || strings.Count(parts, "user_included") != 1 {
		t.Fatalf("parts: %q %v", parts, err)
	}
	if err := s.Read().QueryRow("SELECT count(*) FROM sqlite_master WHERE name='branch_album_choices'").Scan(&held); err != nil || held != 0 {
		t.Fatalf("hand-over table left: %d %v", held, err)
	}
	if err := s.Read().QueryRow("SELECT season_choice FROM titles WHERE id = 1").Scan(&pilot); err != nil || pilot != "pilot" {
		t.Fatalf("pilot choice: %q %v", pilot, err)
	}
	got := map[int][2]int{}
	rows, err := s.Read().Query("SELECT id, user_removed, user_included FROM parts ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, r, i int
		if err := rows.Scan(&id, &r, &i); err != nil {
			t.Fatal(err)
		}
		got[id] = [2]int{r, i}
	}
	if want := map[int][2]int{1: {1, 0}, 2: {0, 1}, 3: {0, 0}}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("album choices %v, want %v", got, want)
	}
}
