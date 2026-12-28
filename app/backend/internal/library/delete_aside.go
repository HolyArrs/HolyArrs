package library

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// planWithAside puts back what a cut-off import moved aside before the title of
// p is removed, and plans again when that brought a file back. With its files
// deleted too, a copy whose place is taken goes with the clean-up, as before.
func (s *Service) planWithAside(ctx context.Context, p RemovePlan, c RemoveChoice, by domain.Actor) (RemovePlan, error) {
	back, err := s.putBackAside(ctx, p.TitleID, 0, !c.DeleteFiles, by)
	if err != nil || !back {
		return p, err
	}
	if p, _, err = planRemove(ctx, s.Store.Read(), p.TitleID, c, s.now()); err == nil && p.otherFolder(c) {
		err = ErrOtherFolder
	}
	return p, err
}

// putBackAside looks after the copies a cut-off import moved aside, before the
// Library lets go of a title (versionID 0) or of one Version. No row says where
// such a copy waits, and once the title is removed neither the next try nor the
// clean-up looks for it any more: the clean-up would delete what is often the
// only copy.
//
// A copy goes back to its place. With record, one that cannot is written down
// as a stuck hold, so Recently deleted lists it and the clean-up keeps it. It
// says whether anything changed. The caller holds the file lock.
func (s *Service) putBackAside(ctx context.Context, titleID, versionID int64, record bool, by domain.Actor) (bool, error) {
	db := s.Store.Read()
	vs, err := database.Select[mediafiles.Version](ctx, db, "versions", "title_id = ? AND ? IN (0, id) ORDER BY id", titleID, versionID)
	if err != nil {
		return false, err
	}
	changed := false
	for _, v := range vs {
		var lf mediafiles.LibraryFolder
		if err := database.Get(ctx, db, "library_folders", v.LibraryFolderID, &lf); err != nil {
			return changed, err
		}
		if lf.LookOnly || importer.FolderThere(ctx, db, lf) != nil {
			continue // no import moves a copy there, or nobody can look
		}
		files, err := mediafiles.VersionFilePlaces(ctx, db, v.ID)
		if err != nil {
			return changed, err
		}
		for _, k := range files {
			place := filepath.Join(lf.Path, filepath.FromSlash(k.Path))
			if fi, err := os.Stat(place); err == nil && fi.Size() == k.Size {
				continue // the Library has its file
			}
			held, err := heldUnnamed(ctx, db, lf, k.Path)
			if err != nil {
				return changed, err
			}
			if held == "" {
				continue
			}
			// Another copy may fill its Slot by now: then this one is a spare.
			f, ok, err := mediafiles.FileMissedAt(ctx, db, lf.ID, k.Path)
			if err != nil {
				return changed, err
			}
			if !ok || f.VersionID != v.ID {
				continue
			}
			why := errors.New("its place is taken by another file")
			if _, lerr := os.Lstat(place); errors.Is(lerr, fs.ErrNotExist) {
				if why = errors.New("its folder leads out of the Library folder"); importer.InsideReal(lf.Path, filepath.Dir(place)) {
					why = moveFile(held, place)
				}
			}
			switch {
			case why == nil:
				err = s.setFileState(ctx, f, "present", by)
			case record:
				im := &importer.Importer{Store: s.Store}
				if s.Live != nil {
					im.Live = s.Live
				}
				err = im.RecordStuckHold(ctx, lf.Path, titleID, f, held, why, by)
			default:
				continue
			}
			if err != nil {
				return changed, err
			}
			changed = true
		}
	}
	return changed, nil
}

// heldUnnamed finds the newest copy of rel in the holding folder of lf that no
// row names. One that a row names was replaced or deleted the usual way.
func heldUnnamed(ctx context.Context, db database.Querier, lf mediafiles.LibraryFolder, rel string) (string, error) {
	hold := filepath.Join(lf.Path, importer.HoldingDir)
	days, err := os.ReadDir(hold)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	var named []string
	slices.Reverse(days) // named by date: the newest first
	for _, day := range days {
		at := filepath.Join(hold, day.Name(), filepath.FromSlash(rel))
		ents, err := os.ReadDir(filepath.Dir(at))
		if errors.Is(err, fs.ErrNotExist) || !day.IsDir() {
			continue
		} else if err != nil {
			return "", err
		}
		best, newest := "", -1
		for _, e := range ents {
			n := 0
			if e.Name() != filepath.Base(at) {
				// The holding folder adds .1 to a name it already has.
				end, ok := strings.CutPrefix(e.Name(), filepath.Base(at)+".")
				if n, err = strconv.Atoi(end); !ok || err != nil {
					continue
				}
			}
			if e.IsDir() || n <= newest {
				continue
			}
			if named == nil {
				if named, err = mediafiles.HeldPathsIn(ctx, db, lf.ID, importer.HoldingDir+"/"); err != nil {
					return "", err
				}
			}
			p := filepath.Join(filepath.Dir(at), e.Name())
			if r, err := filepath.Rel(lf.Path, p); err != nil || slices.Contains(named, filepath.ToSlash(r)) {
				continue
			}
			best, newest = p, n
		}
		if best != "" {
			return best, nil
		}
	}
	return "", nil
}
