package discover

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// AddPluginTrackFiles gives a plugin the file linked to each track Slot when
// the file sits inside a folder the owner granted that plugin: File carries
// only RelativePath (inside that folder, forward slashes, as the plugin finds
// it under its folder) and Size. Other callers, and files outside the
// plugin's folders, are left as they were.
func AddPluginTrackFiles(ctx context.Context, db *sql.DB, slots map[int64][]shows.EpisodeSlot, granted func(plugin string) []string) {
	who, ok := webserver.From(ctx)
	if !ok || who.Via != "plugin" || who.PluginID == "" || granted == nil {
		return
	}
	roots := granted(who.PluginID)
	if len(roots) == 0 {
		return
	}
	for _, sl := range slots {
		for i := range sl {
			if sl[i].FileID == nil {
				continue
			}
			var root, rel string
			var size int64
			err := db.QueryRowContext(ctx, `SELECT lf.path, f.relative_path, f.size FROM files f JOIN versions v ON v.id = f.version_id
				JOIN library_folders lf ON lf.id = v.library_folder_id WHERE f.id = ? AND f.state = 'present'`, *sl[i].FileID).Scan(&root, &rel, &size)
			if err != nil {
				continue
			}
			real, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil {
				continue // a link out of the folder does not count as inside it
			}
			if inner, ok := relInside(real, roots); ok {
				sl[i].File = &mediafiles.File{RelativePath: inner, Size: size}
			}
		}
	}
}

// relInside is p's path inside the first of roots that holds it.
func relInside(p string, roots []string) (string, bool) {
	p = filepath.Clean(p)
	for _, r := range roots {
		r = filepath.Clean(r)
		rel, err := filepath.Rel(r, p)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return filepath.ToSlash(rel), true
		}
	}
	return "", false
}
