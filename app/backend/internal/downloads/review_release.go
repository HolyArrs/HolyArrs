package downloads

import (
	"context"
	"database/sql"
	"log"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// releaseDecisionTx lets a Slot waiting in Review go once its download is
// gone (#1070): back to in_library with a good-enough File, better_wanted
// with a File below that, wanted without one. It returns where it went.
func releaseDecisionTx(tx *sql.Tx, slotID int64, reason string, by domain.Actor) (mediafiles.SlotState, error) {
	var hasFile, goodEnough bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM files f WHERE f.id = s.file_id AND f.state = 'present'), s.good_enough
		FROM slots s WHERE s.id = ?`, slotID).Scan(&hasFile, &goodEnough); err != nil {
		return "", err
	}
	to := mediafiles.SlotWanted
	if hasFile {
		to = mediafiles.SlotBetterWanted
		if goodEnough {
			to = mediafiles.SlotInLibrary
		}
	}
	if err := mediafiles.MoveSlotTx(tx, slotID, to, reason, by); err != nil {
		return "", err
	}
	return to, mediafiles.ClearSlotDownloadTx(tx, slotID)
}

// releaseStuckDecisions frees Slots left in Review on a download that already
// ended (removed before #1070 was fixed), once per sync and cheaply: the
// query only finds rows that are stuck.
func (m *Manager) releaseStuckDecisions(ctx context.Context) {
	if m.Store == nil {
		return
	}
	rows, err := m.Store.Read().QueryContext(ctx, `SELECT s.id FROM slots s LEFT JOIN downloads d ON d.id = s.active_download_id
		WHERE s.state = ? AND s.active_download_id IS NOT NULL AND (d.id IS NULL OR d.state IN ('cleaned', 'vanished')) LIMIT 500`,
		string(mediafiles.SlotNeedsADecision))
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	const reason = "its download was removed"
	for _, sid := range ids {
		var to mediafiles.SlotState
		err := m.Store.Write(ctx, func(tx *sql.Tx) error {
			var state string
			if err := tx.QueryRow("SELECT state FROM slots WHERE id = ?", sid).Scan(&state); err != nil || state != string(mediafiles.SlotNeedsADecision) {
				return err
			}
			var e error
			to, e = releaseDecisionTx(tx, sid, reason, domain.System)
			return e
		})
		if err != nil {
			log.Printf("downloads: free a Review row whose download is gone: %v", err)
			continue
		}
		if to != "" {
			m.publish("slot", map[string]any{"id": sid, "state": to, "reason": reason})
		}
	}
}
