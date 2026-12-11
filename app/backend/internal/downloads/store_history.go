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
