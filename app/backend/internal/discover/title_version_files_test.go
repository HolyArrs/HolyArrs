package discover

import (
	"context"
	"database/sql"
	"strconv"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// #1553: the show card offers Remove on Main from what each Version holds;
// records of deleted files count as nothing.
func TestMarkVersionFiles(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	ex := func(q string, args ...any) {
		t.Helper()
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(q, args...)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	const at = "'2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system'"
	ex("INSERT INTO library_folders (id, created_at, created_by, updated_at, updated_by, path, kind, label) VALUES (1, " + at + ", 'x', 'show', 'x')")
	ex("INSERT INTO pick_rules (id, created_at, created_by, updated_at, updated_by, name, body) VALUES (99, " + at + ", 'x', '{}')")
	ex("INSERT INTO titles (id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, source_ids, metadata_source, why_added, state) VALUES (1, " + at + ", 'show', 'x', 'x', '{}', 'tmdb', 'by_hand', 'active')")
	for i := 1; i <= 3; i++ {
		ex("INSERT INTO versions (id, created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name) VALUES (?, "+at+", 1, ?, 99, 1, '')", i, strconv.Itoa(i))
	}
	for _, f := range []struct {
		version int
		state   string
	}{{1, "gone"}, {1, "replaced"}, {2, "present"}, {3, "missing"}} {
		ex(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, added_at, origin, placed_by, state)
			VALUES ('2026-01-01T00:00:00Z', '{"kind":"system"}', '2026-01-01T00:00:00Z', '{"kind":"system"}', ?, ?, '2026-01-01T00:00:00Z', 'imported', 'move', ?)`, f.version, f.state, f.state)
	}
	vs := []VersionView{{ID: 1}, {ID: 2}, {ID: 3}}
	if err := markVersionFiles(ctx, s.Read(), vs); err != nil {
		t.Fatal(err)
	}
	if vs[0].HasFiles || vs[0].MissingFiles || !vs[1].HasFiles || vs[1].MissingFiles || vs[2].HasFiles || !vs[2].MissingFiles {
		t.Fatalf("%+v", vs)
	}
}
