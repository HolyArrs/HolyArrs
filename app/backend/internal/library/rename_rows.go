package library

import (
	"context"
	"os"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// planRows holds the Versions, Library folders, Slot items, and per-plan
// filesystem lookup caches a rename plan reads, so each is read once for the
// whole plan instead of once per file.
type planRows struct {
	versions  map[int64]mediafiles.Version
	folders   map[int64]mediafiles.LibraryFolder
	slotItems map[int64]mediafiles.Item
	rootOK    map[string]bool
	inside    map[string]bool
	dirEnts   map[string][]os.DirEntry
}

func (r *planRows) statRootOK(root string) bool {
	if r.rootOK == nil {
		r.rootOK = map[string]bool{}
	}
	if ok, seen := r.rootOK[root]; seen {
		return ok
	}
	_, err := os.Stat(root)
	ok := err == nil
	r.rootOK[root] = ok
	return ok
}

func (r *planRows) insideReal(root, dir string) bool {
	if r.inside == nil {
		r.inside = map[string]bool{}
	}
	key := root + "\x00" + dir
	if ok, seen := r.inside[key]; seen {
		return ok
	}
	ok := importer.InsideReal(root, dir)
	r.inside[key] = ok
	return ok
}

func (r *planRows) readDir(dir string) ([]os.DirEntry, bool) {
	if r.dirEnts == nil {
		r.dirEnts = map[string][]os.DirEntry{}
	}
	if ents, seen := r.dirEnts[dir]; seen {
		return ents, ents != nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		r.dirEnts[dir] = nil
		return nil, false
	}
	r.dirEnts[dir] = ents
	return ents, true
}

// mainFiles reads the main Files of the Titles in one go, by Title, in id
// order, with their Versions, every Library folder, and the Items of their
// Slots (for shows and music).
func mainFiles(ctx context.Context, db Reader, titles []mediafiles.Title) (map[int64][]mediafiles.File, planRows, error) {
	rows := planRows{
		versions: map[int64]mediafiles.Version{},
		folders:  map[int64]mediafiles.LibraryFolder{},
		rootOK:   map[string]bool{},
		inside:   map[string]bool{},
		dirEnts:  map[string][]os.DirEntry{},
	}
	ids := make([]int64, len(titles))
	kindByID := make(map[int64]string, len(titles))
	for i, t := range titles {
		ids[i] = t.ID
		kindByID[t.ID] = t.Kind
	}
	vs, lfs, files, err := mediafiles.MainFilesOf(ctx, db, ids)
	if err != nil {
		return nil, rows, err
	}
	for _, v := range vs {
		rows.versions[v.ID] = v
	}
	for _, lf := range lfs {
		rows.folders[lf.ID] = lf
	}
	out := map[int64][]mediafiles.File{}
	seenSlot := map[int64]bool{}
	var slotIDs []int64
	for _, f := range files {
		tid := rows.versions[f.VersionID].TitleID
		out[tid] = append(out[tid], f)
		if k := kindByID[tid]; k == "show" || k == "artist" {
			for _, sid := range f.SlotIDs {
				if !seenSlot[sid] {
					seenSlot[sid] = true
					slotIDs = append(slotIDs, sid)
				}
			}
		}
	}
	rows.slotItems, err = mediafiles.SlotItemsOf(ctx, db, slotIDs)
	if err != nil {
		return nil, rows, err
	}
	return out, rows, nil
}
