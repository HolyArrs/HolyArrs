package books

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Limits on one folder.
const (
	maxFiles  = 10000
	maxLevels = 12
)

// fileKinds is what a file is by its extension. The rest is no book.
var fileKinds = map[string]string{
	".epub": "book", ".pdf": "book", ".mobi": "book", ".prc": "book", ".azw": "book", ".azw3": "book",
	".m4b": "book", ".m4a": "book", ".mp4": "book", ".mp3": "book",
	".flac": "unread", ".opus": "unread", ".ogg": "unread", ".aac": "unread", ".wma": "unread", ".wav": "unread",
	".aa": "unread", ".aax": "unread", ".aaxc": "unread", ".kfx": "unread", ".lit": "unread", ".lrf": "unread",
	".fb2": "unread", ".djvu": "unread", ".cbz": "unread", ".cbr": "unread",
	".!qb": "partial", ".part": "partial", ".crdownload": "partial", ".!ut": "partial",
	".jpg": ExtraPicture, ".jpeg": ExtraPicture, ".png": ExtraPicture, ".webp": ExtraPicture, ".gif": ExtraPicture,
	".cue": ExtraCue, ".nfo": ExtraNote, ".txt": ExtraNote,
}

// unit is everything in one book folder, with its disc folders.
type unit struct {
	home    string
	marked  []string // the disc and part folders that gave it its name
	files   []*found
	extras  []Extra
	refused []RefusedFile
}

func (u *unit) has(format string) bool {
	return slices.ContainsFunc(u.files, func(f *found) bool { return f.format() == format })
}

func (f *found) format() string {
	if f.Type == MP3 || f.Type == M4B {
		return Audiobook
	}
	return Ebook
}

// ReadFolder reads the book files in dir and all folders in it, or the one
// file dir names, and sorts them into books. linked says which links count as
// the plain file they point to; nil follows none. The error is ctx's own, a
// *Refusal when dir cannot be read or holds too much, and never about a single
// file: those are in Refused.
func ReadFolder(ctx context.Context, dir string, linked func(string) (os.FileInfo, bool)) (Folder, error) {
	return readFolder(ctx, dir, linked, true)
}

// ReadLoose is ReadFolder for the files directly in dir only.
func ReadLoose(ctx context.Context, dir string, linked func(string) (os.FileInfo, bool)) (Folder, error) {
	return readFolder(ctx, dir, linked, false)
}

func readFolder(ctx context.Context, dir string, linked func(string) (os.FileInfo, bool), deep bool) (Folder, error) {
	root := filepath.Clean(dir)
	fi, err := os.Stat(root)
	if err != nil {
		return Folder{}, unreadable(err)
	}
	if !fi.IsDir() {
		root = filepath.Dir(root)
	} else if at, err := os.Lstat(root); err == nil && at.Mode()&os.ModeSymlink != 0 {
		return Folder{}, refuse(Unsupported, "the folder is a link; give the folder it points to")
	}
	units := map[string]*unit{}
	in := func(rel string) (*unit, Place) {
		folder := path.Dir(rel)
		if folder == "." {
			folder = ""
		}
		h, at, marked := home(folder)
		if units[h] == nil {
			units[h] = &unit{home: h}
		}
		if marked != "" && !slices.Contains(units[h].marked, marked) {
			units[h].marked = append(units[h].marked, marked)
		}
		return units[h], at
	}
	count := 0
	err = filepath.WalkDir(filepath.Clean(dir), func(p string, d fs.DirEntry, err error) error {
		if stop := ctx.Err(); stop != nil {
			return stop
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if err != nil {
			u, _ := in(rel)
			u.refused = append(u.refused, RefusedFile{Path: rel, Refusal: *unreadable(err).(*Refusal)})
			return nil
		}
		if d.IsDir() {
			switch {
			case rel == ".":
				return nil
			case !deep || systemName(d.Name()):
				return fs.SkipDir
			case strings.Count(rel, "/") >= maxLevels:
				u, _ := in(rel)
				u.refused = append(u.refused, RefusedFile{Path: rel, Refusal: Refusal{Why: PastLimit, Detail: "folders inside folders too deep"}})
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		if count++; count > maxFiles {
			return refuse(PastLimit, "more files than are read at once; choose a folder inside it")
		}
		u, at := in(rel)
		u.add(p, rel, d, at, linked)
		return nil
	})
	if err != nil {
		return Folder{}, err
	}
	return sortOut(ctx, units, filepath.Base(root))
}

// IsBook says a file name can be that of an ebook or audiobook that is read.
func IsBook(name string) bool { return fileKinds[strings.ToLower(path.Ext(name))] == "book" }

// systemName says a folder is hidden or one a disk station or a system keeps
// for itself. Others that start with a sign can be the title of a book.
func systemName(name string) bool {
	switch strings.ToLower(name) {
	case "@eadir", "@tmp", "@recycle", "@recently-snapshot", "#recycle", "#snapshot", "$recycle.bin", "lost+found", "system volume information":
		return true
	}
	return name[0] == '.'
}

func (u *unit) add(p, rel string, d fs.DirEntry, at Place, linked func(string) (os.FileInfo, bool)) {
	ext := strings.ToLower(path.Ext(rel))
	var size int64
	if fi, err := d.Info(); err == nil {
		size = fi.Size()
	}
	no := func(why Why, detail string) {
		u.refused = append(u.refused, RefusedFile{Path: rel, Size: size, Refusal: Refusal{Why: why, Detail: detail}})
	}
	switch kind := fileKinds[ext]; kind {
	case "book":
		f, _, err := readFile(p, linked)
		var r *Refusal
		if errors.As(err, &r) {
			u.refused = append(u.refused, RefusedFile{Path: rel, Size: max(size, f.Size), Refusal: *r, Hints: f.Hints})
			return
		}
		f.Path = rel
		folder := path.Dir(rel)
		if folder == "." {
			folder = ""
		}
		u.files = append(u.files, &found{File: f, dir: folder, stem: strings.TrimSuffix(path.Base(rel), path.Ext(rel)), at: at})
	case "unread":
		no(Unsupported, "this kind of book file is not read")
	case "partial":
		no(Damaged, "still being downloaded")
	case "":
		u.extras = append(u.extras, Extra{rel, ExtraOther, size})
	default:
		u.extras = append(u.extras, Extra{rel, kind, size})
	}
}

// sortOut turns the units into books.
func sortOut(ctx context.Context, units map[string]*unit, root string) (Folder, error) {
	list := make([]*unit, 0, len(units))
	for _, u := range units {
		list = append(list, u)
	}
	slices.SortFunc(list, func(a, b *unit) int { return NaturalOrder(a.home, b.home) })
	joinNested(list)
	var out Folder
	for _, u := range list {
		name := path.Base(u.home)
		if u.home == "" {
			name = root
		}
		if len(u.marked) == 1 {
			// Part 2 without a part 1 beside it is the title of a book.
			name = path.Base(u.marked[0])
			for _, f := range u.files {
				f.at.Part = 0
			}
		}
		books, err := u.books(ctx, name)
		if err != nil {
			return Folder{}, err
		}
		out.Books = append(out.Books, books...)
		out.Extras = append(out.Extras, u.extras...)
		out.Refused = append(out.Refused, u.refused...)
	}
	return out, ctx.Err()
}

// joinNested moves the files of a folder up to the book it lies in, when one
// holds the ebook and the other the audiobook and their titles agree.
func joinNested(list []*unit) {
	byHome := map[string]*unit{}
	for _, u := range list {
		byHome[u.home] = u
	}
	known := map[*unit]*index{} // the titles in a folder others lie in
	for _, u := range list {
		up := path.Dir(u.home)
		if up == "." {
			up = ""
		}
		over := byHome[up]
		if u.home == "" || over == nil || len(u.files) == 0 || len(over.files) == 0 {
			continue
		}
		form := u.files[0].format()
		if over.has(form) || slices.ContainsFunc(u.files, func(f *found) bool { return f.format() != form }) {
			continue
		}
		mine := []string{path.Base(u.home)}
		for _, f := range u.files {
			mine = append(mine, f.titles()...)
		}
		if known[over] == nil {
			known[over] = newIndex()
			for i, f := range over.files {
				known[over].add(i, append(f.titles(), f.stem)...)
			}
		}
		fits := func(n int, _ bool) bool {
			in := seriesOf(over.files[n : n+1])
			return !slices.ContainsFunc(u.files, func(f *found) bool { return in.apartFrom(seriesOf([]*found{f})) })
		}
		if known[over].find(mine, fits) >= 0 {
			over.files, over.extras, over.refused = append(over.files, u.files...), append(over.extras, u.extras...), append(over.refused, u.refused...)
			u.files, u.extras, u.refused = nil, nil, nil
		}
	}
}

// coverFile picks the picture that looks most like the cover, by name and then
// by size.
func coverFile(extras []Extra) string {
	names := []string{"cover", "folder", "front", "poster", "albumart"}
	rank := func(e Extra) int {
		base := key(strings.TrimSuffix(path.Base(e.Path), path.Ext(e.Path)))
		for i, n := range names {
			if base == n {
				return i
			}
		}
		if slices.ContainsFunc(names[:3], func(n string) bool { return slices.Contains(strings.Fields(base), n) }) {
			return len(names)
		}
		return len(names) + 1
	}
	best := Extra{}
	for _, e := range extras {
		if e.Kind == ExtraPicture && (best.Path == "" || cmp.Or(rank(e)-rank(best), cmp.Compare(best.Size, e.Size)) < 0) {
			best = e
		}
	}
	return best.Path
}
