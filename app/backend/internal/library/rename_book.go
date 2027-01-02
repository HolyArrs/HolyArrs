package library

import (
	"cmp"
	"context"
	"database/sql"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// bookRenamePlan prepares the naming facts and target paths for every main
// File of a book Title, ordered by Version and part number so multipart
// audiobooks plan and preview in order.
func bookRenameTargets(ctx context.Context, db Reader, ns mediafiles.NamingSettings, t mediafiles.Title, files []mediafiles.File, versions map[int64]mediafiles.Version) ([]mediafiles.File, map[int64]string, error) {
	meta, err := mediafiles.BookNamingMetaOf(ctx, db, t.ID)
	if err != nil {
		return nil, nil, err
	}
	ordered := slices.Clone(files)
	slices.SortStableFunc(ordered, func(a, b mediafiles.File) int {
		return cmp.Or(
			cmp.Compare(a.VersionID, b.VersionID),
			cmp.Compare(a.BookPart(), b.BookPart()),
			cmp.Compare(a.RelativePath, b.RelativePath),
			cmp.Compare(a.ID, b.ID),
		)
	})
	// Count main files per Version so multipart audiobooks use BookPartPattern.
	byVer := map[int64][]mediafiles.File{}
	for _, f := range ordered {
		byVer[f.VersionID] = append(byVer[f.VersionID], f)
	}
	year := 0
	if t.Year != nil {
		year = *t.Year
	}
	// Resolve each Version's base folder; two copies of the same form whose
	// pattern gives the same folder keep the second copy's [label].
	verFolder := map[int64]string{}
	seenSameFormat := map[[2]string]int64{} // [book_format, lower(folder)] -> first version id
	var verIDs []int64
	for vid := range byVer {
		verIDs = append(verIDs, vid)
	}
	slices.SortFunc(verIDs, func(a, b int64) int {
		va, vb := versions[a], versions[b]
		if va.IsMain != vb.IsMain {
			if va.IsMain {
				return -1
			}
			return 1
		}
		return cmp.Compare(a, b)
	})
	for _, vid := range verIDs {
		v := versions[vid]
		bf := bookFactsFor(t, year, v, meta, "", 0, 1)
		folder := mediafiles.BookFolderPath(ns, bf)
		key := [2]string{v.BookFormat, strings.ToLower(folder)}
		if other, exists := seenSameFormat[key]; exists && other != v.ID && v.Label != "" {
			if cand := folder + " [" + mediafiles.CleanWith(ns.For(mediafiles.PartBooks), v.Label) + "]"; len(cand) <= 200 {
				folder = cand
			}
		}
		seenSameFormat[[2]string{v.BookFormat, strings.ToLower(folder)}] = v.ID
		verFolder[vid] = folder
	}
	targets := make(map[int64]string, len(ordered))
	for _, vid := range verIDs {
		v := versions[vid]
		vfiles := byVer[vid]
		folder := verFolder[vid]
		total := len(vfiles)
		for i, f := range vfiles {
			part := 0
			if total > 1 && v.BookFormat == mediafiles.BookAudiobook {
				part = f.BookPart()
				if part <= 0 {
					part = i + 1
				}
			}
			parts := 1
			if v.BookFormat == mediafiles.BookAudiobook {
				parts = total
			}
			bf := bookFactsFor(t, year, v, meta, path.Ext(f.RelativePath), part, parts)
			targets[f.ID] = path.Join(folder, mediafiles.BookFile(ns, bf))
		}
	}
	return ordered, targets, nil
}

func bookFactsFor(t mediafiles.Title, year int, v mediafiles.Version, meta mediafiles.BookNamingMeta, ext string, part, parts int) mediafiles.BookFacts {
	bf := mediafiles.BookFacts{
		Author:       meta.Author,
		AuthorSort:   meta.AuthorSort,
		Title:        t.Name,
		Series:       meta.Series,
		SeriesNumber: meta.SeriesNumber,
		Year:         year,
		Part:         part,
		Parts:        parts,
		Ext:          ext,
	}
	if ed, ok := mediafiles.ShownBookEdition(v, meta.Editions); ok {
		if v.BookFormat == mediafiles.BookAudiobook && len(ed.Narrators) > 0 {
			bf.Narrator = strings.Join(ed.Narrators, ", ")
		}
		if v.BookEditionID != nil && ed.Name != "" && !strings.EqualFold(strings.TrimSpace(ed.Name), strings.TrimSpace(t.Name)) {
			bf.Edition = ed.Name
		}
	}
	return bf
}

// emptyOldBookFolder moves companion files (cover.jpg, notes, booklets) from
// a book's old folder d to its new folder nd once every main File has left d,
// then removes d and any empty parent folders up to the Library folder root.
func (s *Service) emptyOldBookFolder(ctx context.Context, d, nd, toRel string) {
	lfID, root, ok := mediafiles.BookFolderMoveInfo(ctx, s.Store.Read(), toRel)
	if !ok || !importer.InsideReal(root, d) || !isPlainDir(d) || !isPlainDir(nd) {
		return
	}
	if a, err := os.Stat(d); err == nil {
		if b, err := os.Stat(nd); err == nil && os.SameFile(a, b) {
			return
		}
	}
	rel, err := filepath.Rel(root, d)
	if err != nil {
		return
	}
	rel = filepath.ToSlash(rel)
	if rel == "." || rel == "" {
		return
	}
	hasLive, err := mediafiles.BookFolderHasLiveMain(ctx, s.Store.Read(), lfID, rel)
	if err != nil || hasLive {
		return // another copy or unmoved part still lives in this folder
	}
	companions, err := mediafiles.BookCompanionRowsIn(ctx, s.Store.Read(), lfID, rel)
	if err != nil {
		return
	}
	ownCompanions := map[string]bool{}
	for _, p := range companions {
		if top, _, _ := strings.Cut(strings.TrimPrefix(p, rel+"/"), "/"); top != "" {
			ownCompanions[strings.ToLower(top)] = true
		}
	}
	moveBookCompanions(d, nd, ownCompanions)
	if nrel, err := filepath.Rel(root, nd); err == nil && len(companions) > 0 {
		nrel = filepath.ToSlash(nrel)
		moved := map[int64]string{}
		for id, p := range companions {
			np := nrel + p[len(rel):]
			if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(np))); err == nil {
				moved[id] = np
			}
		}
		if len(moved) > 0 {
			_ = s.Store.Write(ctx, func(tx *sql.Tx) error {
				return mediafiles.MoveFileRowsTx(ctx, tx, moved)
			})
		}
	}
	removeEmptyBookDirs(root, rel)
}

// moveBookCompanions moves plain companion files and non-symlink subfolders
// (such as cover.jpg or metadata files) from a book's emptied folder to its
// new folder. Unrelated book, audio, and video files, folders holding them,
// links, HolyArrs ID files, and anything already named in the target stay put.
func moveBookCompanions(from, to string, ownCompanions map[string]bool) {
	ents, err := os.ReadDir(from)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.Type()&os.ModeSymlink != 0 || (!e.IsDir() && !e.Type().IsRegular()) {
			continue
		}
		src := filepath.Join(from, e.Name())
		if isOwnIDFile(src) {
			continue
		}
		if e.IsDir() {
			if hasBookOrMediaOrSymlinkUnder(src) {
				continue
			}
		} else if !ownCompanions[strings.ToLower(e.Name())] && isBookOrMediaFile(e.Name()) {
			continue
		}
		dst := filepath.Join(to, e.Name())
		if _, err := os.Lstat(dst); err == nil {
			continue
		}
		if err := os.Rename(src, dst); err != nil {
			log.Printf("rename: %s stays in %s: %v", e.Name(), from, err)
		}
	}
}

func isBookOrMediaFile(name string) bool {
	ext := filepath.Ext(name)
	return importer.IsBookFile(name) || importer.IsAudio(ext) || importer.IsVideo(ext)
}

func hasBookOrMediaOrSymlinkUnder(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.Type()&os.ModeSymlink != 0 {
			found = true
			return filepath.SkipAll
		}
		if !e.IsDir() && (isBookOrMediaFile(e.Name()) || isOwnIDFile(p)) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// removeEmptyBookDirs removes an emptied book folder and any emptied series
// or author folders above it, stopping below the Library folder root.
func removeEmptyBookDirs(root, rel string) {
	parts := strings.Split(rel, "/")
	for i := len(parts); i > 0; i-- {
		d := filepath.Join(root, filepath.FromSlash(strings.Join(parts[:i], "/")))
		if fi, err := os.Lstat(d); err != nil || !fi.IsDir() || !importer.InsideReal(root, d) {
			return
		}
		if os.Remove(d) != nil {
			return
		}
	}
}
