package importer

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// unpackDir is the download's unpack folder that p lies in, or "".
func unpackDir(p string, downloadID int64) string {
	for dir := filepath.Dir(p); ; {
		if filepath.Base(dir) == unpackName(downloadID) {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return ""
		}
		dir = up
	}
}

// waitingUnpacks gives, per download, the unpack folder that holds a file a
// person still has to place. A song counts while a track of its album has no
// file: beside a whole album it is a bonus track.
func (im *Importer) waitingUnpacks(ctx context.Context, ds []domain.Download) (map[int64]string, error) {
	db := im.Store.Read()
	ids := make([]int64, 0, len(ds))
	for _, d := range ds {
		ids = append(ids, d.ID)
	}
	left, err := mediafiles.LeftIn(ctx, db, ids, unpackPrefix)
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for _, d := range ds {
		for _, p := range left[d.ID] {
			if dir := unpackDir(p, d.ID); dir != "" {
				out[d.ID] = dir
			}
		}
		if out[d.ID] == "" {
			continue
		}
		if whole, err := wholeAlbum(ctx, db, d); err != nil {
			return nil, err
		} else if whole {
			delete(out, d.ID)
		}
	}
	return out, nil
}

// unpackSettled says no file in the download's unpack is still to be placed: none
// waits for a person, and none that an import meant to place failed. An episode
// the download never held does not count.
func (im *Importer) unpackSettled(ctx context.Context, d domain.Download) (bool, error) {
	waits, err := im.waitingUnpacks(ctx, []domain.Download{d})
	if err != nil || waits[d.ID] != "" {
		return false, err
	}
	imps, err := database.Select[mediafiles.Import](ctx, im.Store.Read(), "imports", "download_id = ? ORDER BY id", d.ID)
	if err != nil || len(imps) == 0 {
		return false, err
	}
	var meant []string
	for _, imp := range imps {
		for _, st := range imp.Plan {
			if st.Method == "hardlink" && unpackDir(st.SourceFile, d.ID) != "" {
				meant = append(meant, st.SourceFile)
			}
		}
	}
	placed, err := mediafiles.PlacedSince(ctx, im.Store.Read(), imps[0].ID, meant)
	if err != nil {
		return false, err
	}
	return !slices.ContainsFunc(meant, func(p string) bool { return !placed[p] }), nil
}

// wholeAlbum says a download of tracks has none left without a file.
func wholeAlbum(ctx context.Context, db *sql.DB, d domain.Download) (bool, error) {
	if tracks, err := mediafiles.TracksOnly(ctx, db, d.SlotIDs); err != nil || !tracks {
		return false, err
	}
	open, err := mediafiles.SlotsUnfilled(ctx, db, d.ID, d.SlotIDs)
	return !open, err
}

// endUnpack removes the unpack of an import that ended, unless a file in it
// waits for a person. That of a pack still coming always goes: a kept one is
// used again as it is, without the archives that arrive later.
func (im *Importer) endUnpack(ctx context.Context, d domain.Download, coming bool, remove func()) {
	if !coming {
		waits, err := im.waitingUnpacks(context.WithoutCancel(ctx), []domain.Download{d})
		if err != nil {
			log.Printf("importer: download %d: its unpacked files stay, reading what waits in them: %v", d.ID, err)
			return
		}
		if waits[d.ID] != "" {
			return
		}
	}
	remove()
}

// DropUnpacked removes what was kept unpacked of a download, by the paths its
// imports wrote down: the folder may lie at any depth of the download.
func DropUnpacked(ctx context.Context, s *database.Store, downloadID int64) {
	imps, err := database.Select[mediafiles.Import](context.WithoutCancel(ctx), s.Read(), "imports", "download_id = ?", downloadID)
	if err != nil {
		log.Printf("importer: download %d: finding its unpacked files: %v", downloadID, err)
		return
	}
	seen := map[string]bool{}
	for _, imp := range imps {
		for _, st := range imp.Plan {
			dir := unpackDir(st.SourceFile, downloadID)
			if dir == "" || seen[dir] {
				continue
			}
			seen[dir] = true
			if err := os.RemoveAll(dir); err != nil {
				log.Printf("importer: download %d: removing its unpacked files: %v", downloadID, err)
			}
		}
	}
}

// waitingFolder is dir, an unpack folder a file waits in, when Import files by
// hand may open it, or "".
func (im *Importer) waitingFolder(d domain.Download, dir string) string {
	if dir == "" || d.ReleaseID == nil || !filepath.IsAbs(dir) || UnsafeFolder(dir, im.Store.Dir()) {
		return ""
	}
	if _, err := os.Stat(dir); err != nil {
		return ""
	}
	return dir
}

const unpackPrefix = ".holyarrs-unpack-"

func unpackName(downloadID int64) string { return fmt.Sprintf("%s%d", unpackPrefix, downloadID) }
