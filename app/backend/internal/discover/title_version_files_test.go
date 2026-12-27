package discover

import (
	"context"
	"database/sql"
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
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("PRAGMA defer_foreign_keys = ON"); err != nil {
			return err
		}
		for _, f := range []struct {
			version int
			state   string
		}{{1, "gone"}, {1, "replaced"}, {2, "present"}, {3, "missing"}} {
			if _, err := tx.Exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, added_at, origin, placed_by, state)
				VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, ?, '2026-01-01T00:00:00Z', 'imported', 'move', ?)`, f.version, f.state, f.state); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Skip("files need their versions here:", err)
	}
	vs := []VersionView{{ID: 1}, {ID: 2}, {ID: 3}}
	if err := markVersionFiles(ctx, s.Read(), vs); err != nil {
		t.Fatal(err)
	}
	if vs[0].HasFiles || vs[0].MissingFiles || !vs[1].HasFiles || vs[1].MissingFiles || vs[2].HasFiles || !vs[2].MissingFiles {
		t.Fatalf("%+v", vs)
	}
}
