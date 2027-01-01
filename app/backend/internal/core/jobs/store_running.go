package jobs

import (
	"context"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// RunningFor says whether a Job of the kind is running for one of the
// subjects (Slots for a Slot search, seasons or albums for theirs).
func RunningFor(ctx context.Context, q database.Querier, kind string, subjectIDs []int64) (bool, error) {
	if len(subjectIDs) == 0 {
		return false, nil
	}
	ids, err := json.Marshal(subjectIDs)
	if err != nil {
		return false, err
	}
	var running bool
	err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM jobs WHERE kind = ? AND state = 'running'
		AND json_extract(subject, '$.id') IN (SELECT value FROM json_each(?)))`, kind, string(ids)).Scan(&running)
	return running, err
}

// KindRunning says whether a Job of the kind is running.
func KindRunning(ctx context.Context, q database.Querier, kind string) (bool, error) {
	var running bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM jobs WHERE kind = ? AND state = 'running')", kind).Scan(&running)
	return running, err
}

// RunningSubject is the subject id of the oldest Job of the kind running right
// now, 0 when none runs.
func RunningSubject(ctx context.Context, q database.Querier, kind string) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, "SELECT COALESCE((SELECT json_extract(subject, '$.id') FROM jobs WHERE kind = ? AND state = 'running' ORDER BY id LIMIT 1), 0)", kind).Scan(&id)
	return id, err
}

// CountRunning counts the Jobs of the kind running right now.
func CountRunning(ctx context.Context, q database.Querier, kind string) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE kind = ? AND state = 'running'", kind).Scan(&n)
	return n, err
}

// ActiveIDsByKindSQL uses unary +kind so SQLite scans the narrow jobs_next
// (state, priority, run_after) index instead of all historical jobs of kind.
const ActiveIDsByKindSQL = `SELECT id FROM jobs WHERE +kind = ? AND state IN ('queued', 'running') ORDER BY id ASC LIMIT ?`

// ActiveIDsByKind returns the IDs of queued or running Jobs of kind, clamped to 1..1000.
func ActiveIDsByKind(ctx context.Context, q database.Lister, kind string, limit int) ([]int64, error) {
	limit = max(1, min(limit, 1000))
	rows, err := q.QueryContext(ctx, ActiveIDsByKindSQL, kind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
