package library

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// ArrivingStatus marks a book whose files are still being copied: it cannot
// be chosen yet.
const ArrivingStatus = "arriving"

// AdoptBook is what a scan found out about one book on disk.
type AdoptBook struct {
	Forms    []AdoptBookForm    `json:"forms"`
	Evidence []BookEvidence     `json:"evidence"` // of the book itself; each form has its own
	Editions []AdoptBookEdition `json:"editions"` // of the matched book, to choose from
	Extras   []AdoptVideo       `json:"extras"`   // what goes along: maps in a PDF, a cue sheet
	Refused  []AdoptBookRefused `json:"refused"`  // files beside it that cannot be read
}

// AdoptBookForm is one ebook or audiobook of the book.
type AdoptBookForm struct {
	Key       string   `json:"key"` // its first file, which names it in a choice
	Format    string   `json:"format"`
	Types     []string `json:"types"` // epub, mobi, mp3, ...
	Files     int      `json:"files"`
	Size      int64    `json:"size"`
	LengthMS  int      `json:"length_ms,omitempty"`
	Narrators []string `json:"narrators,omitempty"`
	// Edition is the edition the files surely are; empty takes any.
	Edition  string           `json:"edition"`
	Why      string           `json:"why,omitempty"` // why the edition is not certain
	Doubts   []AdoptBookDoubt `json:"doubts"`
	Evidence []BookEvidence   `json:"evidence"`
	// InLibrary says the Library has this ebook or audiobook already, so
	// these files are left alone.
	InLibrary bool `json:"in_library,omitempty"`
}

// AdoptBookDoubt is something about the files that needs a second look.
type AdoptBookDoubt struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// AdoptBookEdition is an edition that can be chosen for a form.
type AdoptBookEdition struct {
	ID        string   `json:"id"`
	Format    string   `json:"format"`
	Title     string   `json:"title"`
	Language  string   `json:"language,omitempty"`
	Published string   `json:"published,omitempty"`
	Publisher string   `json:"publisher,omitempty"`
	Narrators []string `json:"narrators,omitempty"`
	LengthMS  int      `json:"length_ms,omitempty"`
	Abridged  *bool    `json:"abridged,omitempty"`
}

// AdoptBookRefused is a file that cannot be read, and why.
type AdoptBookRefused struct {
	Path   string `json:"path"`
	Why    string `json:"why"`
	Detail string `json:"detail,omitempty"`
}

// Why a book waits for a person or for later, in plain words.
const (
	whyArriving    = "files here were changed a moment ago or are still being copied; scan again when they are done"
	whyHasThis     = "the Library has this ebook or audiobook already, so these files are left alone"
	whyAnotherCopy = "the Library has another edition of this book; bring this one in as one more copy if you want both"
	whyJoins       = "this book is in the Library; these files are added to it"
	whyInLibrary   = "these files already belong to a book in the Library"
	whyCannotRead  = "this file cannot be read"
	whyBookFits    = "title and author fit"
	whyUnitUnread  = "this folder could not be read"
)

// doubtWhy says each doubt of the reader in plain words.
var doubtWhy = map[importer.BookDoubtKind]string{
	importer.BookOrderDiffers:    "the file names and the tags give the parts two different orders",
	importer.BookOrderUnsure:     "nothing numbers the parts, so their order is a guess",
	importer.BookPartMissing:     "a part seems to be missing",
	importer.BookPartRefused:     "a file that looks like a part cannot be read",
	importer.BookSeveral:         "the files seem to hold more than one book",
	importer.BookTitlesDiffer:    "the ebook and the audiobook share only a part of their titles; they can be two books",
	importer.BookNarratorsDiffer: "the parts name different readers",
	importer.BookAlbumsDiffer:    "the parts name different books",
}

// bookPlan matches the books of one Library folder.
type bookPlan struct {
	s    *Service
	db   Reader
	lf   mediafiles.LibraryFolder
	find *bookFinder
	p    *AdoptPlan
}

// planBookAdopt scans a books folder: every ebook and audiobook in it is read,
// sorted into books and matched, whatever the folders are. Nothing is written
// to the folder. Each folder directly in it is one step, at most the scan limit
// of them, and the files that lie loose come last. seed and save are as in
// planMusicAdopt.
func (s *Service) planBookAdopt(ctx context.Context, lf mediafiles.LibraryFolder, after string, seed *AdoptPlan, save func(AdoptPlan) error) (AdoptPlan, error) {
	ctx = metadata.MemberLookup(ctx)
	db := s.Store.Read()
	source, err := s.books()
	if err != nil {
		return AdoptPlan{}, err
	}
	ns, err := mediafiles.ReadNaming(ctx, db)
	if err != nil {
		return AdoptPlan{}, err
	}
	p := AdoptPlan{Kind: "book", LibraryFolderID: lf.ID, Path: lf.Path, Folders: []AdoptCandidate{}, Counts: map[string]int{}, Limit: ns.AdoptScanLimit}
	if seed != nil && seed.LibraryFolderID == lf.ID {
		p.Folders = append(p.Folders, seed.Folders...)
		for k, v := range seed.Counts {
			p.Counts[k] = v
		}
		after = cmp.Or(seed.Next, after)
	}
	ents, err := os.ReadDir(lf.Path)
	if err != nil {
		return p, fmt.Errorf("the Library folder cannot be read: %w", err)
	}
	p.Warning = MountWarning(ctx, db, lf, ents)
	p.Offset, p.Total = ScanPlace(ents, after)
	total := ScanTotal(ents, after, p.Limit)
	b := bookPlan{s: s, db: db, lf: lf, find: newBookFinder(source), p: &p}
	done := 0
	ReportScan(ctx, done, total)
	for _, e := range ents {
		if !ScanWants(e, after) || e.Name() == importer.HoldingDir {
			continue
		}
		if done >= p.Limit {
			p.More = true
			return p, nil
		}
		if err := b.unit(ctx, e.Name(), false); err != nil {
			return p, err
		}
		done, p.Next = done+1, e.Name()
		ReportScan(ctx, done, total)
		if save != nil {
			part := p
			part.More, part.Partial = true, true
			if err := save(part); err != nil {
				return p, err
			}
		}
	}
	p.Next = ""
	return p, b.unit(ctx, "", true)
}

func (b bookPlan) add(c AdoptCandidate) {
	if c.Videos == nil {
		c.Videos = []AdoptVideo{}
	}
	if c.Others == nil {
		c.Others = []AdoptMatch{}
	}
	if len(c.Videos) > maxAlbumFileDetail {
		c.Videos, c.Cut = c.Videos[:maxAlbumFileDetail], true
	}
	b.p.Folders = append(b.p.Folders, c)
	b.p.Counts[c.Status]++
}

// unit reads one part of the folder and adds a row for each book in it.
func (b bookPlan) unit(ctx context.Context, dir string, loose bool) error {
	var owners map[string]mediafiles.BookFileOwner
	units, err := readBookUnits(ctx, b.lf.Path, dir, loose, func(files map[string]unitFile) (bool, error) {
		var err error
		if owners == nil {
			owners, err = mediafiles.BookFilesUnder(ctx, b.db, b.lf.ID, dir, false)
		}
		for rel := range files {
			if _, ok := owners[rel]; !ok && importer.IsBookFile(rel) {
				return false, err
			}
		}
		return len(owners) > 0, err
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		b.add(AdoptCandidate{Folder: dir, ParsedName: dir, Status: "unmatched", Why: whyUnitUnread})
		return nil
	}
	for i := range units {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := b.rows(ctx, &units[i], owners); err != nil {
			return err
		}
	}
	return nil
}

func (b bookPlan) rows(ctx context.Context, u *bookUnit, owners map[string]mediafiles.BookFileOwner) error {
	if u.err != nil {
		b.add(AdoptCandidate{Folder: cmp.Or(u.dir, b.lf.Path), ParsedName: path.Base(cmp.Or(u.dir, b.lf.Path)), Status: "unmatched", Why: whyUnitUnread})
		return nil
	}
	if len(u.read.Books) == 0 && len(u.read.Refused) == 0 {
		return b.knownRows(ctx, u, owners)
	}
	shown := map[string]bool{}
	for _, d := range u.books() {
		for _, r := range d.refusedBeside() {
			shown[r.Path] = true
		}
		c, err := b.match(ctx, d, owners)
		if err != nil {
			return err
		}
		b.add(c)
	}
	for _, r := range u.read.Refused {
		if shown[r.Path] {
			continue
		}
		rel := u.at(r.Path)
		c := AdoptCandidate{Folder: rel, ParsedName: path.Base(rel), Status: "no_video", Why: whyCannotRead, Videos: []AdoptVideo{{rel, r.Size}},
			Book: &AdoptBook{Forms: []AdoptBookForm{}, Evidence: []BookEvidence{}, Editions: []AdoptBookEdition{}, Extras: []AdoptVideo{}, Refused: []AdoptBookRefused{{rel, string(r.Why), r.Detail}}}}
		if halfCopied(r) {
			c.Status, c.Why = ArrivingStatus, whyArriving
		}
		b.add(c)
	}
	return nil
}

// knownRows adds a row for each book of a unit whose files are all known.
func (b bookPlan) knownRows(ctx context.Context, u *bookUnit, owners map[string]mediafiles.BookFileOwner) error {
	byTitle := map[int64][]string{}
	for rel := range u.files {
		if o, ok := owners[rel]; ok && importer.IsBookFile(rel) {
			byTitle[o.TitleID] = append(byTitle[o.TitleID], rel)
		}
	}
	in := map[string]int{} // how many books are in each folder
	for _, files := range byTitle {
		in[folderOf(files)]++
	}
	for _, id := range slices.Sorted(maps.Keys(byTitle)) {
		files := byTitle[id]
		slices.Sort(files)
		c := AdoptCandidate{Folder: folderOf(files), Status: "in_library", Why: whyInLibrary, TitleID: id}
		if c.Folder == "" || in[c.Folder] > 1 {
			c.Folder = files[0]
		}
		c.ParsedName = path.Base(c.Folder)
		for _, f := range files {
			c.Videos = append(c.Videos, AdoptVideo{f, u.files[f].size})
		}
		m, err := b.libraryMatch(ctx, id)
		if err != nil {
			return err
		}
		c.Match = m
		b.add(c)
	}
	return nil
}

func (b bookPlan) libraryMatch(ctx context.Context, titleID int64) (*AdoptMatch, error) {
	var t mediafiles.Title
	if err := database.Get(ctx, b.db, "titles", titleID, &t); err != nil {
		return nil, err
	}
	m := AdoptMatch{ID: mediafiles.BookIDKey + ":" + t.SourceIDs[mediafiles.BookIDKey], Name: t.Name, Score: 1, TitleID: t.ID}
	if t.Year != nil {
		m.Year = *t.Year
	}
	return &m, nil
}

// match says which book d is, what it is held for and what the Library has of
// it already.
func (b bookPlan) match(ctx context.Context, d bookOnDisk, owners map[string]mediafiles.BookFileOwner) (AdoptCandidate, error) {
	clues := cluesOf(d.book, d.place)
	c := AdoptCandidate{Folder: d.key, ParsedName: path.Base(d.key), Book: d.describe()}
	if len(clues.titles) > 0 {
		c.ParsedName = clues.titles[0]
	}
	for _, p := range d.paths() {
		c.Videos = append(c.Videos, AdoptVideo{p, d.unit.files[p].size})
	}
	// A form whose files the Library knows says which book the others are.
	var owner int64
	left := 0
	for i, f := range d.forms {
		has := !slices.ContainsFunc(f.paths(d.unit), func(p string) bool { _, ok := owners[p]; return !ok })
		c.Book.Forms[i].InLibrary = has
		if !has {
			left++
		}
		for _, p := range f.paths(d.unit) {
			owner = cmp.Or(owner, owners[p].TitleID)
		}
	}
	if left == 0 {
		m, err := b.libraryMatch(ctx, owner)
		c.Status, c.Why, c.TitleID, c.Match = "in_library", whyInLibrary, owner, m
		return c, err
	}
	if d.unit.arriving(d.paths(), d.refusedBeside(), b.s.now()) {
		c.Status, c.Why = ArrivingStatus, whyArriving
		return c, nil
	}
	found, err := b.candidates(ctx, clues, owner)
	if err != nil {
		if ctx.Err() != nil {
			return c, ctx.Err()
		}
		if AdoptWaitable(err) {
			c.Status, c.Why, b.p.Warning = NotLookedUp, MetadataNotAnswering, cmp.Or(b.p.Warning, MetadataNotAnsweringScan)
			return c, nil
		}
		c.Status, c.Why = "unmatched", "the lookup failed ("+err.Error()+"); look it up by hand or scan again later"
		return c, nil
	}
	if len(found) == 0 || found[0].book == nil {
		for _, o := range found {
			c.Others = append(c.Others, o.match())
		}
		c.Status, c.Why = "unmatched", whyNoBook
		if len(clues.titles) == 0 {
			c.Why = whyNothingNamed
		}
		return c, nil
	}
	first := found[0]
	m := first.match()
	c.Match = &m
	for _, o := range found[1:] {
		c.Others = append(c.Others, o.match())
	}
	var hold []string
	if owner == 0 {
		if why := first.whyUnsure(first.id); why != "" {
			hold = append(hold, why)
		}
		if len(found) > 1 && found[1].sure() && found[1].score == first.score && found[1].id == first.id {
			hold = append(hold, whyMaybeTwo)
		}
	}
	c.Book.Evidence = first.evidence()
	c.Book.Editions = bookEditions(*first.book)
	for i, f := range d.forms {
		row := &c.Book.Forms[i]
		pick := cluesOfForm(f.read).pickEdition(first.book.Editions, f.format, f.lengthMS())
		row.Edition, row.Evidence, row.Why = pick.id, append([]BookEvidence{}, pick.evidence...), pick.why
		if row.InLibrary {
			continue
		}
		for _, x := range f.doubts {
			hold = append(hold, doubtWhy[x.Kind])
		}
		if pick.why != "" {
			hold = append(hold, pick.why)
		}
	}
	if c.Book.twoUntold() {
		hold = append(hold, whyTwoReadings)
	}
	if err := b.beside(ctx, &c, *first.book, owner); err != nil {
		return c, err
	}
	if c.Status == "" {
		c.Status, c.Why = "matched", cmp.Or(c.Why, whyBookFits)
		if len(hold) > 0 {
			c.Status, c.Why = "unsure", hold[0]
		}
	}
	return c, nil
}

// twoUntold says two forms of one format are here and it is not known which
// editions both are, so they cannot come in as two copies.
func (b *AdoptBook) twoUntold() bool {
	n, untold := map[string]int{}, map[string]bool{}
	for _, f := range b.Forms {
		if !f.InLibrary {
			n[f.Format]++
			untold[f.Format] = untold[f.Format] || f.Edition == ""
		}
	}
	return n[mediafiles.BookAudiobook] > 1 && untold[mediafiles.BookAudiobook]
}

// candidates are the books d can be. When a file of it belongs to a book in
// the Library, the others go to that one.
func (b bookPlan) candidates(ctx context.Context, clues bookClues, owner int64) ([]foundBook, error) {
	if owner == 0 {
		return b.find.find(ctx, clues)
	}
	m, err := b.libraryMatch(ctx, owner)
	if err != nil {
		return nil, err
	}
	x, err := b.find.book(ctx, strings.TrimPrefix(m.ID, mediafiles.BookIDKey+":"))
	if err != nil || x == nil {
		return nil, err
	}
	return []foundBook{{book: x, cover: b.find.source.Cover(*x), bookFit: clues.readBy(x.Editions).fitBook(bookNames(*x), x.Subtitle, authorNames(*x), x.Series), id: true}}, nil
}

// beside compares the forms with what the Library has of the book.
func (b bookPlan) beside(ctx context.Context, c *AdoptCandidate, x metadata.Book, owner int64) error {
	id := owner
	if id == 0 {
		var err error
		if id, err = mediafiles.BookByIDs(ctx, b.db, 0, append([]string{x.ID}, x.MergedFrom...), x.IDs); err != nil || id == 0 {
			return err
		}
	}
	c.TitleID, c.Match.TitleID = id, id
	copies, err := mediafiles.BookCopies(ctx, b.db, id)
	if err != nil {
		return err
	}
	another, fresh := false, false
	for i := range c.Book.Forms {
		f := &c.Book.Forms[i]
		if f.InLibrary {
			continue
		}
		switch bookCopyFor(copies, f.Format, f.Edition) {
		case copyThere:
			f.InLibrary = true
		case copyOther:
			another = true
		case copyFree:
			fresh = true
		}
	}
	switch {
	case fresh:
		c.Why = whyJoins
	case another:
		c.Status, c.Why = "version", whyAnotherCopy
	default:
		c.Status, c.Why = "in_library", whyHasThis
	}
	return nil
}

// What the Library has for a form of a book.
type copyKind int

const (
	copyFree  copyKind = iota // no files of that format
	copyThere                 // files of it, or maybe of it
	copyOther                 // files of other editions only
)

func bookCopyFor(copies []mediafiles.BookCopy, format, edition string) copyKind {
	out := copyFree
	for _, v := range copies {
		if v.BookFormat != format || v.Files == 0 {
			continue
		}
		if edition == "" || v.SourceID == "" || v.SourceID == bookSourceID(edition) {
			return copyThere
		}
		out = copyOther
	}
	return out
}

func (f bookFit) evidence() []BookEvidence {
	out := []BookEvidence{f.title, f.author}
	if f.series.Files != "" {
		out = append(out, f.series)
	}
	return out
}

func bookEditions(x metadata.Book) []AdoptBookEdition {
	out := []AdoptBookEdition{}
	for _, e := range x.Editions {
		if e.Format != metadata.BookPrint {
			out = append(out, AdoptBookEdition{ID: e.ID, Format: e.Format, Title: e.Title, Language: e.Language, Published: e.Published, Publisher: e.Publisher,
				Narrators: e.Narrators, LengthMS: e.LengthMS, Abridged: e.Abridged})
		}
	}
	return out
}

// describe is d as a plan shows it, before it is matched.
func (d bookOnDisk) describe() *AdoptBook {
	out := &AdoptBook{Forms: []AdoptBookForm{}, Evidence: []BookEvidence{}, Editions: []AdoptBookEdition{}, Extras: []AdoptVideo{}, Refused: []AdoptBookRefused{}}
	for _, f := range d.forms {
		paths := f.paths(d.unit)
		row := AdoptBookForm{Key: paths[0], Format: f.format, Types: []string{}, Files: len(paths), Size: f.size(), LengthMS: f.lengthMS(), Doubts: []AdoptBookDoubt{}, Evidence: []BookEvidence{}}
		for _, r := range f.read {
			row.Types = addNew(row.Types, r.Type)
		}
		if f.format == mediafiles.BookAudiobook {
			row.Narrators = hintValues(f.read[0].Hints.Narrators)
		}
		for _, x := range f.doubts {
			row.Doubts = append(row.Doubts, AdoptBookDoubt{string(x.Kind), x.Detail})
		}
		out.Forms = append(out.Forms, row)
	}
	for _, f := range d.companions(time.Time{}) {
		out.Extras = append(out.Extras, AdoptVideo{f.RelativePath, f.Size})
	}
	for _, r := range d.refusedBeside() {
		out.Refused = append(out.Refused, AdoptBookRefused{d.unit.at(r.Path), string(r.Why), r.Detail})
	}
	return out
}

// savedPlan is the part of a plan a scan that was stopped had saved, nil when
// there is none.
func savedPlan(r *jobs.Run) *AdoptPlan {
	var p AdoptPlan
	raw, err := json.Marshal(r.Job.Result["plan"])
	if err != nil || json.Unmarshal(raw, &p) != nil || !p.Partial {
		return nil
	}
	return &p
}

// everySoOften saves a plan at most every scanProgressEvery: a book is read much
// faster than an artist, and a plan of thousands is big.
func everySoOften(save func(AdoptPlan) error) func(AdoptPlan) error {
	last := time.Now()
	return func(p AdoptPlan) error {
		if time.Since(last) < max(scanProgressEvery, time.Duration(len(p.Folders))*10*time.Millisecond) {
			return nil
		}
		last = time.Now()
		return save(p)
	}
}
