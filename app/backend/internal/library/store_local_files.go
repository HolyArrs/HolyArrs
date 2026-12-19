package library

import (
	"context"
	"database/sql"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// localRecord is one row of local_files: a file HolyArrs saved, or could
// not save, beside a Version's media.
type localRecord struct {
	ID          int64
	TitleID     int64
	VersionID   int64
	FileID      int64 // 0: in the Version's folder
	Kind        string
	Name        string
	State       string // saved, skipped, changed
	Fingerprint string
	Reason      string
	Tries       int
	UpdatedAt   string
}

// failed says the row is listed as skipped: never saved, or saved and its
// last refresh failed.
func (r localRecord) failed() bool {
	return r.State == "skipped" || r.State == "saved" && r.Reason != ""
}

const localColumns = "id, title_id, version_id, COALESCE(file_id, 0), kind, name, state, fingerprint, reason, tries, updated_at"

func scanLocal(rows *sql.Rows) ([]localRecord, error) {
	defer rows.Close()
	var out []localRecord
	for rows.Next() {
		var r localRecord
		if err := rows.Scan(&r.ID, &r.TitleID, &r.VersionID, &r.FileID, &r.Kind, &r.Name, &r.State, &r.Fingerprint, &r.Reason, &r.Tries, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// localRecordsOf lists a title's rows.
func localRecordsOf(ctx context.Context, q database.Lister, titleID int64) ([]localRecord, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+localColumns+" FROM local_files WHERE title_id = ? ORDER BY id", titleID)
	if err != nil {
		return nil, err
	}
	return scanLocal(rows)
}

// localRecordsOfFile lists the rows saved beside one video file.
func localRecordsOfFile(ctx context.Context, q database.Lister, fileID int64) ([]localRecord, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+localColumns+" FROM local_files WHERE file_id = ? ORDER BY id", fileID)
	if err != nil {
		return nil, err
	}
	return scanLocal(rows)
}

// skippedLocal lists the files that could not be saved, and saved files
// whose last refresh failed, newest first.
func skippedLocal(ctx context.Context, q database.Lister, limit int) ([]localRecord, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+localColumns+" FROM local_files WHERE state = 'skipped' OR (state = 'saved' AND reason <> '') ORDER BY updated_at DESC, id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	return scanLocal(rows)
}

// putLocal writes the row for a place (Version, file and kind), keeping its
// id when there is one. A row with a reason (a skip, or a saved file whose
// refresh failed) counts one more try; a clean save starts over.
func putLocal(ctx context.Context, tx *sql.Tx, r localRecord, now time.Time) error {
	var fileID any
	if r.FileID > 0 {
		fileID = r.FileID
	}
	t := database.FormatTime(now)
	tries := 0
	if r.Reason != "" {
		tries = 1
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO local_files (title_id, version_id, file_id, kind, name, state, fingerprint, reason, tries, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (version_id, COALESCE(file_id, 0), kind) DO UPDATE SET title_id = excluded.title_id, name = excluded.name, state = excluded.state,
			fingerprint = excluded.fingerprint, reason = excluded.reason, updated_at = excluded.updated_at,
			tries = CASE WHEN excluded.reason <> '' THEN local_files.tries + 1 ELSE 0 END`,
		r.TitleID, r.VersionID, fileID, r.Kind, r.Name, r.State, r.Fingerprint, r.Reason, tries, t, t)
	return err
}

// moveLocalToFile points a row at another video file of the same Version
// (the one that replaced the file it was saved beside).
func moveLocalToFile(ctx context.Context, tx *sql.Tx, id, fileID int64, now time.Time) error {
	_, err := tx.ExecContext(ctx, "UPDATE local_files SET file_id = ?, updated_at = ? WHERE id = ?", fileID, database.FormatTime(now), id)
	return err
}

// renameLocal records a saved file's new name after it followed its video.
func renameLocal(ctx context.Context, tx *sql.Tx, id int64, name string, now time.Time) error {
	_, err := tx.ExecContext(ctx, "UPDATE local_files SET name = ?, updated_at = ? WHERE id = ?", name, database.FormatTime(now), id)
	return err
}

// dropLocal forgets a row; the file it names, if any, stays.
func dropLocal(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM local_files WHERE id = ?", id)
	return err
}
