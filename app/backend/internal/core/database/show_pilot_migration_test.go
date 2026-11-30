package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func TestPilotMigrationPreservesSeasonChoices(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Options{MainMigrations: migrationsUpTo(t, 162)})
	if err != nil {
		t.Fatal(err)
	}
	choices := []any{nil, "all", "future", "latest", "none"}
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		for i, choice := range choices {
			if _, err := tx.Exec(`INSERT INTO titles (id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, metadata_source, why_added, season_choice) VALUES (?, 't', '{}', 't', '{}', 'show', 'Show', 'show', 'tmdb', 'by_hand', ?)`, i+1, choice); err != nil {
				return err
			}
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
	for i, want := range choices {
		var got any
		if err := s.Read().QueryRow("SELECT season_choice FROM titles WHERE id = ?", i+1).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("title %d choice %v, want %v", i+1, got, want)
		}
	}
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE titles SET season_choice = 'pilot' WHERE id = 1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBranchMigrationsUpgradeToUpstream(t *testing.T) {
	for _, version := range []int{163, 164} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			old := migrationsUpTo(t, 162).(fstest.MapFS)
			categories, err := embedded.ReadFile("migrations/main/0164_after_import_type_categories.sql")
			if err != nil {
				t.Fatal(err)
			}
			old["0163_after_import_type_categories.sql"] = &fstest.MapFile{Data: categories}
			choice := "all"
			if version == 164 {
				pilot := []byte(branchPilotSQL)
				old["0164_show_pilot.sql"] = &fstest.MapFile{Data: pilot}
				choice = "pilot"
			}
			dir := t.TempDir()
			s, err := Open(dir, Options{MainMigrations: old})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Write(context.Background(), func(tx *sql.Tx) error {
				if _, err := tx.Exec(`INSERT INTO titles (id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, metadata_source, why_added, season_choice) VALUES (1, 't', '{}', 't', '{}', 'show', 'Show', 'show', 'tmdb', 'by_hand', ?)`, choice); err != nil {
					return err
				}
				_, err := tx.Exec(`INSERT INTO downloaders (id, created_at, created_by, updated_at, updated_by, name, adapter, protocol, url, after_import_per_type, category_after_import_shows) VALUES (1, 't', '{}', 't', '{}', 'Saved', 'qbittorrent', 'torrent', 'http://localhost', 1, 'imported-shows')`)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				s, err = Open(dir, Options{})
				if err != nil {
					t.Fatal(err)
				}
				var got, schema string
				if err := s.Read().QueryRow("SELECT season_choice FROM titles WHERE id = 1").Scan(&got); err != nil || got != choice {
					t.Fatalf("season choice = %q, want %q: %v", got, choice, err)
				}
				if err := s.Read().QueryRow("SELECT sql FROM sqlite_master WHERE name = 'subtitles'").Scan(&schema); err != nil || !strings.Contains(schema, "'transcribed'") {
					t.Fatalf("missing upstream subtitle migration: %v", err)
				}
				var perType bool
				if err := s.Read().QueryRow("SELECT after_import_per_type, category_after_import_shows FROM downloaders WHERE id = 1").Scan(&perType, &got); err != nil || !perType || got != "imported-shows" {
					t.Fatalf("saved categories changed: %v, %q: %v", perType, got, err)
				}
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
