package downloads

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// FailUnpacked fails a finished download whose archives held programs, given
// what they held once the importer found no media in it. Programs loose in a
// download fail it as soon as its file list is read; an archive only shows them
// once it is unpacked, and the download then ends by the same rules. It reports
// whether the download ended, and calls drop before its files are removed.
func (m *Manager) FailUnpacked(ctx context.Context, downloadID int64, held []domain.SeenFile, drop func()) bool {
	files := make([]File, len(held))
	for i, f := range held {
		files[i] = File{Name: f.Name, Size: f.Size, Progress: f.Progress}
	}
	st := m.settings(ctx)
	// An archive inside the archive may hold the media.
	if !st.failDangerous || len(dangerous(files)) == 0 || archiveSetSize(files) >= mediafiles.MinVideo {
		return false
	}
	var d domain.Download
	if err := database.Get(ctx, m.Store.Read(), "downloads", downloadID, &d); err != nil || !finishedState(d.State) {
		return false
	}
	var dr domain.Downloader
	if err := database.Get(ctx, m.Store.Read(), "downloaders", d.DownloaderID, &dr); err != nil {
		return false
	}
	next, reason := d, fakeReason(files, dr.Protocol)
	next.State, next.StateReason = "failed", &reason
	st.unpacked = true
	drop()
	return m.failed(ctx, dr, d, next, st, domain.System)
}
