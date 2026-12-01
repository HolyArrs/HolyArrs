package library

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// RelinkFolder points a Version at the folder its title now has on disk,
// after it was renamed or moved outside HolyArrs. The Version's files keep
// their names and follow the new folder, then the title is scanned again so
// the ones found there are present again. Nothing on disk changes.
func (s *Service) RelinkFolder(ctx context.Context, titleID, versionID int64, folder string, by domain.Actor) (RescanResult, error) {
	if err := s.relinkFolder(ctx, titleID, versionID, folder, by); err != nil {
		return RescanResult{}, err
	}
	return s.RescanTitle(ctx, titleID, by)
}

func (s *Service) relinkFolder(ctx context.Context, titleID, versionID int64, folder string, by domain.Actor) error {
	unlock := s.Store.LockFiles()
	defer unlock()
	v, err := versionOf(ctx, s.Store.Read(), titleID, versionID)
	if err != nil {
		return err
	}
	var t mediafiles.Title
	if err := database.Get(ctx, s.Store.Read(), "titles", titleID, &t); err != nil {
		return err
	}
	if t.State == "removed" {
		return fmt.Errorf("%w: choose a title in the Library", ErrCopyChoice)
	}
	if v.SharedFolder || v.FolderName == "" {
		return fmt.Errorf("%w: this Version has no folder of its own to point elsewhere", ErrCopyChoice)
	}
	var lf mediafiles.LibraryFolder
	if err := database.Get(ctx, s.Store.Read(), "library_folders", v.LibraryFolderID, &lf); err != nil {
		return err
	}
	next := path.Clean(strings.ReplaceAll(strings.TrimSpace(folder), `\`, "/"))
	if next == "." || !filepath.IsLocal(filepath.FromSlash(next)) {
		return fmt.Errorf("%w: type the folder's name as it is inside %s", ErrCopyChoice, lf.Path)
	}
	abs := filepath.Join(lf.Path, filepath.FromSlash(next))
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() || !importer.InsideReal(lf.Path, abs) {
		return fmt.Errorf("%w: there is no folder %q inside %s", ErrCopyChoice, next, lf.Path)
	}
	old := v.FolderName
	if next == old {
		return nil
	}
	// The Version's own folder in another case is not another title's.
	taken, err := mediafiles.VersionFolderTaken(ctx, s.Store.Read(), lf.ID, next)
	if err != nil {
		return err
	}
	if taken && !strings.EqualFold(next, old) {
		return fmt.Errorf("%w: another title already uses the folder %q", ErrCopyChoice, next)
	}
	if nested, err := mediafiles.VersionFolderNested(ctx, s.Store.Read(), lf.ID, v.ID, next); err != nil {
		return err
	} else if nested {
		return fmt.Errorf("%w: the folder %q holds or sits inside another title's folder", ErrCopyChoice, next)
	}
	now := database.FormatTime(s.now())
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		return mediafiles.RelinkVersionFolderTx(tx, v.ID, old, next, now, ActorText(by))
	})
}
