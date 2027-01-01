package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// Refusals of bringing in a book.
var (
	errBookGone     = errors.New("these files are not there as the scan saw them; scan again")
	errBookArriving = errors.New(whyArriving)
	errBookThere    = errors.New(whyHasThis)
	errBookTwice    = errors.New("there are two of the same form here; choose which edition each one is")
	errBookBusy     = errors.New("a download for this copy is under way; bring the files in when it is done")
	errBookOfOther  = errors.New("a file here belongs to another book in the Library")
	errNoFormChosen = errors.New("choose the ebook or the audiobook to bring in")
)

// AdoptBookChoice is one form of a book to bring in.
type AdoptBookChoice struct {
	Key string `json:"key"` // the form's key in the plan
	// Edition is the edition picked by hand, "" for any. Left out, it is the
	// one the files surely are, else any.
	Edition *string `json:"edition,omitempty"`
}

func bookChoiceParams(cs []AdoptBookChoice) []any {
	out := []any{}
	for _, c := range cs {
		m := map[string]any{"key": c.Key}
		if c.Edition != nil {
			m["edition"] = *c.Edition
		}
		out = append(out, m)
	}
	return out
}

func bookChoicesOf(v any) (out []AdoptBookChoice) {
	list, _ := v.([]any)
	for _, x := range list {
		m, _ := x.(map[string]any)
		c := AdoptBookChoice{}
		c.Key, _ = m["key"].(string)
		if e, ok := m["edition"].(string); ok {
			c.Edition = &e
		}
		out = append(out, c)
	}
	return out
}

// bookListKept is how long one import part trusts its listing of a folder.
const bookListKept = time.Minute

// bookReads keeps the unit read last, so the books of one big folder are
// brought in with one read of it. The files are listed again once per import
// part, and one that changed has the unit read again.
type bookReads struct {
	root, dir string
	loose     bool
	job       any
	listed    time.Time
	files     map[string]unitFile
	units     []bookUnit
}

// bookAt reads the unit key lies in and finds its book.
func (s *Service) bookAt(ctx context.Context, lf mediafiles.LibraryFolder, key string) (bookOnDisk, error) {
	var none bookOnDisk
	if !filepath.IsLocal(filepath.FromSlash(key)) || key == "." || path.Clean(key) != key {
		return none, errBookGone
	}
	if _, err := os.Lstat(filepath.Join(lf.Path, filepath.FromSlash(key))); err != nil || !importer.InsideRealFile(lf.Path, filepath.Join(lf.Path, filepath.FromSlash(key))) {
		return none, errBookGone
	}
	dir, _, deep := strings.Cut(key, "/")
	if fi, err := os.Stat(filepath.Join(lf.Path, dir)); !deep && err == nil && !fi.IsDir() {
		dir = ""
	}
	loose := dir == ""
	last, job := &s.bookRead, ctx.Value(bookJobKey{})
	here := last.root == lf.Path && last.dir == dir && last.loose == loose
	if !here || job == nil || last.job != job || time.Since(last.listed) > bookListKept {
		files, err := listUnit(lf.Path, dir, loose)
		if err != nil {
			return none, errBookGone
		}
		same := here && len(files) == len(last.files)
		for rel, f := range files {
			was, ok := last.files[rel]
			same = same && ok && was.size == f.size && was.mod.Equal(f.mod)
		}
		if !same {
			units, err := readBookUnits(ctx, lf.Path, dir, loose, nil)
			if err != nil {
				return none, err
			}
			*last = bookReads{root: lf.Path, dir: dir, loose: loose, files: files, units: units}
		}
		last.job, last.listed = job, time.Now()
	}
	for i := range last.units {
		for _, d := range last.units[i].books() {
			if d.key == key {
				return d, nil
			}
		}
	}
	return none, errBookGone
}

// bookJobKey marks the context of one import part.
type bookJobKey struct{}

// placedForm is one form of a book on its way into the Library.
type placedForm struct {
	format  string
	edition string // the source's id, "" for any
	folder  string // the Version's
	files   []mediafiles.File
}

// bookPlace says where the files of a book being added are already.
type bookPlace struct {
	lf    mediafiles.LibraryFolder
	forms []placedForm
}

// adoptBook brings in one book where it is: as a new book, or as more forms of
// one the Library has. No file is moved, renamed or written.
func (s *Service) adoptBook(ctx context.Context, lf mediafiles.LibraryFolder, c AdoptChoice, by domain.Actor) (AdoptResult, error) {
	r := AdoptResult{Folder: c.Folder}
	source, err := s.books()
	if err != nil {
		return r, err
	}
	d, err := s.bookAt(ctx, lf, c.Folder)
	if err != nil {
		return r, err
	}
	if d.unit.arriving(d.paths(), d.refusedBeside(), s.now()) {
		return r, errBookArriving
	}
	owners, err := mediafiles.BookFilesUnder(ctx, s.Store.Read(), lf.ID, d.unit.dir, d.unit.loose)
	if err != nil {
		return r, err
	}
	b, err := mbRetry(ctx, func(ctx context.Context) (metadata.Book, error) { return lookupBook(ctx, source, c.ID) })
	if err != nil {
		return r, err
	}
	forms, owner, err := d.choose(c.Forms, owners, b.Editions, s)
	if err != nil {
		return r, err
	}
	id, err := mediafiles.BookByIDs(ctx, s.Store.Read(), 0, append([]string{b.ID}, b.MergedFrom...), b.IDs)
	switch {
	case err != nil:
		return r, err
	case owner != 0 && id != owner:
		return r, errBookOfOther
	case len(forms) == 0 && id != 0: // an import run again
		r.TitleID, r.File = id, d.paths()[0]
		return r, nil
	case len(forms) == 0:
		return r, errNoFormChosen
	}
	if r.File = forms[0].files[0].RelativePath; id != 0 {
		r.TitleID = id
		err = s.placeForms(ctx, lf, id, forms, by)
	} else {
		var keep *bool
		if keep, err = AdoptKeep(ctx, s.Store.Read(), "book", c); err != nil {
			return r, err
		}
		opt := BookAddOptions{KeepUpToDate: keep, WhyAdded: "import", place: &bookPlace{lf, forms}}
		for _, f := range forms {
			opt.Forms = append(opt.Forms, BookForm{Format: f.format, EditionID: f.edition})
		}
		r.TitleID, _, err = s.AddBook(ctx, mediafiles.BookIDKey+":"+b.ID, opt, by)
	}
	if err != nil {
		r.TitleID = 0
		return r, err
	}
	names := []string{}
	for _, f := range forms {
		names = append(names, f.format)
	}
	id = r.TitleID
	s.Emit(ctx, &domain.Event{Actor: by, Kind: domain.EventAdopted, TitleID: &id, Summary: "Adopted " + b.Title + " from " + c.Folder,
		Data: map[string]any{"library_folder_id": lf.ID, "folder": c.Folder, "file": r.File, "forms": names}, GroupKey: GroupKey(id)})
	s.Publish("title", map[string]any{"id": id})
	return r, nil
}

// choose are the forms of d that come in: those picked, or all the Library does
// not have. owner is the book in the Library some of its files belong to.
func (d bookOnDisk) choose(picked []AdoptBookChoice, owners map[string]mediafiles.BookFileOwner, editions []metadata.BookEdition, s *Service) (forms []placedForm, owner int64, err error) {
	seen := map[string]bool{}
	for _, f := range d.forms {
		paths := f.paths(d.unit)
		at := slices.IndexFunc(picked, func(c AdoptBookChoice) bool { return c.Key == paths[0] })
		if at >= 0 {
			seen[paths[0]] = true
		}
		all := true
		for _, p := range paths {
			o, has := owners[p]
			owner, all = cmp.Or(owner, o.TitleID), all && has
		}
		if all || len(picked) > 0 && at < 0 {
			continue
		}
		edition := cluesOfForm(f.read).pickEdition(editions, f.format, f.lengthMS()).id
		if at >= 0 && picked[at].Edition != nil {
			edition = *picked[at].Edition
		}
		p := d.placed(f, edition, s.now())
		if slices.ContainsFunc(forms, func(o placedForm) bool {
			return o.format == p.format && (o.edition == "" || o.edition == p.edition || p.edition == "")
		}) {
			return nil, 0, errBookTwice
		}
		forms = append(forms, p)
	}
	for _, c := range picked {
		if !seen[c.Key] {
			return nil, 0, errBookGone
		}
	}
	return forms, owner, nil
}

// placed is form f where it is.
func (d bookOnDisk) placed(f formOnDisk, edition string, now time.Time) placedForm {
	paths := f.paths(d.unit)
	release := path.Base(cmp.Or(d.place, strings.TrimSuffix(paths[0], path.Ext(paths[0]))))
	p := placedForm{format: f.format, edition: edition, folder: folderOf(paths), files: f.rows(d.unit, release, now)}
	if f.format == mediafiles.BookAudiobook {
		p.files = append(p.files, d.companions(now)...)
	}
	return p
}

// placeForms gives a book in the Library more of its forms, from files that
// are on disk. A copy that has no file on disk takes them; else it is one more.
func (s *Service) placeForms(ctx context.Context, lf mediafiles.LibraryFolder, titleID int64, forms []placedForm, by domain.Actor) error {
	unlock, err := s.Store.LockFilesCtx(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return s.placeFormsLocked(ctx, lf, titleID, forms, by)
}

// placeFormsLocked is placeForms for a caller that holds the file lock.
func (s *Service) placeFormsLocked(ctx context.Context, lf mediafiles.LibraryFolder, titleID int64, forms []placedForm, by domain.Actor) error {
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		var t mediafiles.Title
		if err := database.Get(ctx, tx, "titles", titleID, &t); err != nil {
			return err
		}
		editions, err := mediafiles.BookEditions(ctx, tx, titleID)
		if err != nil {
			return err
		}
		for _, f := range forms {
			in := VersionInput{BookFormat: f.format, LibraryFolderID: lf.ID, FolderName: f.folder, inPlace: true}
			if in.BookEditionID, err = editionRow(editions, f.edition); err != nil {
				return err
			}
			if err := s.placeFormTx(ctx, tx, t, in, f, by); err != nil {
				return err
			}
		}
		return nil
	})
}

// editionRow is the row of the edition with a source id, 0 for "".
func editionRow(editions []mediafiles.BookEdition, id string) (int64, error) {
	if id == "" {
		return 0, nil
	}
	for _, e := range editions {
		if e.SourceID != nil && *e.SourceID == bookSourceID(id) {
			return e.ID, nil
		}
	}
	return 0, mediafiles.ErrBookEdition
}

func (s *Service) placeFormTx(ctx context.Context, tx *sql.Tx, t mediafiles.Title, in VersionInput, f placedForm, by domain.Actor) error {
	copies, err := mediafiles.BookCopies(ctx, tx, t.ID)
	if err != nil {
		return err
	}
	if bookCopyFor(copies, f.format, f.edition) == copyThere {
		return errBookThere
	}
	free := slices.IndexFunc(copies, func(c mediafiles.BookCopy) bool {
		return c.BookFormat == f.format && c.Files == 0 && (f.edition == "" || c.SourceID == "" || c.SourceID == bookSourceID(f.edition))
	})
	if free < 0 {
		if _, err := addBookVersionTx(ctx, tx, t, in, s.now(), by); err != nil {
			return err
		}
		if copies, err = mediafiles.BookCopies(ctx, tx, t.ID); err != nil {
			return err
		}
		newest := copies[0]
		for _, c := range copies {
			if c.ID > newest.ID {
				newest = c
			}
		}
		return s.fillFormTx(ctx, tx, newest, f, by)
	}
	c := copies[free] // it has no file yet, or all it had are gone
	switch c.SlotState {
	case mediafiles.SlotChosen, mediafiles.SlotDownloading, mediafiles.SlotStalled, mediafiles.SlotImporting, mediafiles.SlotSearching:
		return errBookBusy
	}
	old := c.Version
	if err := mediafiles.PutBookInFolderTx(ctx, tx, c.ID, in.LibraryFolderID, in.FolderName); err != nil {
		return err
	}
	if in.BookEditionID != 0 && c.BookEditionID == nil {
		if err := mediafiles.SetVersionBookTx(ctx, tx, c.ID, c.BookFormat, &in.BookEditionID, s.now(), by); err != nil {
			return err
		}
	}
	c.LibraryFolderID, c.FolderName = in.LibraryFolderID, in.FolderName
	if err := mediafiles.ShareBookFolderTx(tx, old.LibraryFolderID, old.FolderName); err != nil {
		return err
	}
	return s.fillFormTx(ctx, tx, c, f, by)
}

func (s *Service) fillFormTx(ctx context.Context, tx *sql.Tx, c mediafiles.BookCopy, f placedForm, by domain.Actor) error {
	if err := mediafiles.ShareBookFolderTx(tx, c.LibraryFolderID, c.FolderName); err != nil {
		return err
	}
	from := cmp.Or(c.FolderName, f.files[0].RelativePath)
	if err := mediafiles.FillBookTx(ctx, tx, c, f.files, fmt.Sprintf("adopted from %s", from), s.now(), by); err != nil {
		return err
	}
	return mediafiles.DropMissingBookFilesTx(ctx, tx, c.ID, nil)
}
