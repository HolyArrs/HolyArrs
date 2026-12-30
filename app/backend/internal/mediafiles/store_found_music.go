package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// SlotStillEmptyTx is true while the slot belongs to the version, holds no
// file and is not removed.
func SlotStillEmptyTx(ctx context.Context, tx *sql.Tx, slotID, versionID int64) (bool, error) {
	var free int
	err := tx.QueryRowContext(ctx, "SELECT count(*) FROM slots WHERE id = ? AND version_id = ? AND file_id IS NULL AND state != 'removed'", slotID, versionID).Scan(&free)
	return free > 0, err
}

// SlotStillEmpty is SlotStillEmptyTx outside a transaction.
func SlotStillEmpty(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, slotID, versionID int64) (bool, error) {
	var free int
	err := db.QueryRowContext(ctx, "SELECT count(*) FROM slots WHERE id = ? AND version_id = ? AND file_id IS NULL AND state != 'removed'", slotID, versionID).Scan(&free)
	return free > 0, err
}

// SetReleaseNameTx sets the release name a file is shown with.
func SetReleaseNameTx(ctx context.Context, tx *sql.Tx, fileID int64, release string) error {
	_, err := tx.ExecContext(ctx, "UPDATE files SET release_name = ? WHERE id = ?", release, fileID)
	return err
}

// AdoptedFilesOnItems are the adopted, unprotected Files that fill a Slot of
// one of these Items in a Version.
func AdoptedFilesOnItems(ctx context.Context, tx *sql.Tx, versionID int64, itemIDs []int64) ([]int64, error) {
	raw, _ := json.Marshal(itemIDs)
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT f.id FROM slots s JOIN files f ON f.id = s.file_id
		WHERE s.version_id = ? AND s.item_id IN (SELECT value FROM json_each(?)) AND f.origin = 'adopted' AND f.protected = 0`, versionID, string(raw))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// OpenTrackFile is the SQL for an audio File that may still fill a track: it
// fills none, and no person has set it aside.
var OpenTrackFile = `origin = 'found' AND role = 'main' AND protected = 0 AND (leftover_reason IS NULL OR leftover_reason = 'missing_from_disk' OR substr(leftover_reason, 1, 6) = 'music_')
	AND leftover_dismissed = 0 AND slot_ids = '[]' AND NOT ` + FillsListed("files")

// RecordedTrack is what a Version has recorded at the path of a track's file.
type RecordedTrack struct {
	Known  bool
	Linked int   // 1 when the track has it already, as a deleted artist's kept files do
	Open   int64 // the File that may fill the track, 0 when none may
}

// RecordedTrackTx reads what a Version has at a path, other than a gone File.
// A file that a scan marked missing, so its track was wanted again, is open.
func RecordedTrackTx(ctx context.Context, tx *sql.Tx, slotID, versionID int64, rel string) (RecordedTrack, error) {
	var r RecordedTrack
	err := tx.QueryRowContext(ctx, `SELECT count(*) > 0, COALESCE(sum(id = (SELECT file_id FROM slots WHERE id = ?)), 0), COALESCE(max(CASE WHEN `+OpenTrackFile+` THEN id END), 0)
		FROM files WHERE version_id = ? AND relative_path = ? AND state != 'gone'`, slotID, versionID, rel).Scan(&r.Known, &r.Linked, &r.Open)
	if err != nil || r.Open == 0 {
		return r, err
	}
	empty, err := SlotStillEmptyTx(ctx, tx, slotID, versionID)
	if !empty {
		r.Open = 0
	}
	return r, err
}

// RecordTrackTx records a track's file found on disk: the open File it already
// has (0 for none) becomes that track's file again, or a new one is added. f
// ends as the File stored, so it is judged by the quality known for it.
func RecordTrackTx(ctx context.Context, tx *sql.Tx, libraryFolderID, open int64, f *File, by domain.Actor) (int64, error) {
	if open == 0 {
		return InsertFoundTx(ctx, tx, libraryFolderID, f, by)
	}
	ids, err := json.Marshal(f.SlotIDs)
	if err != nil {
		return 0, err
	}
	at := database.FormatTime(f.AddedAt)
	_, err = tx.ExecContext(ctx, `UPDATE files SET state = 'present', origin = 'adopted', slot_ids = json(?), size = ?, release_name = ?, leftover_reason = NULL, checked_at = ?, updated_at = ?, updated_by = ? WHERE id = ?`,
		string(ids), f.Size, f.ReleaseName, at, at, actorJSON(by), open)
	if err != nil {
		return 0, err
	}
	return open, database.Get(ctx, tx, "files", open, f)
}
