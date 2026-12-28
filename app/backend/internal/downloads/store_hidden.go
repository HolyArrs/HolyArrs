package downloads

import (
	"context"
	"database/sql"
	"log"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// The hide marks of #2547, kept on dl_items (see hidden_items.go).

// HideItems marks jobs of one Downloader hidden. A job the reader has not
// stored yet gets a bare row; the reader's next write fills it in and keeps
// the mark.
func (m *Manager) HideItems(ctx context.Context, downloaderID int64, keys []string) error {
	at := database.FormatTime(m.now())
	return m.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, k := range keys {
			if err := hideItem(tx, downloaderID, k, at); err != nil {
				return err
			}
		}
		return nil
	})
}

// hideItem marks one job hidden inside a write. The exact key uses the
// table's key; another spelling of it is looked for only when that misses.
// A job not stored yet gets a bare row (data '{}'): the reader's next write
// fills it, load never turns it into a job, and the sweep drops it when the
// Downloader never had the job.
func hideItem(tx *sql.Tx, downloaderID int64, key, at string) error {
	for _, q := range []string{
		"UPDATE dl_items SET hidden_at = ? WHERE downloader_id = ? AND key = ?",
		"UPDATE dl_items SET hidden_at = ? WHERE downloader_id = ? AND lower(key) = lower(?)",
	} {
		res, err := tx.Exec(q, at, downloaderID, key)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
	}
	_, err := tx.Exec("INSERT INTO dl_items (downloader_id, key, last_change_at, hidden_at) VALUES (?, ?, ?, ?) ON CONFLICT (downloader_id, key) DO UPDATE SET hidden_at = excluded.hidden_at",
		downloaderID, key, at, at)
	return err
}

// showItem ends the hide mark of one job inside a write.
func showItem(tx *sql.Tx, downloaderID int64, key string) error {
	_, err := tx.Exec("UPDATE dl_items SET hidden_at = NULL WHERE downloader_id = ? AND lower(key) = lower(?) AND hidden_at IS NOT NULL", downloaderID, key)
	return err
}

// jobGone says the last read of the Downloader no longer listed the job.
func (m *Manager) jobGone(ctx context.Context, downloaderID int64, key string) bool {
	var n int
	err := m.Store.Read().QueryRowContext(ctx, "SELECT COUNT(*) FROM dl_items WHERE downloader_id = ? AND lower(key) = lower(?) AND gone_at IS NOT NULL", downloaderID, key).Scan(&n)
	return err == nil && n > 0
}

// followedJobs lists the jobs of one Downloader HolyArrs has a live download
// for: its row by lower-case job id.
func (m *Manager) followedJobs(ctx context.Context, downloaderID int64) (map[string]int64, error) {
	rows, err := m.Store.Read().QueryContext(ctx, "SELECT id, external_id FROM downloads WHERE downloader_id = ? AND external_id != '' AND state NOT IN ('cleaned', 'vanished')", downloaderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id int64
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			return nil, err
		}
		out[strings.ToLower(key)] = id
	}
	return out, rows.Err()
}

// ShowItems ends the hide mark of jobs a person adds again.
func (m *Manager) ShowItems(ctx context.Context, downloaderID int64, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	return m.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, k := range keys {
			if err := showItem(tx, downloaderID, k); err != nil {
				return err
			}
		}
		return nil
	})
}

// hiddenKeys reads every hidden job for the screen, by Downloader and
// lower-case key; a failed read hides nothing.
func hiddenKeys(ctx context.Context, db *sql.DB) map[clientKey]bool {
	out, err := readHidden(ctx, db)
	if err != nil {
		log.Printf("downloads: reading hidden jobs: %v", err)
	}
	return out
}

// readHidden is hiddenKeys for a caller that must not act when the read fails.
func readHidden(ctx context.Context, db *sql.DB) (map[clientKey]bool, error) {
	out := map[clientKey]bool{}
	rows, err := db.QueryContext(ctx, "SELECT downloader_id, key FROM dl_items WHERE hidden_at IS NOT NULL")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var k string
		if err := rows.Scan(&id, &k); err != nil {
			return out, err
		}
		out[clientKey{id, strings.ToLower(k)}] = true
	}
	return out, rows.Err()
}
