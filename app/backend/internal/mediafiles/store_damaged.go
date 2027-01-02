package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// DamagedKey marks, in a File's media info, a copy another app reported as
// damaged. It stays with the File, so every search and every retry for its
// Slots knows, until another copy takes its place.
const DamagedKey = "reported_damaged"

// SlotDamaged says whether the copy in the Slot is on disk and reported damaged.
func SlotDamaged(ctx context.Context, q database.Querier, slotID int64) bool {
	var ok bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM slots s JOIN files f ON f.id = s.file_id
		WHERE s.id = ? AND f.state = 'present' AND json_extract(f.media_info, '$.`+DamagedKey+`') = 1)`, slotID).Scan(&ok)
	return err == nil && ok
}

// MarkDamagedTx marks a File as damaged. One that is protected, or that no Slot
// holds any more, is left alone and gives ErrNotFound.
func MarkDamagedTx(ctx context.Context, tx *sql.Tx, fileID int64, now time.Time, by database.Actor) error {
	res, err := tx.ExecContext(ctx, `UPDATE files SET media_info = json_set(COALESCE(media_info, '{}'), '$.`+DamagedKey+`', json('true')), updated_at = ?, updated_by = ?
		WHERE id = ? AND state IN ('present', 'missing') AND protected = 0 AND EXISTS (SELECT 1 FROM slots WHERE file_id = files.id)`,
		database.FormatTime(now), actorJSON(by), fileID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return database.ErrNotFound
	}
	return nil
}

// DownloadCopy is a File an import of a download placed that is still the copy in place.
type DownloadCopy struct {
	File    File
	Placed  []int64 // the Slots the import placed it for
	SlotIDs []int64 // the Slots that hold it now
}

// recordGap is how long before its own row an import by hand may write its
// File's: both are written in one go, the File first.
const recordGap = time.Second

// CopiesOfDownload lists the Files the download's imports placed for a title
// that are still in place. One that came later, from another download, a scan
// or a restore, is not among them: its row was not written during the import.
func CopiesOfDownload(ctx context.Context, db *sql.DB, downloadID, titleID int64) ([]DownloadCopy, error) {
	imps, err := database.Select[Import](ctx, db, "imports", "download_id = ? ORDER BY id", downloadID)
	if err != nil {
		return nil, err
	}
	var out []DownloadCopy
	for _, imp := range imps {
		for i, r := range imp.Result {
			if r.Outcome != "placed" || i >= len(imp.Plan) || len(imp.Plan[i].TargetSlotIDs) == 0 {
				continue
			}
			placed := imp.Plan[i].TargetSlotIDs
			in, err := json.Marshal(placed)
			if err != nil {
				return nil, err
			}
			slots, err := database.Select[Slot](ctx, db, "slots", `file_id IS NOT NULL AND id IN (SELECT value FROM json_each(?))
				AND item_id IN (SELECT id FROM items WHERE title_id = ?) ORDER BY id`, string(in), titleID)
			if err != nil {
				return nil, err
			}
			for _, sl := range slots {
				if at := slices.IndexFunc(out, func(c DownloadCopy) bool { return c.File.ID == *sl.FileID }); at >= 0 {
					if !slices.Contains(out[at].SlotIDs, sl.ID) {
						out[at].SlotIDs = append(out[at].SlotIDs, sl.ID)
					}
					continue
				}
				var f File
				if err := LoadFile(ctx, db, *sl.FileID, &f); err != nil {
					return nil, err
				}
				if f.State != "present" && f.State != "missing" || f.CreatedAt.Before(imp.CreatedAt.Add(-recordGap)) || f.CreatedAt.After(imp.UpdatedAt) {
					continue
				}
				out = append(out, DownloadCopy{File: f, Placed: placed, SlotIDs: []int64{sl.ID}})
			}
		}
	}
	return out, nil
}
