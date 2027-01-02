package mediafiles

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
)

// ShownFoldersSQL is the condition on library_folders for the folders people
// see and the timed work looks at. A books folder drops out while the books
// switch is off, and its row stays as it is. Reads that only keep a path safe
// (is it inside a Library folder?) leave this out and see every folder.
func ShownFoldersSQL() string {
	if startup.FeatureOn(startup.Books) {
		return "1 = 1"
	}
	return "kind != 'book'"
}

// HeldBack says the folder is one ShownFoldersSQL leaves out.
func (f LibraryFolder) HeldBack() bool {
	return f.Kind == "book" && !startup.FeatureOn(startup.Books)
}

// FolderHeldBack says whether the Library folder id is held back.
func FolderHeldBack(ctx context.Context, q database.Querier, id int64) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM library_folders WHERE id = ? AND NOT ("+ShownFoldersSQL()+")", id).Scan(&n)
	return n > 0, err
}
