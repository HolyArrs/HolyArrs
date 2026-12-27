package downloads

import (
	"context"
	"errors"
	"fmt"
	"slices"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// ownType says whether dr is a plugin that brings its own download type,
// neither torrent nor Usenet: nothing is left to seed after the import.
func ownType(dr domain.Downloader) bool {
	return dr.Adapter == "plugin" && dr.Protocol != "torrent" && dr.Protocol != "usenet"
}

// clearOwnType clears an imported download from a plugin with its own type.
// The plugin deletes the files itself, wherever it put them, so HolyArrs
// first checks that they may go, as for a torrent that is done seeding.
func (m *Manager) clearOwnType(ctx context.Context, d domain.Download, dr domain.Downloader) {
	kept, err := m.removeOwnType(ctx, d, dr)
	if errors.Is(err, ErrNotFound) {
		m.clearDone(ctx, d.ID)
		return
	}
	if err != nil {
		if refusal(err) != "" {
			// A plugin that cannot delete files never will: say so once and stop.
			m.clearDone(ctx, d.ID)
		} else if tries := m.clearLater(ctx, d.ID, err); tries > 1 || busy(err) {
			return
		}
		m.event(ctx, &d, "download_not_removed", fmt.Sprintf("Could not clear the imported download from %s: %v", dr.Name, firstLine(err.Error())))
		return
	}
	m.clearDone(ctx, d.ID)
	said := "Cleared the imported download and its files from " + dr.Name
	if kept != "" {
		said = fmt.Sprintf("Cleared the imported download from %s; its files were kept: %s", dr.Name, kept)
	}
	m.event(ctx, &d, "download_removed", said)
}

// removeOwnType removes d from its plugin and says why its files stayed, or
// "". The list is read rather than the one download: a plugin that is down
// answers that with "not found" too, and the files would go unchecked.
func (m *Manager) removeOwnType(ctx context.Context, d domain.Download, dr domain.Downloader) (kept string, err error) {
	e, err := m.engine(ctx, dr)
	if err != nil {
		return "", err
	}
	jobs, err := m.clientJobs(ctx, e, dr)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(jobs, func(j Job) bool { return j.ID == d.ExternalID })
	if i < 0 {
		return "", ErrNotFound
	}
	kept = m.keepFilesWhy(ctx, e, dr, jobs[i])
	return kept, e.Remove(ctx, d.ExternalID, kept == "")
}
