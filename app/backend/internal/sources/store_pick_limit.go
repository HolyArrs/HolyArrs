package sources

import (
	"context"
	"database/sql"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// pickAt is when the Source's pick number k after since was made, oldest first from 0.
func pickAt(ctx context.Context, q database.Querier, sourceID int64, since string, k int) (time.Time, error) {
	var at string
	if err := q.QueryRowContext(ctx, "SELECT at FROM ("+picksSQL+") ORDER BY at LIMIT 1 OFFSET ?",
		sourceID, since, sourceID, since, sourceID, since, k).Scan(&at); err != nil {
		return time.Time{}, err
	}
	return time.Parse(database.TimeLayout, at)
}

// releaseSourceTx reads a Release's Source, name and state.
func releaseSourceTx(ctx context.Context, tx *sql.Tx, releaseID int64) (sourceID int64, name, state string, err error) {
	err = tx.QueryRowContext(ctx, "SELECT source_id, name, state FROM releases WHERE id = ?", releaseID).Scan(&sourceID, &name, &state)
	return sourceID, name, state, err
}

// chosenSince reports whether the Source's Release of that name is chosen and changed after since.
func chosenSince(ctx context.Context, q database.Querier, sourceID int64, name, since string) (bool, error) {
	var yes bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM releases WHERE source_id = ? AND name = ? AND state = 'chosen' AND updated_at > ?)",
		sourceID, name, since).Scan(&yes)
	return yes, err
}

// noteLimitWaitTx adds the limit to a Release's verdict reasons, and reports
// whether it was not there yet.
func noteLimitWaitTx(ctx context.Context, tx *sql.Tx, releaseID int64, reason string) (bool, error) {
	res, err := tx.ExecContext(ctx, `UPDATE releases SET verdict = json_insert(json_set(verdict, '$.reasons', coalesce(json_extract(verdict, '$.reasons'), json('[]'))), '$.reasons[#]', json(?))
		WHERE id = ? AND NOT EXISTS (SELECT 1 FROM json_each(verdict, '$.reasons') WHERE json_extract(value, '$.rule') = ?)`, reason, releaseID, limitRule)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// queuedGroupRelease reads a waiting followed group Release: its Source, and
// whether it is still unsent and its group still downloads on its own.
func queuedGroupRelease(ctx context.Context, q database.Querier, id int64) (sourceID int64, wanted bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT g.source_id, g.sent_at IS NULL AND f.auto_download
		FROM group_releases g JOIN followed_groups f ON f.id = g.group_id WHERE g.id = ?`, id).Scan(&sourceID, &wanted)
	return sourceID, wanted, err
}
