package library

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// diskListMax caps each list of a disk check; a second check gives the rest.
const diskListMax = 500

// DiskEntry is one File record that does not match the disk.
type DiskEntry struct {
	FileID int64  `json:"file_id"`
	Title  string `json:"title"`
	Path   string `json:"path"`
}

// DiskTitle is a title with File records and none of those files on disk.
type DiskTitle struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Files int    `json:"files"`
}

// DiskReport compares one Library folder's records with its disk. The totals
// count everything found; the lists stop at diskListMax.
type DiskReport struct {
	FolderID int64 `json:"folder_id"`
	// Reason is why the folder cannot be read; nothing is compared then.
	Reason string `json:"reason,omitempty"`
	// Empty: the folder holds nothing although files are known in it, as
	// after a dropped mount.
	Empty   bool        `json:"empty"`
	Checked int         `json:"checked"`
	Unread  int         `json:"unread"`
	Gone    []DiskEntry `json:"gone"`
	Back    []DiskEntry `json:"back"`
	Titles  []DiskTitle `json:"titles"`
	GoneN   int         `json:"gone_total"`
	BackN   int         `json:"back_total"`
	TitlesN int         `json:"titles_total"`
	// NoFiles counts titles that use this folder and have no File record.
	NoFiles int `json:"no_files"`
}

// DiskFix names the records to bring in line with the disk.
type DiskFix struct {
	Missing []int64 `json:"missing"`
	Present []int64 `json:"present"`
	// FolderEmpty says the owner saw the folder is empty and still wants it.
	FolderEmpty bool `json:"folder_empty"`
}

// DiskFixed counts what a fix changed; Skipped records no longer fit.
type DiskFixed struct {
	Missing int `json:"missing"`
	Present int `json:"present"`
	Skipped int `json:"skipped"`
}

// ErrFolderEmpty refuses to mark files missing in an empty folder unasked.
var ErrFolderEmpty = errors.New("the folder is empty; check that the drive or share is mounted, then confirm")

type diskState int

const (
	diskThere diskState = iota
	diskGone
	diskUnknown
)

func lookOnDisk(root, rel string) diskState {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	switch {
	case err == nil:
		return diskThere
	case errors.Is(err, fs.ErrNotExist):
		return diskGone
	}
	return diskUnknown
}

// CheckDisk compares a Library folder's File records with the disk. It only
// reads: nothing on disk or in the database changes.
func (s *Service) CheckDisk(ctx context.Context, folderID int64) (DiskReport, error) {
	db := s.Store.Read()
	r := DiskReport{FolderID: folderID, Gone: []DiskEntry{}, Back: []DiskEntry{}, Titles: []DiskTitle{}}
	var lf mediafiles.LibraryFolder
	if err := database.Get(ctx, db, "library_folders", folderID, &lf); err != nil {
		return r, err
	}
	files, err := mediafiles.DiskFolderFiles(ctx, db, folderID)
	if err != nil {
		return r, err
	}
	if r.NoFiles, err = mediafiles.TitlesWithoutFiles(ctx, db, folderID); err != nil {
		return r, err
	}
	switch unreachable(lf.Path, len(files)) {
	case "":
	case "the folder is empty":
		r.Empty = true
	default:
		r.Reason = "the folder is not there or cannot be read"
		return r, nil
	}
	versions := map[int64]mediafiles.Title{}
	titleOf := func(versionID int64) (mediafiles.Title, error) {
		if t, ok := versions[versionID]; ok {
			return t, nil
		}
		var v mediafiles.Version
		var t mediafiles.Title
		if err := database.Get(ctx, db, "versions", versionID, &v); err != nil {
			return t, err
		}
		err := database.Get(ctx, db, "titles", v.TitleID, &t)
		versions[versionID] = t
		return t, err
	}
	var lost []int64 // titles with a file off disk here, in the order found
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		r.Checked++
		at := lookOnDisk(lf.Path, f.RelativePath)
		if at == diskUnknown {
			r.Unread++
			continue
		}
		t, err := titleOf(f.VersionID)
		if err != nil {
			return r, err
		}
		if at == diskGone && !slices.Contains(lost, t.ID) {
			lost = append(lost, t.ID)
		}
		e := DiskEntry{FileID: f.ID, Title: t.Name, Path: f.RelativePath}
		switch {
		case at == diskGone && f.State == "present":
			r.GoneN++
			if len(r.Gone) < diskListMax {
				r.Gone = append(r.Gone, e)
			}
		case at == diskThere && f.State == "missing":
			r.BackN++
			if len(r.Back) < diskListMax {
				r.Back = append(r.Back, e)
			}
		}
	}
	for _, id := range lost {
		t, n, err := s.titleOffDisk(ctx, id)
		if err != nil {
			return r, err
		}
		if n == 0 {
			continue
		}
		r.TitlesN++
		if len(r.Titles) < diskListMax {
			r.Titles = append(r.Titles, DiskTitle{ID: id, Name: t, Files: n})
		}
	}
	return r, nil
}

// titleOffDisk gives a title's name and File record count when every one of
// its files, in every Library folder, is certainly not on disk; 0 otherwise.
func (s *Service) titleOffDisk(ctx context.Context, titleID int64) (string, int, error) {
	places, err := mediafiles.TitleFilePlaces(ctx, s.Store.Read(), titleID)
	if err != nil || len(places) == 0 {
		return "", 0, err
	}
	readable := map[string]bool{}
	for _, p := range places {
		ok, seen := readable[p.Root]
		if !seen {
			ok = unreachable(p.Root, 0) == ""
			readable[p.Root] = ok
		}
		if !ok || lookOnDisk(p.Root, p.Path) != diskGone {
			return "", 0, nil
		}
	}
	return places[0].Title, len(places), nil
}

// FixDisk marks the named files missing or present, as a rescan would, after
// looking at each again. No file is touched and no record is deleted.
func (s *Service) FixDisk(ctx context.Context, folderID int64, fix DiskFix, by domain.Actor) (DiskFixed, error) {
	var res DiskFixed
	err := s.withRescanLocks(ctx, func() error {
		db := s.Store.Read()
		var lf mediafiles.LibraryFolder
		if err := database.Get(ctx, db, "library_folders", folderID, &lf); err != nil {
			return err
		}
		files, err := mediafiles.DiskFolderFiles(ctx, db, folderID)
		if err != nil {
			return err
		}
		why := unreachable(lf.Path, len(files))
		if why == "the folder is empty" && len(fix.Missing) > 0 && !fix.FolderEmpty {
			return ErrFolderEmpty
		}
		if why != "" && why != "the folder is empty" {
			res.Skipped = len(fix.Missing) + len(fix.Present)
			return nil
		}
		byID := map[int64]mediafiles.File{}
		for _, f := range files {
			byID[f.ID] = f
		}
		for _, id := range fix.Missing {
			f, ok := byID[id]
			if !ok || f.State != "present" || lookOnDisk(lf.Path, f.RelativePath) != diskGone {
				res.Skipped++
				continue
			}
			if err := s.setFileState(ctx, f, "missing", by); err != nil {
				return err
			}
			res.Missing++
			if err := s.unkeepDeleted(ctx, lf, f, by); err != nil {
				return err
			}
			if err := s.lookAgainDeleted(ctx, lf, f, by); err != nil {
				return err
			}
		}
		for _, id := range fix.Present {
			f, ok := byID[id]
			if !ok || f.State != "missing" || lookOnDisk(lf.Path, f.RelativePath) != diskThere {
				res.Skipped++
				continue
			}
			if err := s.setFileState(ctx, f, "present", by); err != nil {
				return err
			}
			res.Present++
		}
		return nil
	})
	return res, err
}
