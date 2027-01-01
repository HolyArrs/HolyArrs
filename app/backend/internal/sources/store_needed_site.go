package sources

import (
	"cmp"
	"context"
	"database/sql"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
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
	why := ""
	if sl.ChosenReleaseID != nil {
		why = jobs.LiveNote(ctx, q, "grab", "release_id", *sl.ChosenReleaseID, "site_wait")
	}
	return cmp.Or(why, StuckChoiceReason)
}

// StuckReasons loads all active grab site_wait notes once for a batch of Slots.
func StuckReasons(ctx context.Context, db database.Lister) map[int64]string {
	return jobs.LiveNotes(ctx, db, "grab", "release_id", "site_wait")
}

// StuckReasonFrom formats StuckReason using notes loaded by StuckReasons.
func StuckReasonFrom(notes map[int64]string, sl mediafiles.Slot) string {
	why := ""
	if sl.ChosenReleaseID != nil {
		why = notes[*sl.ChosenReleaseID]
	}
	return cmp.Or(why, StuckChoiceReason)
}
