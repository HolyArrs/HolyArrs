package downloads

import (
	"context"
	"database/sql"
	"strings"
)

// settleRemovalTx records what still waits for the Downloader after a person
// removed a download: a removal to ask for, or nothing when they chose Leave
// it there. A wait to clear an imported job takes its files, so it ends too
// when the person keeps them.
func settleRemovalTx(tx *sql.Tx, id int64, c RemoveChoice, gone, later bool) error {
	if !c.DeleteFiles {
		if _, err := tx.Exec("UPDATE downloads SET clear_retry_at = NULL, clear_tries = 0, clear_error = '' WHERE id = ?", id); err != nil {
			return err
		}
	}
	// With the Downloader gone there is nothing to ask it.
	if gone && !c.stays() {
		return nil
	}
	var pending any // nil: nothing to ask
	switch {
	case c.stays():
	case later:
		pending = removalCheckLater
	case c.DeleteFiles:
		pending = 1
	default:
		pending = 0
	}
	_, err := tx.Exec("UPDATE downloads SET removal_pending = ?, removal_retry_at = NULL, removal_tries = 0, removal_refused = '' WHERE id = ?", pending, id)
	return err
}

// letGoJobs lists the jobs of one Downloader whose download here a person or
// the Downloader ended, by lower-case id. One the Downloader still has is the
// person's own: left there, moved out, or added again.
func (m *Manager) letGoJobs(ctx context.Context, downloaderID int64) (map[string]bool, error) {
	rows, err := m.Store.Read().QueryContext(ctx, "SELECT external_id FROM downloads WHERE downloader_id = ? AND state = 'cleaned' AND external_id != ''", downloaderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[strings.ToLower(id)] = true
	}
	return out, rows.Err()
}
