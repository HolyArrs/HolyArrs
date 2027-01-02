package database

import (
	"context"
	"database/sql"
	"testing"
)

// 0339 gives each Slot the arrival of the first main file it held, from what
// Home read until then: the Slot's own main file and older main copies that
// still name it. A copy of another Version, one last written before the Slot
// was made (before 0286 a deleted Slot's id could be given out again), a
// subtitle, and a present file that only names the Slot do not count;
// slot_ids that are not JSON do not stop the update.
func TestSlotFirstFileMigration(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	old, err := Open(dir, Options{MainMigrations: upTo(t, 275)})
	if err != nil {
		t.Fatal(err)
	}
	const (
		jan, feb, mar, apr = "2026-01-01T00:00:00.000000000Z", "2026-02-01T00:00:00.000000000Z", "2026-03-01T00:00:00.000000000Z", "2026-04-01T00:00:00.000000000Z"
		made, late         = "2025-12-01T00:00:00.000000000Z", "2026-06-01T00:00:00.000000000Z"
	)
	err = old.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`INSERT INTO titles (id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, metadata_source, why_added)
				VALUES (1, 'c', '{}', 'u', '{}', 'show', 'T', 't', 'tmdb', 'by_hand')`,
			`INSERT INTO library_folders (id, created_at, created_by, updated_at, updated_by, path, kind, label)
				VALUES (1, 'c', '{}', 'u', '{}', '/s', 'show', 'S')`,
			`INSERT INTO versions (id, created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main)
				SELECT v, 'c', '{}', 'u', '{}', 1, 'V' || v, (SELECT min(id) FROM pick_rules), 1, 'T' || v, v = 1 FROM (SELECT 1 AS v UNION ALL SELECT 2)`,
			`INSERT INTO items (id, created_at, created_by, updated_at, updated_by, title_id, kind)
				SELECT n, 'c', '{}', 'u', '{}', 1, 'episode' FROM (SELECT 1 AS n UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4 UNION ALL SELECT 5 UNION ALL SELECT 6 UNION ALL SELECT 7)`,
			`INSERT INTO files (id, created_at, created_by, updated_at, updated_by, slot_ids, version_id, relative_path, added_at, origin, placed_by, role, state) VALUES
				(10, 'c', '{}', '` + mar + `', '{}', '[1]', 1, 'e1.mkv', '` + mar + `', 'imported', 'move', 'main', 'present'),
				(11, 'c', '{}', '` + mar + `', '{}', '[1]', 1, 'e1-old.mkv', '` + jan + `', 'imported', 'move', 'main', 'replaced'),
				(12, 'c', '{}', '` + apr + `', '{}', '[2]', 1, 'e2.mkv', '` + apr + `', 'imported', 'move', 'main', 'present'),
				(13, 'c', '{}', '` + apr + `', '{}', '[2]', 1, 'e2.srt', '` + jan + `', 'imported', 'move', 'subtitle', 'gone'),
				(14, 'c', '{}', '` + mar + `', '{}', '[3]', 1, 'e3-old.mkv', '` + feb + `', 'imported', 'move', 'main', 'missing'),
				(15, 'c', '{}', '` + mar + `', '{}', '[4]', 2, 'e4-other.mkv', '` + jan + `', 'imported', 'move', 'main', 'gone'),
				(16, 'c', '{}', '` + feb + `', '{}', '[5]', 1, 'e5-reused.mkv', '` + jan + `', 'imported', 'move', 'main', 'replaced'),
				(17, 'c', '{}', '` + mar + `', '{}', '[6]', 1, 'e6-named.mkv', '` + jan + `', 'imported', 'move', 'main', 'present'),
				(18, 'c', '{}', '` + mar + `', '{}', 'not json', 1, 'e7.mkv', '` + jan + `', 'imported', 'move', 'main', 'gone')`,
			// Slot 5 was made after copy 16 was last written: its id was given out again.
			`INSERT INTO slots (id, created_at, created_by, updated_at, updated_by, item_id, version_id, state, file_id)
				SELECT n, CASE n WHEN 5 THEN '` + late + `' ELSE '` + made + `' END, '{}', 'u', '{}', n, 1,
					CASE WHEN n IN (1, 2) THEN 'in_library' ELSE 'wanted' END, CASE n WHEN 1 THEN 10 WHEN 2 THEN 12 END
				FROM (SELECT 1 AS n UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4 UNION ALL SELECT 5 UNION ALL SELECT 6 UNION ALL SELECT 7)`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = old.Close()

	s, err := Open(dir, Options{MainMigrations: upTo(t, 339)})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for slot, want := range map[int]string{1: jan, 2: apr, 3: feb, 4: "", 5: "", 6: "", 7: ""} {
		var got sql.NullString
		if err := s.Read().QueryRow("SELECT first_file_at FROM slots WHERE id = ?", slot).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got.String != want {
			t.Errorf("slot %d first file at %q, want %q", slot, got.String, want)
		}
	}
}

// From 0339 on the database keeps first_file_at: a Slot that gets a main
// file keeps the earliest arrival of the files it held, unlinking leaves it,
// and a subtitle never counts.
func TestSlotFirstFileFollowsLinks(t *testing.T) {
	s, err := Open(t.TempDir(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	const jan, feb, mar = "2026-01-01T00:00:00.000000000Z", "2026-02-01T00:00:00.000000000Z", "2026-03-01T00:00:00.000000000Z"
	err = s.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`INSERT INTO titles (id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, metadata_source, why_added)
				VALUES (1, 'c', '{}', 'u', '{}', 'movie', 'T', 't', 'tmdb', 'by_hand')`,
			`INSERT INTO library_folders (id, created_at, created_by, updated_at, updated_by, path, kind, label)
				VALUES (1, 'c', '{}', 'u', '{}', '/m', 'movie', 'M')`,
			`INSERT INTO versions (id, created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main)
				SELECT 1, 'c', '{}', 'u', '{}', 1, 'HD', min(id), 1, 'T', 1 FROM pick_rules`,
			`INSERT INTO items (id, created_at, created_by, updated_at, updated_by, title_id, kind) VALUES (1, 'c', '{}', 'u', '{}', 1, 'movie')`,
			`INSERT INTO files (id, created_at, created_by, updated_at, updated_by, version_id, relative_path, added_at, origin, placed_by, role) VALUES
				(1, 'c', '{}', 'u', '{}', 1, 'feb.mkv', '` + feb + `', 'imported', 'move', 'main'),
				(2, 'c', '{}', 'u', '{}', 1, 'mar.mkv', '` + mar + `', 'imported', 'move', 'main'),
				(3, 'c', '{}', 'u', '{}', 1, 'jan.mkv', '` + jan + `', 'imported', 'move', 'main'),
				(4, 'c', '{}', 'u', '{}', 1, 'old.srt', '2025-01-01T00:00:00.000000000Z', 'imported', 'move', 'subtitle')`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ name, q, want string }{
		{"made with a file", `INSERT INTO slots (id, created_at, created_by, updated_at, updated_by, item_id, version_id, state, file_id)
			VALUES (1, 'c', '{}', 'u', '{}', 1, 1, 'in_library', 1)`, feb},
		{"a later file", "UPDATE slots SET file_id = 2 WHERE id = 1", feb},
		{"unlinked", "UPDATE slots SET file_id = NULL WHERE id = 1", feb},
		{"a subtitle", "UPDATE slots SET file_id = 4 WHERE id = 1", feb},
		{"an earlier file", "UPDATE slots SET file_id = 3 WHERE id = 1", jan},
		{"made empty, then a file", "DELETE FROM slots; INSERT INTO slots (id, created_at, created_by, updated_at, updated_by, item_id, version_id, state) VALUES (1, 'c', '{}', 'u', '{}', 1, 1, 'wanted'); UPDATE slots SET file_id = 2 WHERE id = 1", mar},
	} {
		if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(step.q); return err }); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		var got sql.NullString
		if err := s.Read().QueryRow("SELECT first_file_at FROM slots WHERE id = 1").Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got.String != step.want {
			t.Errorf("%s: first file at %q, want %q", step.name, got.String, step.want)
		}
	}
}
