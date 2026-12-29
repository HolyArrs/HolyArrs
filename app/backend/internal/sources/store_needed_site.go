package sources

import (
	"cmp"
	"context"
	"database/sql"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// NeedsSite says whether a saved Source is on a site there is no card for.
func NeedsSite(ctx context.Context, q *sql.DB) bool {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT CASE WHEN json_valid(extra) THEN json_extract(extra, '$.site') END FROM sources WHERE format = 'site'`)
	if err != nil {
		return false
	}
	defer rows.Close()
	need := false
	for rows.Next() {
		var id sql.NullString
		if rows.Scan(&id) == nil && id.String != "" && !isGeneric(id.String) && siteCard(id.String) == nil {
			need = true
		}
	}
	return need
}

// StuckReason is what a Slot that StuckChoice reports shows: that its Release
// waits for the site list, or that no Downloader has confirmed it.
func StuckReason(ctx context.Context, q database.Querier, sl mediafiles.Slot) string {
	var why sql.NullString
	if sl.ChosenReleaseID != nil {
		_ = q.QueryRowContext(ctx, `SELECT json_extract(result, '$.site_wait') FROM jobs WHERE kind = 'grab' AND state IN ('queued', 'running')
			AND json_extract(params, '$.release_id') = ? AND json_extract(result, '$.site_wait') IS NOT NULL LIMIT 1`, *sl.ChosenReleaseID).Scan(&why)
	}
	return cmp.Or(why.String, StuckChoiceReason)
}
