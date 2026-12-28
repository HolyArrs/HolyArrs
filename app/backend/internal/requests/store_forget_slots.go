package requests

import (
	"context"
	"database/sql"
	"encoding/json"
)

// ForgetSlotsTx drops the new-episode notices of Slots that are about to be
// deleted: a Slot takes one notice, so an old one would silence the next.
func ForgetSlotsTx(ctx context.Context, tx *sql.Tx, slotIDs []int64) error {
	gone, err := json.Marshal(slotIDs)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM new_episode_notices WHERE slot_id IN (SELECT value FROM json_each(?))", string(gone))
	return err
}
