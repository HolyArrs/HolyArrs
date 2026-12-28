package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// ForgetSlotsTx takes Slot ids about to be deleted off the Jobs made for
// them, so none of those Jobs speaks for the next Slot with the same id. The
// Jobs stay as records; one still waiting is cancelled.
func ForgetSlotsTx(ctx context.Context, tx *sql.Tx, slotIDs []int64) error {
	gone, err := json.Marshal(slotIDs)
	if err != nil {
		return err
	}
	now := database.FormatTime(time.Now())
	_, err = tx.ExecContext(ctx, `UPDATE jobs SET subject = NULL, dedupe_key = NULL,
			state = CASE WHEN state = 'queued' THEN 'cancelled' ELSE state END,
			ended_at = CASE WHEN state = 'queued' THEN ?1 ELSE ended_at END, updated_at = ?1
		WHERE json_extract(subject, '$.type') = 'slot' AND json_extract(subject, '$.id') IN (SELECT value FROM json_each(?2))`, now, string(gone))
	return err
}
