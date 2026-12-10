package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// titlesByID reads the Titles with these ids in one go.
func titlesByID(ctx context.Context, db *sql.DB, ids []int64) ([]Title, error) {
	raw, _ := json.Marshal(ids)
	return database.Select[Title](ctx, db, "titles", "id IN (SELECT value FROM json_each(?))", string(raw))
}

// EmptySlotIDs returns the Slot ids of a Version that are still open to receive a file.
func EmptySlotIDs(ctx context.Context, db *sql.DB, versionID int64) (map[int64]bool, error) {
	rows, err := db.QueryContext(ctx, "SELECT id FROM slots WHERE version_id = ? AND file_id IS NULL AND state != 'removed'", versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	empty := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		empty[id] = true
	}
	return empty, rows.Err()
}

// KnownPaths returns the paths a Version already has a File row for, other than gone ones.
func KnownPaths(ctx context.Context, db *sql.DB, versionID int64) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, "SELECT relative_path FROM files WHERE version_id = ? AND state != 'gone'", versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	known := map[string]bool{}
	for rows.Next() {
		var rel string
		if err := rows.Scan(&rel); err != nil {
			return nil, err
		}
		known[rel] = true
	}
	return known, rows.Err()
}

// MainFilesOf reads the Versions of these Titles, every Library folder and
// the present main Files of those Versions in id order, three reads in all.
func MainFilesOf(ctx context.Context, q database.Lister, titleIDs []int64) ([]Version, []LibraryFolder, []File, error) {
	raw, _ := json.Marshal(titleIDs)
	vs, err := database.Select[Version](ctx, q, "versions", "title_id IN (SELECT value FROM json_each(?))", string(raw))
	if err != nil {
		return nil, nil, nil, err
	}
	lfs, err := database.Select[LibraryFolder](ctx, q, "library_folders", "1=1")
	if err != nil {
		return nil, nil, nil, err
	}
	files, err := database.Select[File](ctx, q, "files",
		"state = 'present' AND role = 'main' AND version_id IN (SELECT id FROM versions WHERE title_id IN (SELECT value FROM json_each(?))) ORDER BY id", string(raw))
	return vs, lfs, files, err
}
