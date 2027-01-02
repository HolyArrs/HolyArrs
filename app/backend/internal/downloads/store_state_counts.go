package downloads

import (
	"context"
	"database/sql"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// OfBookSQL asks whether the Download with an id fills a book.
var OfBookSQL = "SELECT EXISTS (SELECT 1 FROM downloads d WHERE d.id = ? AND " + mediafiles.BookSlotListSQL("d.slot_ids") + ")"

// StateCounts counts the downloads by state.
func StateCounts(ctx context.Context, db *sql.DB) (map[string]int, error) {
	rows, err := db.QueryContext(ctx, "SELECT state, count(*) FROM downloads WHERE "+mediafiles.ShownSlotListSQL("downloads.slot_ids")+" GROUP BY state")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			return nil, err
		}
		out[state] = n
	}
	return out, rows.Err()
}
