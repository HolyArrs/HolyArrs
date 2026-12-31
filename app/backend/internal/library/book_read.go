package library

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// bookSettle is how long a file must have been left alone before its book is
// brought in: a copy on its way looks like an audiobook with parts missing.
const bookSettle = 2 * time.Minute

// bookUnit is one part of a books folder read at once: a folder directly in
// it, or the files that lie loose in it (dir ""). A folder with more files than
// are read at once comes as one unit for each folder in it.
type bookUnit struct {
	dir   string
	loose bool // only the files directly in dir
	files map[string]unitFile
	read  importer.BookFolder
	err   error // why it could not be read
}

// unitFile is a file as the listing saw it, by its path in the Library folder.
type unitFile struct {
	size int64
	mod  time.Time
}

// at is a path the reader gave, seen from the Library folder.
func (u bookUnit) at(rel string) string { return path.Join(u.dir, rel) }

// listUnit lists what lies in dir without opening a file.
func listUnit(root, dir string, loose bool) (map[string]unitFile, error) {
	out := map[string]unitFile{}
	top := filepath.Join(root, filepath.FromSlash(dir))
	err := filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == top {
				return err
			}
			return nil
		}
		if d.IsDir() {
			if p != top && (loose || strings.HasPrefix(d.Name(), ".") || NasSystemDir(d.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		if linked, ok := importer.LinkedFile(p); ok {
			fi = linked
		}
		if rel, err := filepath.Rel(root, p); err == nil && fi.Mode().IsRegular() {
			out[filepath.ToSlash(rel)] = unitFile{fi.Size(), fi.ModTime()}
		}
		return nil
	})
	return out, err
}

// readBookUnits reads the books in dir of a Library folder. known, when given,
// says which files the Library has: a unit whose book files are all known comes
// back without being read.
func readBookUnits(ctx context.Context, root, dir string, loose bool, known func(files map[string]unitFile) (bool, error)) ([]bookUnit, error) {
	u := bookUnit{dir: dir, loose: loose}
	var err error
	if u.files, err = listUnit(root, dir, loose); err != nil {
		return nil, err
	}
	if known != nil {
		if all, err := known(u.files); err != nil || all {
			return []bookUnit{u}, err
		}
	}
	read := importer.ReadBookFolder
	if loose {
		read = importer.ReadLooseBooks
	}
	full := filepath.Join(root, filepath.FromSlash(dir))
	u.read, err = read(ctx, full)
	var no *importer.BookRefusal
	if errors.As(err, &no) && no.Why == importer.BookPastLimit && !loose {
		ents, err := os.ReadDir(full)
		if err != nil {
			return nil, err
		}
		var out []bookUnit
		for _, e := range ents {
			if e.IsDir() && ScanWants(e, "") {
				in, err := readBookUnits(ctx, root, path.Join(dir, e.Name()), false, known)
				if err != nil {
					return nil, err
				}
				out = append(out, in...)
			}
		}
		in, err := readBookUnits(ctx, root, dir, true, known)
		return append(out, in...), err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	u.err = err
	return []bookUnit{u}, nil
}

// bookOnDisk is one book of a unit with its forms as the Library keeps them:
// each audiobook is one, and an ebook in several types is one.
type bookOnDisk struct {
	unit  *bookUnit
	book  importer.BookFiles
	key   string // names it in a plan: its folder, or its first file when others share that
	place string // its folder in the Library folder, "" when it lies loose there
	forms []formOnDisk
}

type formOnDisk struct {
	format string
	read   []importer.BookForm // one, or an ebook's types with the best to read first
	doubts []importer.BookDoubt
}

// ebookTypes are the types of an ebook, the one to read first at the front.
var ebookTypes = []string{importer.BookEPUB, importer.BookAZW3, importer.BookMOBI, importer.BookPDF}

// books lists the books of a unit in the order they were read.
func (u *bookUnit) books() []bookOnDisk {
	in := map[string]int{}
	for _, b := range u.read.Books {
		in[b.Folder]++
	}
	var out []bookOnDisk
	for _, b := range u.read.Books {
		if len(b.Forms) == 0 {
			continue
		}
		d := bookOnDisk{unit: u, book: b, place: u.at(b.Folder)}
		var ebook *formOnDisk
		for _, f := range b.Forms {
			if f.Format == mediafiles.BookAudiobook {
				d.forms = append(d.forms, formOnDisk{format: f.Format, read: []importer.BookForm{f}, doubts: f.Doubts})
				continue
			}
			if ebook == nil {
				ebook = &formOnDisk{format: f.Format}
			}
			ebook.read = append(ebook.read, f)
			for _, x := range f.Doubts {
				if !slices.Contains(ebook.doubts, x) {
					ebook.doubts = append(ebook.doubts, x)
				}
			}
		}
		if ebook != nil {
			slices.SortStableFunc(ebook.read, func(a, b importer.BookForm) int {
				return slices.Index(ebookTypes, a.Type) - slices.Index(ebookTypes, b.Type)
			})
			d.forms = append([]formOnDisk{*ebook}, d.forms...)
		}
		if d.key = d.place; d.key == "" || in[b.Folder] > 1 {
			d.key = d.paths()[0]
		}
		out = append(out, d)
	}
	return out
}

// paths are the book files of all forms, seen from the Library folder.
func (d bookOnDisk) paths() []string {
	var out []string
	for _, f := range d.forms {
		out = append(out, f.paths(d.unit)...)
	}
	return out
}

func (f formOnDisk) paths(u *bookUnit) []string {
	var out []string
	for _, r := range f.read {
		for _, p := range r.Parts {
			out = append(out, u.at(p.Path))
		}
	}
	return out
}

// lengthMS is how long an audiobook plays, 0 when it is not known.
func (f formOnDisk) lengthMS() int {
	if f.format != mediafiles.BookAudiobook {
		return 0
	}
	return f.read[0].LengthMS
}

func (f formOnDisk) size() (n int64) {
	for _, r := range f.read {
		n += r.Size
	}
	return n
}

// refusedBeside are the files that could not be read and lie where the book's
// own files do.
func (d bookOnDisk) refusedBeside() []importer.BookRefused {
	dirs := map[string]bool{}
	for _, f := range d.book.Forms {
		for _, p := range f.Parts {
			dirs[path.Dir(p.Path)] = true
		}
	}
	var out []importer.BookRefused
	for _, r := range d.unit.read.Refused {
		if dirs[path.Dir(r.Path)] {
			out = append(out, r)
		}
	}
	return out
}

// halfCopied says a file has the name a downloader gives one it still writes.
func halfCopied(r importer.BookRefused) bool {
	return r.Why == importer.BookDamaged && r.Detail == "still being downloaded"
}

// arriving says the files at paths, or something beside them, are still being
// written: one was changed a moment ago or has a downloader's name for a
// file that is not done.
func (u *bookUnit) arriving(paths []string, refused []importer.BookRefused, now time.Time) bool {
	return slices.ContainsFunc(refused, halfCopied) || slices.ContainsFunc(paths, func(p string) bool {
		age := now.Sub(u.files[p].mod)
		return u.files[p].mod.Unix() > 0 && age < bookSettle && age > -bookSettle
	})
}

// rows are the Files a form becomes, the first one first, without the Version
// and Slot they go to.
func (f formOnDisk) rows(u *bookUnit, release string, now time.Time) []mediafiles.File {
	var out []mediafiles.File
	add := func(p importer.BookPart, part int) {
		rel := u.at(p.Path)
		info := map[string]any{}
		bookFacts(info, p.File)
		if part > 0 {
			info[mediafiles.BookPartKey] = part
		}
		stampBookFile(info, u.files[rel])
		name := release
		langs := []string{}
		for _, l := range p.Hints.Languages {
			if len(l.Value) == 2 && !slices.Contains(langs, l.Value) {
				langs = append(langs, l.Value)
			}
		}
		out = append(out, mediafiles.File{RelativePath: rel, Size: p.Size, AddedAt: now, Quality: mediafiles.Quality{Source: p.Type}, Languages: langs,
			MediaInfo: info, ReleaseName: &name, Origin: "adopted", PlacedBy: "none", Role: "main", State: "present"})
	}
	for _, r := range f.read {
		for i, p := range r.Parts {
			if f.format == mediafiles.BookAudiobook {
				add(p, i+1)
			} else {
				add(p, 0)
			}
		}
	}
	if len(out) > 0 && len(f.doubts) > 0 {
		var doubts []any
		for _, x := range f.doubts {
			doubts = append(doubts, map[string]any{"kind": string(x.Kind), "detail": x.Detail})
		}
		out[0].MediaInfo[mediafiles.BookDoubtsKey] = doubts
	}
	return out
}

// stampBookFile keeps the size and time a file was read at, by which a rescan
// knows it again.
func stampBookFile(info map[string]any, f unitFile) {
	info["inspection_size"] = f.size
	info["inspection_modified"] = strconv.FormatInt(f.mod.UnixNano(), 10)
}

// companions are the files that go along with an audiobook and are none of its
// parts: maps and tables in a PDF, a cue sheet.
func (d bookOnDisk) companions(now time.Time) []mediafiles.File {
	var out []mediafiles.File
	for _, x := range d.book.Extras {
		if x.Kind != importer.BookExtraPDF && x.Kind != importer.BookExtraCue {
			continue
		}
		rel := d.unit.at(x.Path)
		info := map[string]any{}
		stampBookFile(info, d.unit.files[rel])
		out = append(out, mediafiles.File{RelativePath: rel, Size: x.Size, AddedAt: now, Languages: []string{}, MediaInfo: info,
			Origin: "adopted", PlacedBy: "none", Role: "info", State: "present"})
	}
	return out
}

// inspectBook reads one file of a book again and stores what it says, with why
// a read failed.
func (s *Service) inspectBook(ctx context.Context, full string, f mediafiles.File, by domain.Actor) (map[string]any, string, error) {
	fi, err := os.Stat(full)
	if err != nil {
		return f.MediaInfo, readReason(err), nil
	}
	b, err := importer.ReadBookFile(full)
	if err != nil {
		return f.MediaInfo, readReason(err), nil
	}
	info := maps.Clone(f.MediaInfo)
	if info == nil {
		info = map[string]any{}
	}
	bookFacts(info, b)
	stampBookFile(info, unitFile{fi.Size(), fi.ModTime()})
	return info, "", s.updateMusicFile(ctx, f.ID, info, by)
}

// bookFacts puts what a file says of itself into info.
func bookFacts(info map[string]any, f importer.BookFile) {
	info["type"] = f.Type
	for _, k := range []string{mediafiles.BookLengthKey, mediafiles.BookBitrateKey, mediafiles.BookCodecKey} {
		delete(info, k)
	}
	if f.LengthMS > 0 {
		info[mediafiles.BookLengthKey] = f.LengthMS
	}
	if f.Bitrate > 0 {
		info[mediafiles.BookBitrateKey] = f.Bitrate
	}
	if f.Codec != "" {
		info[mediafiles.BookCodecKey] = cmp.Or(f.Profile, f.Codec)
	}
}
