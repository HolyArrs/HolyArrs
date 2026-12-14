package mediafiles

import (
	"context"
	"database/sql"
	"time"
)

// PlacedAround says whether an import of the download that placed at least
// one file (done, or partly done) started before at, and whether one started
// at or after it.
func PlacedAround(ctx context.Context, db *sql.DB, downloadID int64, at time.Time) (before, after bool, err error) {
	rows, err := db.QueryContext(ctx, "SELECT created_at FROM imports WHERE download_id = ? AND state IN ('done', 'partly_done')", downloadID)
	if err != nil {
		return false, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return false, false, err
		}
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			before = before || t.Before(at)
			after = after || !t.Before(at)
		}
	}
	return before, after, rows.Err()
}
