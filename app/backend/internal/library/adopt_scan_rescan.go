package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// withRescanLocks runs fn while holding the adopt and file locks, releasing
// both via defer so panics and context cancellations never leak a lock.
func (s *Service) withRescanLocks(ctx context.Context, fn func() error) error {
	open, err := s.lockAdopt(ctx)
	if err != nil {
		return err
	}
	defer open()
	unlock, err := s.Store.LockFilesCtx(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

// rescanFolderChunked rescans one Library folder without holding the file lock
// across slow disk stat and directory walks. Every state mutation and newly
// found file is re-verified against the database and disk after re-acquiring
// the locks so concurrent adds, imports, renames, and removals stay safe.
func (s *Service) rescanFolderChunked(ctx context.Context, id int64, res *RescanResult, backfillLeft *int, by domain.Actor) error {
	var lf mediafiles.LibraryFolder
	var files []mediafiles.File
	var exists bool
	if err := s.withRescanLocks(ctx, func() error {
		db := s.Store.Read()
		if err := database.Get(ctx, db, "library_folders", id, &lf); err != nil {
			if errors.Is(err, database.ErrNotFound) {
				return nil
			}
			return err
		}
		var err error
		files, err = mediafiles.FolderRescanFiles(ctx, db, lf.ID)
		if err != nil {
			return err
		}
		exists = true
		return nil
	}); err != nil {
		return err
	}
	if !exists {
		return nil
	}
	res.Folders++

	// Phase 2: unlocked disk reachability, stat, and header inspection.
	if why := unreachable(lf.Path, len(files)); why != "" {
		res.Unreachable++
		s.Emit(ctx, &domain.Event{Actor: by, Kind: domain.EventFolderUnreachable,
			Summary: "Library folder " + lf.Label + " cannot be reached (" + why + "); no file was marked missing",
			Data:    map[string]any{"library_folder_id": lf.ID, "path": lf.Path, "reason": why}})
		return nil
	}

	type fileChange struct {
		f  mediafiles.File
		to string
	}
	type fileInspect struct {
		f        mediafiles.File
		info     map[string]any
		replaced bool
	}

	knownPaths := make(map[string]bool, len(files))
	hasUnlinkedFound := map[int64]bool{}
	var changes []fileChange
	var inspected []fileInspect
	present := 0

	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		knownPaths[strings.ToLower(f.RelativePath)] = true
		if f.State == "present" && f.Origin == "found" && len(f.SlotIDs) == 0 && !f.Protected {
			hasUnlinkedFound[f.VersionID] = true
		}
		_, statErr := os.Stat(filepath.Join(lf.Path, filepath.FromSlash(f.RelativePath)))
		if lf.Kind != "music" && f.Role == "main" && statErr == nil {
			backfill := *backfillLeft > 0 && importer.NeedsFacts(f.MediaInfo)
			info, changed := InspectLibraryVideo(lf.Path, f.RelativePath, f.MediaInfo, backfill)
			replaced := changed && fileReplacedInPlace(f, info) || info != nil && namesOtherResolution(f, info)
			if changed || replaced {
				inspected = append(inspected, fileInspect{f: f, info: info, replaced: replaced})
				if backfill {
					(*backfillLeft)--
				}
			}
		}
		if f.State == "present" {
			present++
		}
		switch {
		case f.State == "present" && errors.Is(statErr, os.ErrNotExist):
			changes = append(changes, fileChange{f, "missing"})
		case f.State == "missing" && statErr == nil:
			changes = append(changes, fileChange{f, "present"})
		}
	}

	// Phase 3: re-acquire locks, re-verify any changed files, enforce the
	// folder-wide mass-gone guard, and write state transitions.
	if len(changes) > 0 {
		folderRemoved := false
		if err := s.withRescanLocks(ctx, func() error {
			db := s.Store.Read()
			var curLF mediafiles.LibraryFolder
			if err := database.Get(ctx, db, "library_folders", lf.ID, &curLF); err != nil {
				if errors.Is(err, database.ErrNotFound) {
					folderRemoved = true
					return nil
				}
				return err
			}
			if curLF.Path != lf.Path {
				folderRemoved = true
				return nil
			}
			lf = curLF

			var verified []fileChange
			var goneFiles []mediafiles.File
			gone := 0
			for _, c := range changes {
				var cur mediafiles.File
				if err := database.Get(ctx, db, "files", c.f.ID, &cur); err != nil {
					if errors.Is(err, database.ErrNotFound) {
						continue
					}
					return err
				}
				if cur.State != c.f.State || cur.RelativePath != c.f.RelativePath {
					continue
				}
				_, statErr := os.Stat(filepath.Join(lf.Path, filepath.FromSlash(cur.RelativePath)))
				if c.to == "missing" {
					if !errors.Is(statErr, os.ErrNotExist) {
						continue
					}
					gone++
					goneFiles = append(goneFiles, cur)
				} else if statErr != nil {
					continue
				}
				verified = append(verified, fileChange{f: cur, to: c.to})
			}

			if gone >= 2 {
				gone -= replacedInPlace(lf, goneFiles, knownPaths)
			}
			massGone := (gone >= 2 && gone == present) || (gone >= massGoneMin && gone*2 > present)
			if massGone {
				res.Unreachable++
				s.Emit(ctx, &domain.Event{Actor: by, Kind: domain.EventFolderUnreachable,
					Summary: fmt.Sprintf("Library folder %s: %d of %d files are gone at once; is a drive or share not mounted? No file was marked missing", lf.Label, gone, present),
					Data:    map[string]any{"library_folder_id": lf.ID, "path": lf.Path, "reason": "most files gone at once", "gone": gone, "known": present}})
			}
			for _, c := range verified {
				if c.to == "missing" && massGone {
					continue
				}
				if c.to == "missing" {
					res.Missing++
				} else {
					res.Back++
				}
				if err := s.setFileState(ctx, c.f, c.to, by); err != nil {
					return err
				}
				if c.to == "missing" {
					if err := s.unkeepDeleted(ctx, lf, c.f, by); err != nil {
						return err
					}
					if err := s.lookAgainDeleted(ctx, lf, c.f, by); err != nil {
						return err
					}
				}
			}
			return nil
		}); err != nil {
			return err
		}
		if folderRemoved {
			return nil
		}
	}

	// Apply metadata inspection updates one lock window per file so a 200-file
	// backfill never holds the file lock across a burst of writes.
	for _, ins := range inspected {
		if err := ctx.Err(); err != nil {
			return err
		}
		folderRemoved := false
		if err := s.withRescanLocks(ctx, func() error {
			db := s.Store.Read()
			var curLF mediafiles.LibraryFolder
			if err := database.Get(ctx, db, "library_folders", lf.ID, &curLF); err != nil {
				if errors.Is(err, database.ErrNotFound) {
					folderRemoved = true
					return nil
				}
				return err
			}
			if curLF.Path != lf.Path {
				folderRemoved = true
				return nil
			}
			var cur mediafiles.File
			if err := database.Get(ctx, db, "files", ins.f.ID, &cur); err != nil {
				if errors.Is(err, database.ErrNotFound) {
					return nil
				}
				return err
			}
			if cur.State != "present" || cur.RelativePath != ins.f.RelativePath {
				return nil
			}
			update := s.updateFileInspection
			if ins.replaced {
				update = s.updateReplacedFile
			}
			return update(ctx, cur.ID, ins.info, by)
		}); err != nil {
			return err
		}
		if folderRemoved {
			return nil
		}
	}

	// Phase 4: discover unknown files per version without holding the file lock
	// across the whole folder.
	n, err := s.recordFoundChunked(ctx, lf, knownPaths, hasUnlinkedFound, by)
	if err != nil {
		return err
	}
	res.Found += n
	return nil
}

// recordFoundChunked discovers unknown files in lf while releasing the file
// lock between versions (and performing movie directory walks unlocked).
func (s *Service) recordFoundChunked(ctx context.Context, lf mediafiles.LibraryFolder, known map[string]bool, hasUnlinkedFound map[int64]bool, by domain.Actor) (int, error) {
	vs, err := mediafiles.FolderRescanVersions(ctx, s.Store.Read(), lf.ID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, v := range vs {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		if v.FolderName == "" || !filepath.IsLocal(v.FolderName) || v.SharedFolder && !mediafiles.CutsFolderScanner(ctx, s.Store.Read(), v) {
			continue
		}
		if lf.Kind == "music" || lf.Kind == "show" {
			err := s.withRescanLocks(ctx, func() error {
				var curLF mediafiles.LibraryFolder
				if err := database.Get(ctx, s.Store.Read(), "library_folders", lf.ID, &curLF); err != nil {
					if errors.Is(err, database.ErrNotFound) {
						return nil
					}
					return err
				}
				var curV mediafiles.Version
				if err := database.Get(ctx, s.Store.Read(), "versions", v.ID, &curV); err != nil {
					if errors.Is(err, database.ErrNotFound) {
						return nil
					}
					return err
				}
				if lf.Kind == "music" {
					m, err := s.recordFoundTracks(ctx, curLF, curV, known, by)
					n += m
					if err != nil {
						return err
					}
					_, err = s.reconcileFoundTracks(ctx, curLF, curV, by)
					return err
				}
				m, err := s.showParts().RecordFound(ctx, curLF, curV, known, by)
				n += m
				return err
			})
			if err != nil {
				return n, err
			}
			continue
		}

		// Movie version: walk the folder unlocked and only acquire the locks
		// when unknown videos or unlinked found files need DB work.
		vids := movieFolderVideos(lf.Path, v.FolderName)
		var unknown []AdoptVideo
		for _, vid := range vids {
			if !known[strings.ToLower(vid.Path)] {
				unknown = append(unknown, vid)
			}
		}
		if len(unknown) == 0 && !hasUnlinkedFound[v.ID] {
			continue
		}
		if err := s.withRescanLocks(ctx, func() error {
			db := s.Store.Read()
			var curLF mediafiles.LibraryFolder
			if err := database.Get(ctx, db, "library_folders", lf.ID, &curLF); err != nil {
				if errors.Is(err, database.ErrNotFound) {
					return nil
				}
				return err
			}
			var curV mediafiles.Version
			if err := database.Get(ctx, db, "versions", v.ID, &curV); err != nil {
				if errors.Is(err, database.ErrNotFound) {
					return nil
				}
				return err
			}
			if curLF.Path != lf.Path || curV.FolderName != v.FolderName {
				return nil
			}
			// Re-check this version's current known paths under lock so a file
			// imported while unlocked is never recorded as found.
			curFiles, err := mediafiles.VersionRescanFiles(ctx, db, curV.ID)
			if err != nil {
				return err
			}
			verKnown := make(map[string]bool, len(curFiles))
			for _, cf := range curFiles {
				verKnown[strings.ToLower(cf.RelativePath)] = true
			}
			for _, vid := range unknown {
				low := strings.ToLower(vid.Path)
				if known[low] || verKnown[low] {
					continue
				}
				if mediafiles.TitleHasFile(ctx, db, vid.Path, curV.ID, curV.TitleID, curV.SharedFolder) {
					continue
				}
				if _, err := os.Stat(filepath.Join(curLF.Path, filepath.FromSlash(vid.Path))); err != nil {
					continue
				}
				release := strings.TrimSuffix(path.Base(vid.Path), path.Ext(vid.Path))
				info, _ := InspectLibraryVideo(curLF.Path, vid.Path, nil, false)
				if info == nil {
					info = map[string]any{}
				}
				f := &mediafiles.File{SlotIDs: []int64{}, VersionID: curV.ID, RelativePath: vid.Path, Size: vid.Size, AddedAt: s.now(),
					Quality: mediafiles.OwnedQuality(release, info), Languages: []string{},
					MediaInfo: info, ReleaseName: &release, Origin: "found", PlacedBy: "none", Role: "main", State: "present"}
				f.Languages = InspectedLanguages(info)
				if err := s.Store.Write(ctx, func(tx *sql.Tx) error { _, err := database.Insert(tx, "files", f, by); return err }); err != nil {
					return err
				}
				n++
				known[low] = true
				verKnown[low] = true
			}
			return s.linkFoundMovie(ctx, curLF, curV, by)
		}); err != nil {
			return n, err
		}
	}
	return n, nil
}

// movieFolderVideos lists videos in a movie folder, only running the second
// feature-only walk when the first walk hit maxScanVideos (many extras).
func movieFolderVideos(root, folder string) []AdoptVideo {
	vids := listVideos(root, folder)
	if len(vids) >= maxScanVideos {
		for _, feature := range listVideosWhere(root, folder, maxScanVideos, func(rel string) bool { return !movieExtraIn(folder, rel) }) {
			if !slices.ContainsFunc(vids, func(x AdoptVideo) bool { return x.Path == feature.Path }) {
				vids = append(vids, feature)
			}
		}
	}
	return vids
}
