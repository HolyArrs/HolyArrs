package downloads

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// rowBusy holds for a Download row still in the Downloader's hands or waiting on
// a removal from it. A row that is not busy and that no Slot still follows is
// over, so it may start afresh when the same id comes back. A refused torrent
// left to seed (removal_pending 3, removalAfterSeeding) is over too: sent
// again, it starts afresh and updateReused drops that mark.
const rowBusy = `state IN (` + activeStates + `) OR removal_pending IS NOT NULL AND removal_pending != 3`

// sendSkip lists the ids on a Downloader that belong to other Download rows, so
// a send never takes them for this Release and Slot. A failed or vanished job
// must not come back by name, but a torrent is known by its hash: one whose row
// is over may be sent again, and that row then starts afresh.
func sendSkip(ctx context.Context, db database.Lister, downloaderID, releaseID, slotID int64, torrent bool) (map[string]bool, error) {
	followed := map[int64]bool{}
	if torrent {
		var err error
		if followed, err = mediafiles.FollowedDownloads(ctx, db); err != nil {
			return nil, err
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT id, external_id, `+rowBusy+` FROM downloads WHERE downloader_id = ? AND NOT (release_id IS ?
		AND state IN (`+activeStates+`, 'finished') AND EXISTS (SELECT 1 FROM json_each(slot_ids) WHERE value = ?))`, downloaderID, releaseID, slotID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	skip := map[string]bool{}
	for rows.Next() {
		var id int64
		var ext string
		var inUse bool
		if rows.Scan(&id, &ext, &inUse) != nil || torrent && !inUse && !followed[id] {
			continue
		}
		skip[ext] = true
	}
	return skip, rows.Err()
}

// heldBy finds the Download row that already holds an id on a Downloader (0
// when none does) and whether it is still in use, so it may not start afresh.
func heldBy(ctx context.Context, tx *sql.Tx, downloaderID int64, externalID string) (id int64, inUse bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT id, `+rowBusy+` FROM downloads WHERE downloader_id = ? AND external_id = ?`, downloaderID, externalID).Scan(&id, &inUse)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil || inUse {
		return id, inUse, err
	}
	followed, err := mediafiles.FollowedDownloads(ctx, tx)
	return id, followed[id], err
}

// The same qBittorrent instance can have several Downloader entries. Another
// live row for either hash is enough to leave this torrent alone.
func exclusiveRetry(ctx context.Context, db database.Lister, old, next int64, j Job) bool {
	followed, err := mediafiles.FollowedDownloads(ctx, db)
	if err != nil || followed[old] || !followed[next] {
		return false
	}
	rows, err := db.QueryContext(ctx, `SELECT id, `+rowBusy+` FROM downloads WHERE id <> ?
        AND external_id <> '' AND external_id COLLATE NOCASE IN (?, ?)`, old, j.ID, j.AltID)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var busy bool
		if rows.Scan(&id, &busy) != nil || busy || followed[id] {
			return false
		}
	}
	return rows.Err() == nil
}

// A previous pause could be the owner's. If a later search picks that same
// torrent, ask instead of restarting it or waiting indefinitely.
var errPausedRetry = errors.New("this earlier torrent is still paused in qBittorrent. Resume it there and try again, or choose another Release")

func (m *Manager) pausedRetry(ctx context.Context, dr domain.Downloader, slotID int64, j Job) error {
	if dr.Adapter != "qbittorrent" || j.Category == "" || j.Category != dr.Category || (j.Detail != "stoppedDL" && j.Detail != "pausedDL") {
		return nil
	}
	var reason string
	err := m.Store.Read().QueryRowContext(ctx, `SELECT coalesce(state_reason,'') FROM downloads
        WHERE downloader_id=? AND external_id=? AND category=? AND state='failed'
        AND EXISTS (SELECT 1 FROM json_each(slot_ids) WHERE value=?)`, dr.ID, j.ID, j.Category, slotID).Scan(&reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.HasPrefix(reason, StallPrefix) || strings.HasPrefix(reason, metadataTimeout) {
		return errPausedRetry
	}
	return nil
}

func (m *Manager) grabDecision(ctx context.Context, slotID, releaseID int64, reason error, by domain.Actor) error {
	if !errors.Is(reason, errPausedRetry) {
		return mediafiles.MoveSlot(ctx, m.Store, slotID, mediafiles.SlotNeedsADecision, reason.Error(), by)
	}
	return m.Store.Write(ctx, func(tx *sql.Tx) error {
		var sl mediafiles.Slot
		if err := database.Get(ctx, tx, "slots", slotID, &sl); err != nil {
			return err
		}
		if sl.State != mediafiles.SlotChosen || sl.ChosenReleaseID == nil || *sl.ChosenReleaseID != releaseID {
			return ErrNotActive
		}
		if err := mediafiles.ClearSlotDownloadTx(tx, slotID); err != nil {
			return err
		}
		return mediafiles.MoveSlotTx(tx, slotID, mediafiles.SlotNeedsADecision, reason.Error(), by)
	})
}
