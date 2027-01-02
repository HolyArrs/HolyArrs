package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// bookRescan is one look at a books folder. A book's files are judged
// together: an audiobook of 80 files that is gone is one thing gone.
type bookRescan struct {
	s     *Service
	lf    mediafiles.LibraryFolder
	title int64 // only this one's, 0 for all
	lock  func(func() error) error
	res   *RescanResult
	by    domain.Actor

	copies []*copyOnDisk
	known  map[string]bool     // paths any book of the folder has, in lower case
	disk   map[string]unitFile // what was seen
	all    bool                // disk is the whole Library folder
}

// copyOnDisk is one Version with its files as recorded and as they are.
type copyOnDisk struct {
	mediafiles.Version
	files   []mediafiles.File
	gone    []mediafiles.File
	back    []mediafiles.File
	changed []mediafiles.File
	renamed bool // a part has another name in its folder: that can be its place
}

// rescanBooks compares a books folder with what the Library has: files that
// are gone, back, changed, renamed, moved or new. Files are told from others by
// their size and time, so a renamed part keeps its place and a moved book is
// not doubled. lock runs a change under the locks a rescan needs.
func (s *Service) rescanBooks(ctx context.Context, lf mediafiles.LibraryFolder, titleID int64, res *RescanResult, lock func(func() error) error, by domain.Actor) error {
	r := &bookRescan{s: s, lf: lf, title: titleID, lock: lock, res: res, by: by}
	why, err := r.load(ctx)
	if err != nil {
		return err
	}
	if why != "" {
		r.away("Library folder "+lf.Label+" cannot be reached ("+why+"); no file was marked missing", map[string]any{"reason": why})
		return nil
	}
	if err := r.look(ctx); err != nil {
		return err
	}
	if err := r.follow(ctx); err != nil {
		return err
	}
	if err := r.mark(ctx); err != nil {
		return err
	}
	return r.fresh(ctx)
}

func (r *bookRescan) away(summary string, data map[string]any) {
	r.res.Unreachable++
	data["library_folder_id"], data["kind"], data["path"] = r.lf.ID, r.lf.Kind, r.lf.Path
	r.s.Emit(context.Background(), &domain.Event{Actor: r.by, Kind: domain.EventFolderUnreachable, Summary: summary, Data: data})
}

func (r *bookRescan) load(ctx context.Context) (why string, err error) {
	db := r.s.Store.Read()
	files, err := mediafiles.FolderRescanFiles(ctx, db, r.lf.ID)
	if err != nil {
		return "", err
	}
	if why, err = folderAway(ctx, db, r.lf, len(files)); why != "" || err != nil {
		return why, err
	}
	if err := r.s.followCaseRenames(ctx, r.lf, files, r.lock, r.by); err != nil {
		return "", err
	}
	vs, err := mediafiles.FolderRescanVersions(ctx, db, r.lf.ID)
	if err != nil {
		return "", err
	}
	by := map[int64]*copyOnDisk{}
	for _, v := range vs {
		if r.title == 0 || v.TitleID == r.title {
			by[v.ID] = &copyOnDisk{Version: v}
			r.copies = append(r.copies, by[v.ID])
		}
	}
	r.known = map[string]bool{}
	for _, f := range files {
		r.known[strings.ToLower(f.RelativePath)] = true
		if c := by[f.VersionID]; c != nil && len(f.SlotIDs) > 0 {
			c.files = append(c.files, f)
		}
	}
	return "", nil
}

// look lists the disk and sorts the files of each copy. For one title only its
// own folders are listed, until one of its files is not there.
func (r *bookRescan) look(ctx context.Context) error {
	r.disk = map[string]unitFile{}
	if r.title == 0 {
		if err := r.listAll(); err != nil {
			return err
		}
	} else {
		for _, c := range r.copies {
			if files, err := listUnit(r.lf.Path, c.FolderName, c.FolderName == ""); err == nil {
				maps.Copy(r.disk, files)
			}
		}
	}
	for _, c := range r.copies {
		r.s.lockFree("looking")
		if err := ctx.Err(); err != nil {
			return err
		}
		for _, f := range c.files {
			on, there := r.disk[f.RelativePath]
			if !there {
				fi, err := os.Stat(filepath.Join(r.lf.Path, filepath.FromSlash(f.RelativePath)))
				if errors.Is(err, os.ErrNotExist) {
					c.gone = append(c.gone, f)
				}
				if err != nil {
					continue // a file that cannot be looked at is not gone
				}
				on = unitFile{fi.Size(), fi.ModTime()}
				r.disk[f.RelativePath] = on
			}
			if f.State == "missing" {
				c.back = append(c.back, f)
			}
			if !sameBookFile(f, on) {
				c.changed = append(c.changed, f)
			}
		}
	}
	if r.title != 0 && slices.ContainsFunc(r.copies, func(c *copyOnDisk) bool { return len(c.gone) > 0 }) {
		return r.listAll()
	}
	return nil
}

func (r *bookRescan) listAll() error {
	files, err := listUnit(r.lf.Path, "", false)
	if err == nil {
		maps.Copy(r.disk, files)
		r.all = true
	}
	return err
}

// sameBookFile says f was read from the file as it is on disk now.
func sameBookFile(f mediafiles.File, on unitFile) bool {
	was := map[string]any{}
	stampBookFile(was, on)
	size, ok := inspectionSize(f.MediaInfo["inspection_size"])
	return ok && size == on.size && fmt.Sprint(f.MediaInfo["inspection_modified"]) == was["inspection_modified"]
}

// follow finds gone files under another name or in another folder. One with
// the same name goes first; else it has to be the only one it can be. What is
// not told apart that way is read like new files.
func (r *bookRescan) follow(ctx context.Context) error {
	type mark struct {
		size int64
		mod  string
		ext  string
	}
	loose := map[mark][]string{}
	markOf := func(rel string, size int64, mod any) mark {
		return mark{size, fmt.Sprint(mod), strings.ToLower(path.Ext(rel))}
	}
	for rel, on := range r.disk {
		if !r.known[strings.ToLower(rel)] {
			info := map[string]any{}
			stampBookFile(info, on)
			m := markOf(rel, on.size, info["inspection_modified"])
			loose[m] = append(loose[m], rel)
		}
	}
	if len(loose) == 0 {
		return nil
	}
	taken := map[string]bool{}
	moves := map[*copyOnDisk]map[int64]string{}
	for _, exact := range []bool{true, false} {
		wants := map[mark]int{}
		for _, c := range r.copies {
			for _, f := range c.gone {
				if size, ok := inspectionSize(f.MediaInfo["inspection_size"]); ok && moves[c][f.ID] == "" {
					wants[markOf(f.RelativePath, size, f.MediaInfo["inspection_modified"])]++
				}
			}
		}
		for _, c := range r.copies {
			for _, f := range c.gone {
				size, ok := inspectionSize(f.MediaInfo["inspection_size"])
				if !ok || moves[c][f.ID] != "" {
					continue
				}
				m := markOf(f.RelativePath, size, f.MediaInfo["inspection_modified"])
				can := slices.DeleteFunc(slices.Clone(loose[m]), func(rel string) bool {
					return taken[rel] || exact && path.Base(rel) != path.Base(f.RelativePath)
				})
				if len(can) > 1 {
					// Discs hold files of the same names: the one that kept its
					// folder's name too.
					near := path.Base(path.Dir(f.RelativePath)) + "/" + path.Base(f.RelativePath)
					can = slices.DeleteFunc(can, func(rel string) bool { return !strings.HasSuffix("/"+rel, "/"+near) })
				}
				if len(can) != 1 || !exact && wants[m] > 1 {
					continue
				}
				if moves[c] == nil {
					moves[c] = map[int64]string{}
				}
				moves[c][f.ID], taken[can[0]] = can[0], true
			}
		}
	}
	for _, c := range r.copies {
		if len(moves[c]) == 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := r.move(ctx, c, moves[c]); err != nil {
			return err
		}
	}
	return nil
}

func (r *bookRescan) move(ctx context.Context, c *copyOnDisk, to map[int64]string) error {
	return r.lock(func() error {
		if same, err := r.asSeen(ctx, c); err != nil || !same {
			return err
		}
		var main, was []string
		stays := false
		for i, f := range c.files {
			was = append(was, f.RelativePath)
			rel, moved := to[f.ID]
			if moved {
				if offDisk(r.lf.Path, rel) {
					return nil // moved again: the next rescan finds it
				}
				c.files[i].RelativePath, c.files[i].State = rel, "present"
			}
			here := moved || !slices.ContainsFunc(c.gone, func(g mediafiles.File) bool { return g.ID == f.ID })
			if f.Role == "main" && here {
				main = append(main, c.files[i].RelativePath)
				stays = stays || c.FolderName == "" && path.Dir(c.files[i].RelativePath) == "." || c.FolderName != "" && underFolder(c.files[i].RelativePath, c.FolderName)
			}
		}
		var folder *string
		if in := folderOf(main); len(main) > 0 && !stays && in != c.FolderName {
			folder = &in
		}
		if err := r.s.Store.Write(ctx, func(tx *sql.Tx) error {
			return mediafiles.MoveBookFilesTx(ctx, tx, c.Version, to, folder, r.s.now(), r.by)
		}); err != nil {
			return err
		}
		gone := len(c.gone)
		for _, rel := range to {
			r.known[strings.ToLower(rel)] = true
		}
		c.gone = slices.DeleteFunc(c.gone, func(f mediafiles.File) bool { return to[f.ID] != "" })
		in := c.FolderName
		if gone -= len(c.gone); folder != nil {
			c.FolderName = *folder
		}
		for i, f := range c.files {
			c.renamed = c.renamed || f.Role == "main" && c.BookFormat == mediafiles.BookAudiobook && to[f.ID] != "" &&
				strings.TrimPrefix(was[i], in+"/") != strings.TrimPrefix(f.RelativePath, c.FolderName+"/")
		}
		r.emit(ctx, c, domain.EventRenamed, fmt.Sprintf("%s found under another name or in another folder (%s)", countFiles(gone), folderOf(slices.Collect(maps.Values(to)))), "")
		return nil
	})
}

// countMain counts files without what only goes along with them.
func countMain(files []mediafiles.File) (n int) {
	for _, f := range files {
		if f.Role == "main" {
			n++
		}
	}
	return n
}

func underFolder(rel, folder string) bool {
	return len(rel) > len(folder) && strings.EqualFold(rel[:len(folder)], folder) && rel[len(folder)] == '/'
}

func countFiles(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

func ofFiles(n, total int, what, first string) string {
	if total == 1 {
		return "file " + what + " (" + first + ")"
	}
	return fmt.Sprintf("%d of %d files %s (%s)", n, total, what, first)
}

// emit writes one event for a copy, however many files it is about.
func (r *bookRescan) emit(ctx context.Context, c *copyOnDisk, kind, what, file string) {
	var t mediafiles.Title
	_ = database.Get(ctx, r.s.Store.Read(), "titles", c.TitleID, &t)
	id := c.TitleID
	data := map[string]any{"version_id": c.ID, "folder": c.FolderName}
	if file != "" {
		data["path"] = file
	}
	r.s.Emit(ctx, &domain.Event{Actor: r.by, Kind: kind, TitleID: &id, Summary: t.Name + " (" + c.Label + "): " + what, Data: data, GroupKey: GroupKey(id)})
	r.s.Publish("title", map[string]any{"id": id})
}

// asSeen says the copy is still as it was read: a download, a person or another
// Job can change it while the locks are free.
func (r *bookRescan) asSeen(ctx context.Context, c *copyOnDisk) (bool, error) {
	v, ok, err := r.s.stillIn(ctx, c.ID, r.lf.ID)
	if err != nil || !ok || v.FolderName != c.FolderName {
		return false, err
	}
	now, err := mediafiles.VersionRescanFiles(ctx, r.s.Store.Read(), c.ID)
	if err != nil {
		return false, err
	}
	was := map[int64]string{}
	for _, f := range c.files {
		was[f.ID] = f.State + " " + f.RelativePath
	}
	n := 0
	for _, f := range now {
		if len(f.SlotIDs) == 0 {
			continue
		}
		if n++; was[f.ID] != f.State+" "+f.RelativePath {
			return false, nil
		}
	}
	return n == len(c.files), nil
}

// mark stores which files are gone and which are back. Books that are all gone
// at once are a drive that is not there, not books that were deleted.
func (r *bookRescan) mark(ctx context.Context) error {
	r.s.lockFree("looked")
	// A folder that holds another book file now is plainly there: its book was
	// replaced, not lost.
	newIn := map[string]bool{}
	for rel := range r.disk {
		if low := strings.ToLower(rel); !r.known[low] && importer.IsBookFile(rel) {
			for dir := path.Dir(low); dir != "." && !newIn[dir]; dir = path.Dir(dir) {
				newIn[dir] = true
			}
		}
	}
	lost, present, seen, anyGone := 0, 0, "", false
	for _, c := range r.copies {
		had, left := 0, 0
		for _, f := range c.files {
			if f.State != "present" || f.Role != "main" {
				continue
			}
			had++
			if slices.ContainsFunc(c.gone, func(g mediafiles.File) bool { return g.ID == f.ID }) {
				anyGone = true
			} else {
				left++
				seen = f.RelativePath
			}
		}
		if had > 0 {
			present++
			if left == 0 && !newIn[strings.ToLower(c.FolderName)] {
				lost++
			}
		}
	}
	away := mostlyGone(lost, present)
	if r.title != 0 && lost > 0 && lost == present {
		var err error
		if away, err = r.s.othersGone(ctx, r.lf, r.title); err != nil {
			return err
		}
	}
	if away || anyGone && droppedSince(r.lf.Path, seen) {
		r.away(fmt.Sprintf("Library folder %s: %d of %d books are gone at once; is a drive or share not mounted? No file was marked missing", r.lf.Label, lost, present),
			map[string]any{"reason": "most files gone at once", "gone": lost, "known": present})
		for _, c := range r.copies {
			c.gone = nil
		}
	}
	r.s.lockFree("changes")
	for _, c := range r.copies {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := r.states(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

func (r *bookRescan) states(ctx context.Context, c *copyOnDisk) error {
	gone := slices.DeleteFunc(slices.Clone(c.gone), func(f mediafiles.File) bool { return f.State != "present" })
	if len(gone) == 0 && len(c.back) == 0 {
		return nil
	}
	return r.lock(func() error {
		if same, err := r.asSeen(ctx, c); err != nil || !same {
			return err
		}
		set := func(files []mediafiles.File, state string, still func(rel string) bool) (n int, first string, err error) {
			var ids []int64
			for _, f := range files {
				if still(f.RelativePath) {
					ids, first = append(ids, f.ID), cmp.Or(first, f.RelativePath)
					if f.Role == "main" {
						n++
					}
				}
			}
			if len(ids) == 0 {
				return 0, "", nil
			}
			for i := range c.files {
				if slices.Contains(ids, c.files[i].ID) {
					c.files[i].State = state
				}
			}
			return n, first, r.s.Store.Write(ctx, func(tx *sql.Tx) error {
				return mediafiles.SetBookFilesStateTx(ctx, tx, c.ID, ids, state, r.s.now(), r.by)
			})
		}
		total := countMain(c.files)
		n, first, err := set(gone, "missing", func(rel string) bool { return offDisk(r.lf.Path, rel) })
		if err != nil {
			return err
		}
		if r.res.Missing += n; n > 0 {
			r.emit(ctx, c, domain.EventFileMissing, ofFiles(n, total, "not on disk", first), first)
		}
		n, first, err = set(c.back, "present", func(rel string) bool { return !offDisk(r.lf.Path, rel) })
		if err != nil {
			return err
		}
		if r.res.Back += n; n > 0 {
			r.emit(ctx, c, domain.EventFileBack, ofFiles(n, total, "back on disk", first), first)
		}
		return nil
	})
}

// fresh reads the folders of books in which a file is new or changed, and those
// of audiobooks with a part that is back or has another name. Unknown
// files elsewhere are left to the import page.
func (r *bookRescan) fresh(ctx context.Context) error {
	folders := map[string]bool{}
	at := map[string]bool{} // folders the known files lie in
	for _, c := range r.copies {
		for _, f := range c.changed {
			folders[c.FolderName] = folders[c.FolderName] || f.Role == "main"
		}
		if c.renamed || c.partBack() {
			folders[c.FolderName] = true
		}
		for _, f := range c.files {
			at[path.Dir(f.RelativePath)+"\n"+c.FolderName] = true
		}
	}
	news := map[string]bool{}
	for rel := range r.disk {
		if !r.known[strings.ToLower(rel)] && (importer.IsBookFile(rel) || strings.EqualFold(path.Ext(rel), ".cue")) {
			news[path.Dir(rel)] = true
		}
	}
	for dir := range news {
		for _, c := range r.copies {
			// A folder other books are in counts only where this one's files are.
			if at[dir+"\n"+c.FolderName] || c.FolderName != "" && !c.SharedFolder && (dir == c.FolderName || underFolder(dir, c.FolderName)) {
				folders[c.FolderName] = true
			}
		}
	}
	for _, folder := range slices.Sorted(maps.Keys(folders)) {
		if !folders[folder] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := r.readAgain(ctx, folder); err != nil {
			return err
		}
	}
	return nil
}

// readAgain reads one folder and brings the copies in it up to date.
func (r *bookRescan) readAgain(ctx context.Context, folder string) error {
	loose := folder == ""
	files, err := listUnit(r.lf.Path, folder, loose)
	if err != nil {
		return nil // gone meanwhile
	}
	h := fnv.New64a()
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintln(h, rel, files[rel].size, files[rel].mod.UnixNano())
	}
	key, sum := fmt.Sprint(r.lf.ID, "/", folder), h.Sum64()
	if was, ok := r.s.booksSeen.Load(key); ok && was == sum {
		return nil // nothing here changed since it was read, and some of it was left out
	}
	units, err := readBookUnits(ctx, r.lf.Path, folder, loose, nil)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}
	waits := false
	for i := range units {
		for _, d := range units[i].books() {
			if units[i].arriving(d.paths(), d.refusedBeside(), r.s.now()) {
				waits = true
				continue
			}
			if err := r.lock(func() error { return r.bring(ctx, d) }); err != nil {
				return err
			}
		}
	}
	if !waits {
		r.s.booksSeen.Store(key, sum)
	}
	return nil
}

// bring stores what is new or changed in book d. It runs under the locks.
func (r *bookRescan) bring(ctx context.Context, d bookOnDisk) error {
	owners, err := mediafiles.BookFilesUnder(ctx, r.s.Store.Read(), r.lf.ID, d.unit.dir, d.unit.loose)
	if err != nil {
		return err
	}
	var title int64
	var rest []formOnDisk
	for _, f := range d.forms {
		var in []int64
		unknown := false
		for _, p := range f.paths(d.unit) {
			o, ok := owners[p]
			if unknown = unknown || !ok; ok && !slices.Contains(in, o.VersionID) {
				in = append(in, o.VersionID)
				if title != 0 && title != o.TitleID {
					return nil // files of two books that read as one: for a person
				}
				title = o.TitleID
			}
		}
		switch {
		case len(in) == 0:
			rest = append(rest, f)
		case len(in) == 1:
			if err := r.update(ctx, d, f, in[0], owners, unknown); err != nil {
				return err
			}
		}
	}
	if title == 0 {
		if title, err = r.bookOf(ctx, d); err != nil {
			return err
		}
	}
	if title == 0 || r.title != 0 && title != r.title {
		return nil
	}
	for _, f := range rest {
		same, err := r.sameRecording(ctx, title, f)
		if err != nil {
			return err
		}
		replaced := slices.IndexFunc(r.copies, func(c *copyOnDisk) bool {
			return same(c) && c.TitleID == title && c.BookFormat == f.format && c.holds(folderOf(f.paths(d.unit))) && len(c.files) > 0 && !slices.ContainsFunc(c.files, func(x mediafiles.File) bool { return x.Role == "main" && x.State == "present" })
		})
		if replaced >= 0 {
			err = r.update(ctx, d, f, r.copies[replaced].ID, owners, true)
		} else {
			err = r.join(ctx, d, f, title)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// bookOf is the book whose folder d lies in alone, when title and author fit;
// 0 when there is none. Every file it had can have been replaced by others.
func (r *bookRescan) bookOf(ctx context.Context, d bookOnDisk) (int64, error) {
	var id int64
	for _, c := range r.copies {
		if d.place != "" && strings.EqualFold(c.FolderName, d.place) {
			if id != 0 && id != c.TitleID {
				return 0, nil
			}
			id = c.TitleID
		}
	}
	if id == 0 {
		return 0, nil
	}
	names, authors, in, err := mediafiles.BookNamesOf(ctx, r.s.Store.Read(), id)
	if err != nil {
		return 0, err
	}
	series := make([]metadata.BookPlace, len(in))
	for i, s := range in {
		series[i] = metadata.BookPlace{Name: s.Name, Position: s.Place.Position}
	}
	editions, err := r.editions(ctx, id)
	if err != nil || !cluesOf(d.book, d.place).readBy(editions).fitBook(names, "", authors, series).sure() {
		return 0, err
	}
	return id, nil
}

// join gives a book the ebook or audiobook that was put beside the form it has,
// when it is certain that it is one of that book and the book lacks it. A copy
// a person stopped stays without files, and the rest waits on the import page.
func (r *bookRescan) join(ctx context.Context, d bookOnDisk, f formOnDisk, titleID int64) error {
	if len(f.doubts) > 0 {
		return nil
	}
	db := r.s.Store.Read()
	copies, err := mediafiles.BookCopies(ctx, db, titleID)
	if err != nil {
		return err
	}
	same := slices.DeleteFunc(copies, func(c mediafiles.BookCopy) bool { return c.BookFormat != f.format })
	if slices.ContainsFunc(same, func(c mediafiles.BookCopy) bool { return c.Files > 0 || !c.KeepUpToDate }) {
		return nil
	}
	editions, err := r.editions(ctx, titleID)
	if err != nil {
		return err
	}
	pick := cluesOfForm(f.read).pickEdition(editions, f.format, f.lengthMS())
	if pick.why != "" || len(same) > 0 && !slices.ContainsFunc(same, func(c mediafiles.BookCopy) bool { return c.SourceID == "" || c.SourceID == bookSourceID(pick.id) }) {
		return nil
	}
	p := d.placed(f, pick.id, r.s.now())
	err = r.s.placeFormsLocked(ctx, r.lf, titleID, []placedForm{p}, r.by)
	if errors.Is(err, errBookBusy) || errors.Is(err, errBookThere) {
		return nil
	}
	if err != nil {
		return err
	}
	r.res.Found += len(p.files)
	c := &copyOnDisk{}
	c.TitleID, c.FolderName, c.Label = titleID, p.folder, f.format
	r.emit(ctx, c, domain.EventAdopted, "found on disk ("+p.files[0].RelativePath+")", p.files[0].RelativePath)
	return nil
}
