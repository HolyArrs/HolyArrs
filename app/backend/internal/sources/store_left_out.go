package sources

import (
	"context"
	"database/sql"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// leftOutSQL is true for a Release left out as another title that nobody has
// picked: it is listed apart from the others (see storeLeftOut).
const leftOutSQL = "(json_extract(parsed, '$.left_out') IS 1 AND COALESCE(json_array_length(matched_slot_ids), 0) = 0)"

// leftOutOfJobs lists the left-out Releases the Jobs kept, at most maxLeftOut
// with the newest Jobs' first, and counts what their searches left out, listed or not, without those
// picked since. A sourceID other than 0 keeps only that Source's, and counts only those listed.
func leftOutOfJobs(ctx context.Context, db *sql.DB, jobIDs []any, sourceID int64) ([]domain.Release, int, error) {
	marks := "(" + strings.TrimSuffix(strings.Repeat("?,", len(jobIDs)), ",") + ")"
	where, args := "job_id IN "+marks+" AND "+leftOutSQL, append([]any{}, jobIDs...)
	if sourceID != 0 {
		where += " AND source_id = ?"
		args = append(args, sourceID)
	}
	rels, err := database.Select[domain.Release](ctx, db, "releases", where+" ORDER BY job_id DESC, id LIMIT ?", append(args, maxLeftOut)...)
	if err != nil || sourceID != 0 {
		return rels, len(rels), err
	}
	n, err := jobsLeftOut(ctx, db, marks, jobIDs)
	if err != nil {
		return rels, n, err
	}
	var picked int
	err = db.QueryRowContext(ctx, "SELECT count(*) FROM releases WHERE job_id IN "+marks+" AND json_extract(parsed, '$.left_out') IS 1 AND NOT "+leftOutSQL, jobIDs...).Scan(&picked)
	return rels, max(n-picked, len(rels)), err
}
