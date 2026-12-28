package main

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// Deleting a Version's Slots, one Version at a time or with its Library
// folder, takes their ids out of every record that has no foreign key. The
// ids beside them stay. It runs on the program's own wiring.
func TestSlotIDsLeaveWithTheirVersion(t *testing.T) {
	ctx := context.Background()
	for name, remove := range map[string]func(*database.Store) error{
		"Version": func(s *database.Store) error {
			return library.RemoveVersion(ctx, s, 1, 2, database.Actor{Kind: "system"})
		},
		"Library folder": func(s *database.Store) error { return library.DeleteFolder(ctx, s, 2) },
	} {
		t.Run(name, func(t *testing.T) {
			s, err := database.Open(t.TempDir(), database.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			state := "active"
			if name == "Library folder" {
				state = "removed"
			}
			if err := s.Write(ctx, func(tx *sql.Tx) error {
				for _, q := range []string{
					"PRAGMA defer_foreign_keys = ON",
					`INSERT INTO library_folders (id, path, kind, label, health, same_disk_as, created_at, created_by, updated_at, updated_by)
						VALUES (2, '/nowhere', 'show', 'Shows', 'ok', '[]', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')`,
					`INSERT INTO titles (id, kind, name, sort_name, gate_driver, metadata_source, new_parts_policy, release_gate, why_added, status, state, created_at, created_by, updated_at, updated_by)
						VALUES (1, 'show', 'x', 'x', 'none', 'local', 'all', 'released', 'by_hand', 'released', '` + state + `', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')`,
					"INSERT INTO items (id, title_id, kind, created_at, created_by, updated_at, updated_by) VALUES (1, 1, 'episode', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')",
					`INSERT INTO versions (id, title_id, label, pick_rules_id, library_folder_id, folder_name, created_at, created_by, updated_at, updated_by)
						SELECT 2, 1, '4K', id, 2, 'x', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}' FROM pick_rules LIMIT 1`,
					"INSERT INTO slots (id, item_id, version_id, state, created_at, created_by, updated_at, updated_by) VALUES (7, 1, 2, 'wanted', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')",
					"INSERT INTO downloads (downloader_id, external_id, state, slot_ids, started_by, created_at, created_by, updated_at, updated_by) VALUES (1, 'a', 'failed', '[7,9]', '{}', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')",
					"INSERT INTO client_links (downloader_id, hash, state, slot_ids, matched_at) VALUES (1, 'a', 'linked', '[7,9]', '')",
					"INSERT INTO new_episode_notices (title_id, slot_id, arrived_at) VALUES (1, 7, ''), (1, 9, '')",
					// A pack file of both Slots, and one of the Slot that goes.
					`UPDATE downloads SET pack_files = '[{"path":"a","slots":[7,9]},{"path":"b","slots":[7]}]'`,
					`INSERT INTO jobs (id, kind, subject, state, dedupe_key, run_after, asked_by, created_at, created_by, updated_at, updated_by)
						VALUES (1, 'search_slot', '{"type":"slot","id":7}', 'done', NULL, '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}'),
						(2, 'search_slot', '{"type":"slot","id":7}', 'queued', 'search_slot:7', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}'),
						(3, 'search_slot', '{"type":"slot","id":9}', 'queued', 'search_slot:9', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')`,
					`INSERT INTO sources (id, name, protocol, format, url, created_at, created_by, updated_at, updated_by)
						VALUES (1, 's', 'torrent', 'torznab', 'http://127.0.0.1:1', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')`,
					`INSERT INTO releases (id, source_id, name, link_ref, protocol, matched_slot_ids, verdict, found_by, job_id, state, created_at, created_by, updated_at, updated_by)
						VALUES (1, 1, 'pack', 'l', 'torrent', '[7,9]', '{"by_slot":{"7":{"outcome":"passed_over"},"9":{"outcome":"chosen"}},"pick_slot_ids":[7,9]}', 'auto_search', 1, 'judged', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}'),
						(2, 1, 'one', 'm', 'torrent', '[7]', '{"by_slot":{"7":{"outcome":"passed_over"}}}', 'auto_search', 1, 'passed_over', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')`,
				} {
					if _, err := tx.Exec(q); err != nil {
						return err
					}
				}
				// The Downloader the download belongs to.
				_, err := tx.Exec(`INSERT INTO downloaders (id, name, adapter, protocol, url, state, created_at, created_by, updated_at, updated_by)
					VALUES (1, 'q', 'qbittorrent', 'torrent', 'http://127.0.0.1:1', 'ok', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')`)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			// A failure after the records were cleared takes all of it back.
			broken := errors.New("broken")
			library.SetForgetSlots(func(ctx context.Context, tx *sql.Tx, ids []int64) error {
				if err := forgetSlots(ctx, tx, ids); err != nil {
					return err
				}
				return broken
			})
			t.Cleanup(func() { library.SetForgetSlots(forgetSlots) })
			if err := remove(s); !errors.Is(err, broken) {
				t.Fatalf("remove with a failing hook: %v", err)
			}
			check(t, s, map[string]string{
				"SELECT slot_ids FROM downloads":                     "[7,9]",
				"SELECT count(*) FROM jobs WHERE subject IS NULL":    "0",
				"SELECT matched_slot_ids FROM releases WHERE id = 1": "[7,9]",
				"SELECT count(*) FROM slots":                         "1",
				"SELECT count(*) FROM versions":                      "1",
			})
			library.SetForgetSlots(forgetSlots)
			if err := remove(s); err != nil {
				t.Fatal(err)
			}
			check(t, s, map[string]string{
				"SELECT slot_ids FROM downloads": "[9]",
				"SELECT json_extract(pack_files, '$[0].slots') || json_extract(pack_files, '$[1].slots') FROM downloads": "[9][]",
				"SELECT slot_ids FROM client_links":                     "[9]",
				"SELECT group_concat(slot_id) FROM new_episode_notices": "9",
				"SELECT count(*) FROM slots":                            "0",
				// The jobs stay; only the other Slot's still speaks for one.
				"SELECT group_concat(id || ' ' || state || ' ' || coalesce(subject, '-') || ' ' || coalesce(dedupe_key, '-'), '; ') FROM jobs": `1 done - -; 2 cancelled - -; 3 queued {"type":"slot","id":9} search_slot:9`,
				"SELECT matched_slot_ids FROM releases WHERE id = 1":                                                                           "[9]",
				"SELECT json_extract(verdict, '$.by_slot') FROM releases WHERE id = 1":                                                         `{"9":{"outcome":"chosen"}}`,
				"SELECT json_extract(verdict, '$.pick_slot_ids') FROM releases WHERE id = 1":                                                   "[9]",
				"SELECT coalesce(json_extract(verdict, '$.by_slot'), '-') || matched_slot_ids FROM releases WHERE id = 2":                      "-[]",
			})
		})
	}
}

func check(t *testing.T, s *database.Store, want map[string]string) {
	t.Helper()
	for q, w := range want {
		var got string
		if err := s.Read().QueryRow(q).Scan(&got); err != nil || got != w {
			t.Errorf("%s = %q (%v), want %q", q, got, err, w)
		}
	}
}

// A folder holding many removed titles' Versions clears their ids in one go.
func TestLibraryFolderForgetsSlotsOnce(t *testing.T) {
	ctx := context.Background()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	const at = "'2026-01-01T00:00:00Z'"
	const meta = at + ", '{}', " + at + ", '{}'"
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		qs := []string{"INSERT INTO library_folders (id, path, kind, label, health, same_disk_as, created_at, created_by, updated_at, updated_by) VALUES (2, '/nowhere', 'movie', 'M', 'ok', '[]', " + meta + ")"}
		for _, n := range []string{"1", "2", "3"} {
			qs = append(qs,
				"INSERT INTO titles (id, kind, name, sort_name, gate_driver, metadata_source, new_parts_policy, release_gate, why_added, status, state, created_at, created_by, updated_at, updated_by) VALUES ("+n+", 'movie', 'x', 'x', 'none', 'local', 'all', 'released', 'by_hand', 'released', 'removed', "+meta+")",
				"INSERT INTO items (id, title_id, kind, created_at, created_by, updated_at, updated_by) VALUES ("+n+", "+n+", 'movie', "+meta+")",
				"INSERT INTO versions (id, title_id, label, pick_rules_id, library_folder_id, folder_name, created_at, created_by, updated_at, updated_by) SELECT "+n+", "+n+", 'HD', id, 2, 'x"+n+"', "+meta+" FROM pick_rules LIMIT 1",
				"INSERT INTO slots (id, item_id, version_id, state, created_at, created_by, updated_at, updated_by) VALUES ("+n+", "+n+", "+n+", 'wanted', "+meta+")")
		}
		for _, q := range qs {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var calls [][]int64
	library.SetForgetSlots(func(ctx context.Context, tx *sql.Tx, ids []int64) error {
		calls = append(calls, ids)
		return forgetSlots(ctx, tx, ids)
	})
	t.Cleanup(func() { library.SetForgetSlots(forgetSlots) })
	if err := library.DeleteFolder(ctx, s, 2); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || len(calls[0]) != 3 {
		t.Errorf("hook calls: %v, want one with three Slots", calls)
	}
}
