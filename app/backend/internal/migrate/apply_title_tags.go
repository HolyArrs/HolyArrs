package migrate

import (
	"database/sql"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// movedTitleNote is what a title an earlier move made adds to its line: the
// quality its files were recorded with, and the tags the old app has for it
// now. Tags the old app gained after the first move (or that it skipped)
// reach the title on a later run, as for a title that was already here.
func (r *run) movedTitleNote(id int64, key string, t *TitlePlan) string {
	note := ""
	if t.Music == nil && (!r.dry || t.FourK != nil) {
		note = r.finishMovedTitle(id, key, t)
	}
	return note + r.mergeTitleTags(id, t.Tags)
}

// mergeTitleTags adds the imported tags to a title that is already here,
// without dropping tags set on this server. Empty when nothing changed.
func (r *run) mergeTitleTags(id int64, tags []string) string {
	tags = mediafiles.CleanTags(tags)
	if id == 0 || len(tags) == 0 {
		return ""
	}
	var cur mediafiles.Title
	if err := database.Get(r.ctx, r.m.Store.Read(), "titles", id, &cur); err != nil {
		return ""
	}
	have := mediafiles.CleanTags(cur.Tags)
	merged := unionTags(have, tags)
	if slices.Equal(merged, have) {
		return ""
	}
	added := strings.Join(merged[len(have):], ", ")
	if r.dry {
		return "; tags would be added: " + added
	}
	cur.Tags = merged
	if err := r.m.Store.Write(r.ctx, func(tx *sql.Tx) error {
		return database.Update(tx, "titles", &cur, r.by)
	}); err != nil {
		return ""
	}
	return "; tags added: " + added
}
