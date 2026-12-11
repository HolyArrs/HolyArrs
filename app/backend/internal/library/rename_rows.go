package library

import (
	"context"
	"os"
	"sort"
	"strings"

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
	dirs      map[string]*dirIndex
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

// readDir lists the entries of dir that may belong to the video named
// base: those whose name starts with base and a dot, in any case. Each
// folder is read and indexed once per plan, so a folder of many videos is
// not scanned again for each of them. Names outside ASCII get every entry,
// as case folding there is not a plain lower-casing.
func (r *planRows) readDir(dir, base string) ([]os.DirEntry, bool) {
	if r.dirs == nil {
		r.dirs = map[string]*dirIndex{}
	}
	d, seen := r.dirs[dir]
	if !seen {
		ents, err := os.ReadDir(dir)
		if err == nil {
			d = newDirIndex(ents)
		}
		r.dirs[dir] = d
	}
	if d == nil {
		return nil, false
	}
	return d.startingWith(base + "."), true
}

// dirIndex is a folder's entries with their lower-case names in order.
type dirIndex struct {
	ents  []os.DirEntry // name order, as read
	order []int         // ents indexes by lower-case name
	lower []string      // lower-case names, by ents index
	ascii bool
}

func newDirIndex(ents []os.DirEntry) *dirIndex {
	d := &dirIndex{ents: ents, order: make([]int, len(ents)), lower: make([]string, len(ents)), ascii: true}
	for i, e := range ents {
		d.order[i], d.lower[i] = i, strings.ToLower(e.Name())
		d.ascii = d.ascii && isASCII(e.Name())
	}
	sort.Slice(d.order, func(a, b int) bool { return d.lower[d.order[a]] < d.lower[d.order[b]] })
	return d
}

// startingWith is the entries whose name starts with prefix in any case,
// in name order.
func (d *dirIndex) startingWith(prefix string) []os.DirEntry {
	if !d.ascii || !isASCII(prefix) {
		return d.ents
	}
	p := strings.ToLower(prefix)
	i := sort.Search(len(d.order), func(i int) bool { return d.lower[d.order[i]] >= p })
	var hit []int
	for ; i < len(d.order) && strings.HasPrefix(d.lower[d.order[i]], p); i++ {
		hit = append(hit, d.order[i])
	}
	sort.Ints(hit)
	out := make([]os.DirEntry, len(hit))
	for j, k := range hit {
		out[j] = d.ents[k]
	}
	return out
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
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
