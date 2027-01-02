package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// DamagedKey marks, in a File's media info, a copy another app reported as
// damaged. It stays with the File, so every search and every retry for its
// Slots knows, until another copy takes its place.
const DamagedKey = "reported_damaged"

// ReplacedKey marks, in a File's media info, that another file took its place on
// disk: what is there now is not what the File's import brought in.
const ReplacedKey = "replaced_on_disk"

// KeepMarks gives info the two marks as the stored File has them now, for a
// write whose info was read before.
func KeepMarks(info, stored map[string]any) {
	for _, k := range []string{DamagedKey, ReplacedKey} {
		if v, ok := stored[k]; ok {
			info[k] = v
		} else {
			delete(info, k)
		}
	}
}

// SlotDamaged says whether the copy in the Slot is on disk and reported damaged.
func SlotDamaged(ctx context.Context, q database.Querier, slotID int64) bool {
	var ok bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM slots s JOIN files f ON f.id = s.file_id
		WHERE s.id = ? AND f.state = 'present' AND json_extract(f.media_info, '$.`+DamagedKey+`') = 1)`, slotID).Scan(&ok)
	return err == nil && ok
}

// MarkDamagedTx marks a File as damaged. One that is protected, was replaced on
// disk, or that no Slot holds any more, is left alone and gives ErrNotFound.
func MarkDamagedTx(ctx context.Context, tx *sql.Tx, fileID int64, now time.Time, by database.Actor) error {
	res, err := tx.ExecContext(ctx, `UPDATE files SET media_info = json_set(COALESCE(media_info, '{}'), '$.`+DamagedKey+`', json('true')), updated_at = ?, updated_by = ?
		WHERE id = ? AND state = 'present' AND protected = 0 AND json_extract(media_info, '$.`+ReplacedKey+`') IS NULL AND EXISTS (SELECT 1 FROM slots WHERE file_id = files.id)`,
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
// Nor is one whose file on disk was replaced (see asImported). One a rescan
// found missing is, as long as nothing else is in its place.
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
				if same, err := asImported(ctx, db, f.ID, f.State == "missing"); err != nil {
					return nil, err
				} else if !same {
					continue
				}
				out = append(out, DownloadCopy{File: f, Placed: placed, SlotIDs: []int64{sl.ID}})
			}
		}
	}
	return out, nil
}

// asImported says the file on disk is still the one the File's facts were read
// from, and no rescan saw another one in its place before. Any change of its
// size or time counts as another file, and so does a file that cannot be read
// or has no stored time: a person's own copy must never be taken for it. One
// known to be missing may be gone from disk.
func asImported(ctx context.Context, q database.Querier, fileID int64, missing bool) (bool, error) {
	var root, rel, modified string
	var size int64
	var replaced bool
	err := q.QueryRowContext(ctx, `SELECT lf.path, f.relative_path, COALESCE(CAST(json_extract(f.media_info, '$.inspection_size') AS INTEGER), 0),
		COALESCE(CAST(json_extract(f.media_info, '$.inspection_modified') AS TEXT), ''), json_extract(f.media_info, '$.`+ReplacedKey+`') IS NOT NULL
		FROM files f JOIN versions v ON v.id = f.version_id JOIN library_folders lf ON lf.id = v.library_folder_id WHERE f.id = ?`, fileID).
		Scan(&root, &rel, &size, &modified, &replaced)
	if err != nil || replaced {
		return false, err
	}
	fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	if missing && errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	return err == nil && fi.Size() == size && strconv.FormatInt(fi.ModTime().UnixNano(), 10) == modified, nil
}
