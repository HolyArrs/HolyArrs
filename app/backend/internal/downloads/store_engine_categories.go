package downloads

import (
	"context"
	"slices"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// covers reports whether the cached engine of d was made with every Version
// category d has now. One saved since makes the engine again, so it counts
// without a restart (#3057). A category that went away does not: a removal
// still to be done may need it. The caller holds m.mu.
func (m *Manager) covers(d domain.Downloader) bool {
	made := m.builtWith[d.ID]
	return !slices.ContainsFunc(d.VersionCategories, func(c string) bool { return !hasCategory(made, c) })
}

// withHeldCategories adds to d the categories of our own Downloads that may
// still be in the client. The database drops a name no Version uses once its
// Download has failed, gone or been removed, while the torrent can still wait
// for its removal. Names we never sent to are not added. qBittorrent refuses
// no removal by category, and there the list only widens Pause all.
func (m *Manager) withHeldCategories(ctx context.Context, d domain.Downloader) domain.Downloader {
	if protocol, ok := builtInProtocol(d.Adapter); d.Adapter == "qbittorrent" || ok && protocol == "torrent" || m.Store == nil {
		return d
	}
	rows, err := m.Store.Read().QueryContext(ctx, `SELECT DISTINCT category FROM downloads
		WHERE downloader_id = ? AND category != '' AND (state != 'cleaned' OR removal_pending IS NOT NULL)`, d.ID)
	if err != nil {
		return d
	}
	defer rows.Close()
	held := slices.Clone(d.VersionCategories)
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil && !hasCategory(held, c) {
			held = append(held, c)
		}
	}
	d.VersionCategories = held
	return d
}
