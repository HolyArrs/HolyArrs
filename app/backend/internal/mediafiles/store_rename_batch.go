package mediafiles

import (
	"context"
	"database/sql"
	"path"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// RenameStepContext returns the proof error string for a rename step and the
// owning Library folder root for fileID.
func RenameStepContext(ctx context.Context, q database.Querier, stepID, fileID int64) (proof string, root string, err error) {
	var nullProof sql.NullString
	if err = q.QueryRowContext(ctx, "SELECT error FROM rename_steps WHERE id = ?", stepID).Scan(&nullProof); err != nil {
		return "", "", err
	}
	err = q.QueryRowContext(ctx, `SELECT lf.path FROM files f JOIN versions v ON v.id = f.version_id
		JOIN library_folders lf ON lf.id = v.library_folder_id WHERE f.id = ?`, fileID).Scan(&root)
	return nullProof.String, root, err
}

// MarkRenameStepFailed records a failed rename step.
func MarkRenameStepFailed(tx *sql.Tx, stepID int64, msg string) error {
	_, err := tx.Exec("UPDATE rename_steps SET state = 'failed', error = ? WHERE id = ?", msg, stepID)
	return err
}

// AppliedRename holds the persisted metadata resolved during CommitRenameStep.
type AppliedRename struct {
	OldPath string
	VerID   int64
	TitleID int64
	SlotIDs []int64
}

// CommitRenameStep applies one already-moved file's path update, optional
// movie Version folder update, and rename_steps completion within tx.
func CommitRenameStep(tx *sql.Tx, stepID, fileID int64, toRel, nowText, actor string) (AppliedRename, error) {
	var f File
	if err := database.Get(context.Background(), tx, "files", fileID, &f); err != nil {
		return AppliedRename{}, err
	}
	if _, err := tx.Exec("UPDATE files SET relative_path = ?, updated_at = ?, updated_by = ? WHERE id = ?",
		toRel, nowText, actor, fileID); err != nil {
		return AppliedRename{}, err
	}
	if od, nd := path.Dir(f.RelativePath), path.Dir(toRel); od != nd && (path.Base(od) == path.Base(nd) || path.Dir(od) == path.Dir(nd) || path.Dir(od) == "." && !strings.HasPrefix(nd, od+"/")) {
		if _, err := tx.Exec(`UPDATE versions SET folder_name = ? WHERE id = ? AND folder_name = ?
			AND title_id NOT IN (SELECT id FROM titles WHERE kind = 'show')`, nd, f.VersionID, od); err != nil {
			return AppliedRename{}, err
		}
	}
	if _, err := tx.Exec("UPDATE rename_steps SET state = 'done', error = NULL WHERE id = ?", stepID); err != nil {
		return AppliedRename{}, err
	}
	var titleID int64
	_ = tx.QueryRow("SELECT title_id FROM versions WHERE id = ?", f.VersionID).Scan(&titleID)
	return AppliedRename{OldPath: f.RelativePath, VerID: f.VersionID, TitleID: titleID, SlotIDs: f.SlotIDs}, nil
}
