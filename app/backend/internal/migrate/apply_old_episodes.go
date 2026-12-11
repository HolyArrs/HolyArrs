package migrate

import (
	"log/slog"
	"path/filepath"
)

// placeWaiting places the waiting files of a show already here, in the
// folder the old app has for it, by the old app's episode list.
func (r *run) placeWaiting(id int64, t *TitlePlan) int {
	lfID := r.folderAt(filepath.Clean(filepath.FromSlash(t.Library)))
	if t.Kind != "show" || lfID == 0 {
		return 0
	}
	n, err := r.m.Library.PlaceByOldEpisodes(r.ctx, id, lfID, t.Folder, t.OldEpisodes, false, r.by)
	if err != nil {
		slog.Warn("import: waiting files not matched by the old app's episode list", "title", id, "error", err)
	}
	return n
}
