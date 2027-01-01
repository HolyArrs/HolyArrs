package library

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// followLocalFiles moves the files saved beside a video (an episode's
// details file and thumbnail, a shared folder movie's artwork) after the
// video was renamed, so they keep its name and stay beside it. Like every
// other step it runs only while saving is on and the video's folder asks
// for that file; otherwise the files stay where they are. Only a file
// still exactly as HolyArrs saved it moves: one someone changed is theirs
// and stays. A new name already taken, or a link out of the Library
// folder, leaves the file in place too.
func (s *Service) followLocalFiles(ctx context.Context, fileID int64, from, to string) {
	c, on := s.localFilesOn(ctx)
	if !on {
		return
	}
	db := s.Store.Read()
	recs, err := localRecordsOfFile(ctx, db, fileID)
	if err != nil || len(recs) == 0 {
		return
	}
	var f mediafiles.File
	var v mediafiles.Version
	var lf mediafiles.LibraryFolder
	if database.Get(ctx, db, "files", fileID, &f) != nil || database.Get(ctx, db, "versions", f.VersionID, &v) != nil ||
		database.Get(ctx, db, "library_folders", v.LibraryFolderID, &lf) != nil || lf.LookOnly {
		return
	}
	nfo, art := c.For(lf.ID)
	oldStem := strings.TrimSuffix(filepath.Base(from), filepath.Ext(from))
	newStem := strings.TrimSuffix(filepath.Base(to), filepath.Ext(to))
	fromDir, toDir := filepath.Dir(from), filepath.Dir(to)
	if !importer.InsideReal(lf.Path, fromDir) || !importer.InsideReal(lf.Path, toDir) {
		return
	}
	for _, r := range recs {
		if r.State != "saved" || !strings.HasPrefix(r.Name, oldStem) {
			continue
		}
		if r.Kind == "nfo" && !nfo || r.Kind != "nfo" && !art[localArtOf(r.Kind)] {
			continue
		}
		name := newStem + r.Name[len(oldStem):]
		src, dst := filepath.Join(fromDir, r.Name), filepath.Join(toDir, name)
		if src == dst {
			continue
		}
		fp, _, err := fingerprintFile(src)
		if err != nil {
			continue
		}
		if fp != r.Fingerprint {
			s.markLocalChanged(ctx, r)
			continue
		}
		if err := moveNoClobber(src, dst, r.Fingerprint); err != nil {
			log.Printf("rename: %s stays in %s: %v", r.Name, fromDir, err)
			continue
		}
		if err := s.Store.Write(ctx, func(tx *sql.Tx) error { return renameLocal(ctx, tx, r.ID, name, s.now()) }); err != nil {
			log.Printf("rename: saved file row: %v", err)
		}
	}
}

// localArtOf is the artwork choice a row kind needs.
func localArtOf(kind string) string {
	switch {
	case kind == "thumb":
		return ArtEpisodeThumb
	case strings.HasPrefix(kind, ArtSeasonPoster+":"):
		return ArtSeasonPoster
	}
	return kind
}

// moveNoClobber moves src to dst only when nothing is at dst: a hard link
// fails on a taken name. A disk without links gets a copy made with an
// exclusive create, so a file someone puts there meanwhile wins; src goes
// only while it still holds what HolyArrs saved (fp).
func moveNoClobber(src, dst, fp string) error {
	if err := os.Link(src, dst); err == nil {
		return os.Remove(src)
	} else if errors.Is(err, fs.ErrExist) {
		return err
	}
	got, b, err := fingerprintFile(src)
	if err != nil || got != fp {
		return errLocalChanged
	}
	if err := writeNewLocalFile(dst, b); err != nil {
		return err
	}
	if got, _, err := fingerprintFile(src); err != nil || got != fp {
		// Changed during the copy: both stay, and the person's edit is kept.
		return errLocalChanged
	}
	return os.Remove(src)
}
