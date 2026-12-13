package downloads

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// liveStatesSQL are the download states still in a Downloader's hands.
const liveStatesSQL = `'sent', 'queued', 'downloading', 'stalled', 'paused'`

// openSQL picks the downloads a view answer always carries, however old: one
// still in its Downloader, and a finished one a Slot still waits on (waiting
// to import, importing, or asking the person to decide).
const openSQL = `state IN (` + liveStatesSQL + `) OR id IN (` + mediafiles.ActiveDownloadIDsSQL + `)`

// olderDownloads reads the history a view answer leaves out, with only the
// columns ownRest needs: a long history is counted on every view, and
// reading whole rows made that the slowest part of it.
func olderDownloads(ctx context.Context, db *sql.DB, where string, args ...any) ([]domain.Download, error) {
	rs, err := db.QueryContext(ctx, `SELECT id, downloader_id, COALESCE(external_id, ''), state, COALESCE(slot_ids, '[]') FROM downloads WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []domain.Download
	for rs.Next() {
		var d domain.Download
		var slots string
		if err := rs.Scan(&d.ID, &d.DownloaderID, &d.ExternalID, &d.State, &slots); err != nil {
			return nil, err
		}
		// A row whose Slot list does not read is counted with none.
		_ = json.Unmarshal([]byte(slots), &d.SlotIDs)
		out = append(out, d)
	}
	return out, rs.Err()
}

// ownWindowExternalIDs returns the non-empty external IDs for one Downloader
// that appear on the default Downloads page: the newest window live rows across
// all Downloaders, plus any open download regardless of age.
func ownWindowExternalIDs(ctx context.Context, db *sql.DB, downloaderID int64, window int) ([]string, error) {
	if window <= 0 {
		window = 100
	}
	rs, err := db.QueryContext(ctx, `SELECT COALESCE(external_id, '') FROM downloads
		WHERE state NOT IN ('cleaned', 'vanished')
			AND downloader_id = ?
			AND COALESCE(external_id, '') != ''
			AND (id >= COALESCE((SELECT id FROM downloads WHERE state NOT IN ('cleaned', 'vanished') ORDER BY id DESC LIMIT 1 OFFSET ?), 0) OR `+openSQL+`)`,
		downloaderID, window-1)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []string
	for rs.Next() {
		var ext string
		if err := rs.Scan(&ext); err != nil {
			return nil, err
		}
		out = append(out, ext)
	}
	return out, rs.Err()
}
