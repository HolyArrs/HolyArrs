package mediafiles

import (
	"database/sql"
	"unicode/utf8"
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
