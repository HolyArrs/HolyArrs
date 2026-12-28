package parts

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// While an import from the old apps runs, nothing searches, grabs or adds
// titles on its own: titles a list sync or downloads auto-add brought in
// mid-run were searched for although the import was about to bring their
// files (#1884). The pause is read from the moves table, not saved, so it
// ends with the import, and a move whose Job is gone (a crash or restart)
// never holds anything. An import that hands-off mode holds in the queue does
// not pause anything either: it would for as long as the mode is on.

// ImportBusySQL counts moves and undos still running. A move or undo whose
// Job is gone does not count; migrate's Recover fails it at start.
const ImportBusySQL = `SELECT count(*) FROM moves m LEFT JOIN jobs a ON a.id = m.job_id LEFT JOIN jobs u ON u.id = m.undo_job_id
	WHERE (m.state IN ('queued', 'running') AND (m.job_id IS NULL OR a.state IN ('queued', 'running')))
	OR (m.undo_state IN ('queued', 'running') AND (m.undo_job_id IS NULL OR u.state IN ('queued', 'running')))`

// importHeldSQL counts the unfinished moves whose Job waits in the queue: with
// hands-off mode on it stays there (see HandsOffKinds). An undo is not held.
const importHeldSQL = `SELECT count(*) FROM moves m JOIN jobs a ON a.id = m.job_id
	WHERE m.state IN ('queued', 'running') AND a.state = 'queued'`

// ImportHeldNote is the progress note of an import that waits because
// hands-off mode is on; the page shows it in the picked language.
const ImportHeldNote = "waits until hands-off mode is turned off"

// ImportHeld reports whether hands-off mode holds move id in the queue.
func ImportHeld(ctx context.Context, q database.Querier, id int64) bool {
	var n int
	return HandsOff(ctx, q) && q.QueryRowContext(ctx, importHeldSQL+" AND m.id = ?", id).Scan(&n) == nil && n > 0
}

// ImportPauseKinds are the Job kinds that wait while an import runs:
// automatic and held-release searches, grabs and the list syncs.
var ImportPauseKinds = map[string]bool{
	"feed_check": true, "grab_held": true, "search_missing": true, "search_album": true,
	"search_slot": true, "search_season": true, "send_group": true,
	"sync_plex_watchlists": true, "sync_wetrakr_watchlists": true, "sync_outside_lists": true,
}

// ImportRunning reports whether an import or its undo runs now or starts by
// itself; one that hands-off mode holds does neither.
func ImportRunning(ctx context.Context, q database.Querier) bool {
	busy, queued := importUnfinished(ctx, q)
	return busy && !(queued && HandsOff(ctx, q))
}

// importUnfinished reports whether an import or its undo is unfinished, and
// whether all that is left is an import waiting in the queue (both false when
// unreadable, so a broken read never stops searching).
func importUnfinished(ctx context.Context, q database.Querier) (busy, queued bool) {
	var n, w int
	if q.QueryRowContext(ctx, "SELECT ("+ImportBusySQL+"), ("+importHeldSQL+")").Scan(&n, &w) != nil {
		return false, false
	}
	return n > 0, n > 0 && w >= n
}

// importCache keeps the last importUnfinished answer for a moment, since the
// queue asks on every claim.
type importCache struct {
	at     atomic.Int64 // unix nanos of the last read
	busy   atomic.Bool
	queued atomic.Bool
}

const importCacheFor = 2 * time.Second

func (c *Control) importOn() bool {
	if c.Store == nil {
		return false
	}
	now := time.Now().UnixNano()
	if now-c.imp.at.Load() >= int64(importCacheFor) {
		busy, queued := importUnfinished(context.Background(), c.Store.Read())
		c.imp.busy.Store(busy)
		c.imp.queued.Store(queued)
		c.imp.at.Store(now)
	}
	// Hands-off mode is asked every time, not kept with the answer: turning it
	// off lets the import go on, so the pause is back at that moment.
	return c.imp.busy.Load() && !(c.imp.queued.Load() && c.HandsOffOn())
}
