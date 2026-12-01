package mediafiles

import (
	"context"
	"database/sql"
	"unicode/utf8"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// RelinkVersionFolderTx points a Version at the folder next, and moves every
// File path under its old folder to the same place under the new one. now and
// by stamp the changed rows.
func RelinkVersionFolderTx(tx *sql.Tx, versionID int64, old, next, now, by string) error {
	if _, err := tx.Exec("UPDATE versions SET folder_name = ?, updated_at = ?, updated_by = ? WHERE id = ?", next, now, by, versionID); err != nil {
		return err
	}
	n := utf8.RuneCountInString(old)
	_, err := tx.Exec("UPDATE files SET relative_path = ? || substr(relative_path, ?), updated_at = ?, updated_by = ? WHERE version_id = ? AND substr(relative_path, 1, ?) = ?",
		next+"/", n+2, now, by, versionID, n+1, old+"/")
	return err
}

// VersionFolderNested says a Version of another title still in the Library
// has its folder inside folder, or folder lies inside its folder: a
// Version pointed there would take that title's files.
func VersionFolderNested(ctx context.Context, q database.Querier, lfID, versionID int64, folder string) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM versions WHERE library_folder_id = ? AND id <> ? AND folder_name <> ''
		AND (substr(lower(folder_name), 1, length(?) + 1) = lower(?) || '/' OR substr(lower(?), 1, length(folder_name) + 1) = lower(folder_name) || '/')
		AND title_id IN (SELECT id FROM titles WHERE state != 'removed'))`, lfID, versionID, folder, folder, folder).Scan(&ok)
	return ok, err
}
