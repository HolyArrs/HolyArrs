package downloads

import (
	"context"
	"fmt"
	"slices"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// madeFor reports whether the cached engine of d was made with the Version
// categories d has now. A change makes the engine again, so a new one counts
// without a restart (#3057), and a name typed by mistake and put back does not
// stay. The caller holds m.mu.
func (m *Manager) madeFor(d domain.Downloader) bool {
	made := m.builtWith[d.ID]
	return len(made) == len(d.VersionCategories) &&
		!slices.ContainsFunc(d.VersionCategories, func(c string) bool { return !slices.Contains(made, c) })
}

// withHeldCategories adds to d the categories of our own Downloads that may
// still be in the client. The database drops a name no Version uses once its
// Download has failed or been removed, while the torrent can still wait for its
// removal. Names we never sent to are not added. qBittorrent refuses no removal
// by category, and there the list only widens Pause all.
func (m *Manager) withHeldCategories(ctx context.Context, d domain.Downloader) (domain.Downloader, error) {
	if protocol, ok := builtInProtocol(d.Adapter); d.Adapter == "qbittorrent" || ok && protocol == "torrent" || m.Store == nil {
		return d, nil
	}
	rows, err := m.Store.Read().QueryContext(ctx, `SELECT DISTINCT category FROM downloads
		WHERE downloader_id = ? AND category != '' AND (state NOT IN ('cleaned', 'vanished') OR removal_pending IS NOT NULL)`, d.ID)
	if err != nil {
		return d, fmt.Errorf("read the categories of its downloads: %w", err)
	}
	defer rows.Close()
	held := slices.Clone(d.VersionCategories)
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return d, fmt.Errorf("read the categories of its downloads: %w", err)
		}
		if !hasCategory(held, c) {
			held = append(held, c)
		}
	}
	d.VersionCategories = held
	return d, rows.Err()
}
