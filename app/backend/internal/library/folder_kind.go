package library

import (
	"errors"
	"fmt"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
)

// FolderKind is the Library folder kind a Title kind lives in: an artist's
// is a music folder.
func FolderKind(titleKind string) string {
	kind, _ := folderKindOf(titleKind)
	return kind
}

// folderKindOf is the Library folder kind a Title kind lives in, with the
// error for a folder of another kind.
func folderKindOf(kind string) (string, error) {
	switch kind {
	case "show":
		return "show", ErrNotShowFolder
	case "artist":
		return "music", ErrNotMusicFolder
	case "book":
		return "book", ErrNotBookFolder
	}
	return "movie", ErrNotMovieFolder
}

// folderTitleKind is the title kind a folder's Pick rules must fit.
func folderTitleKind(folderKind string) string {
	if folderKind == "music" {
		return "artist"
	}
	return folderKind
}

// errFolderKindBook is ErrFolderKind while a book folder can be added.
var errFolderKindBook = fmt.Errorf("%w, or book", ErrFolderKind)

// checkFolderKind refuses a kind no Library folder can have. A book folder
// holds ebooks and audiobooks together, once the books switch is on.
func checkFolderKind(kind string) error {
	books := startup.FeatureOn(startup.Books)
	switch {
	case kind == "movie", kind == "show", kind == "music", kind == "book" && books:
		return nil
	case books:
		return errFolderKindBook
	}
	return ErrFolderKind
}

// ErrNoRulesForKind says Pick rules were given for a kind that has none yet,
// such as a book: the ones there are judge video or music, and would turn
// every ebook and audiobook down.
var ErrNoRulesForKind = errors.New("there are no Pick rules for this kind of title yet")
