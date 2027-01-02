package migrate

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// libraryFolders reads this server's Library folders, in the order they were added.
func libraryFolders(ctx context.Context, st *database.Store) []FolderPlan {
	var out []FolderPlan
	if rows, err := st.Read().QueryContext(ctx, "SELECT path, kind FROM library_folders WHERE "+mediafiles.ShownFoldersSQL()+" ORDER BY id"); err == nil {
		for rows.Next() {
			var f FolderPlan
			if rows.Scan(&f.Path, &f.Kind) == nil {
				out = append(out, f)
			}
		}
		rows.Close()
	}
	return out
}

// folderAt is the id of the Library folder at path here (0: none).
func (r *run) folderAt(lib string) int64 {
	return r.id("SELECT id FROM library_folders WHERE path = ?", lib)
}

// bookFolderAt returns the id of the book Library folder at clean (0: none).
func (r *run) bookFolderAt(clean string) int64 {
	return r.id("SELECT id FROM library_folders WHERE path = ? AND kind = 'book'", clean)
}

// firstBookFolder returns the first book Library folder here (preferring writable).
func (r *run) firstBookFolder() (int64, string) {
	var id int64
	var here string
	if err := r.m.Store.Read().QueryRowContext(r.ctx, "SELECT id, path FROM library_folders WHERE kind = 'book' ORDER BY look_only, id LIMIT 1").Scan(&id, &here); err == nil && id != 0 {
		return id, here
	}
	return 0, ""
}
