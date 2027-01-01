package jobs

import (
	"context"
	"database/sql"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// AddSchedule makes kind a scheduled Job, every so often. One that is there
// stays as the owner set it. A kind behind a held-back switch is added this
// way and not by a migration, so an install that never had the switch on
// has no row for it.
func (q *Queue) AddSchedule(ctx context.Context, kind string, every time.Duration) error {
	return q.s.Write(ctx, func(tx *sql.Tx) error {
		var have bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM schedules WHERE kind = ?)", kind).Scan(&have); err != nil || have {
			return err
		}
		_, err := database.Insert(tx, "schedules", &Schedule{Kind: kind, EverySeconds: int64(every / time.Second), Enabled: true}, database.System)
		return err
	})
}
