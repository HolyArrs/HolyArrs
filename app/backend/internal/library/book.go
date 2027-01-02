package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// Errors from adding a book.
var (
	ErrNoBookFolder  = errors.New("no books Library folder")
	ErrBadBookID     = errors.New("a book is named by holyarrs:<id>, isbn:<number>, asin:<code>, openlibrary:<id> or goodreads:<id>")
	ErrNoBookSource  = errors.New("no book details source is set up")
	ErrNoBookForm    = errors.New("choose the ebook, the audiobook or both")
	ErrTooManyForms  = errors.New("at most 6 copies of a book at once")
	ErrBookFormTwice = errors.New("the book already has this ebook or audiobook; pick another edition for a second one")
	ErrBadBookGate   = errors.New("release_gate must be announced or released for a book")
	ErrBookNeverAdd  = errors.New("this book is on the Never-add list")
)

// BookSource gives book details: metadata.Books, or a stand-in in tests.
type BookSource interface {
	Book(ctx context.Context, id, lang string) (metadata.Book, error)
	BookBy(ctx context.Context, site, value, lang string) (metadata.Book, error)
	Search(ctx context.Context, q metadata.BookQuery) (metadata.BookPage, error)
	// Cover is the address of the book's cover, "" when it has none.
	Cover(b metadata.Book) string
	// Photo is the address of an author's picture, "" when there is none.
	Photo(a metadata.BookAuthor) string
	// Author is an author with one page of the books, Series a series with its
	// books in order.
	Author(ctx context.Context, id string, page int) (metadata.BookAuthor, error)
	Series(ctx context.Context, id string) (metadata.BookSeries, error)
}

// bookLanguage is the language details are kept in, as a movie's are.
const bookLanguage = "en"

// BookAlreadyAddedError says the book is already in the Library.
type BookAlreadyAddedError struct{ TitleID int64 }

// InLibrary is the title already in the Library.
func (e *BookAlreadyAddedError) InLibrary() int64 { return e.TitleID }

func (e *BookAlreadyAddedError) Error() string {
	return fmt.Sprintf("this book is already in the Library (Title %d)", e.TitleID)
}

// BookForm is one copy wanted of a book: its ebook, its audiobook, or one
// more narration.
type BookForm struct {
	Format string `json:"format"` // ebook or audiobook
	// EditionID is the metadata server's id of the edition wanted; empty takes
	// any edition in the format.
	EditionID       string `json:"edition_id"`
	Label           string `json:"label"`
	PickRulesID     int64  `json:"pick_rules_id"`
	LibraryFolderID int64  `json:"library_folder_id"` // 0: the first form's
	KeepUpToDate    *bool  `json:"keep_up_to_date"`
}

// BookAddOptions are the choices made when adding a book. Zero values take
// the defaults: the first books Library folder, kept up to date, searched
// for once each form is out.
type BookAddOptions struct {
	Forms           []BookForm `json:"forms"`
	LibraryFolderID int64      `json:"library_folder_id"`
	KeepUpToDate    *bool      `json:"keep_up_to_date"`
	ReleaseGate     string     `json:"release_gate"` // released or announced
	GateDelayDays   int        `json:"gate_delay_days"`
	Tags            []string   `json:"tags"`
	// WhyAdded records why the book was added (by_hand when empty).
	WhyAdded string     `json:"-"`
	place    *bookPlace // the files are on disk already, one place for each form
}

func (o *BookAddOptions) check() error {
	if o.WhyAdded == "" {
		o.WhyAdded = "by_hand"
	}
	if o.ReleaseGate == "" {
		o.ReleaseGate = GateReleased
	}
	switch o.WhyAdded {
	case "by_hand", "list", "series_follow", "author_follow", "ask", "import", "migration":
	default:
		return ErrUnknownWhyAdded
	}
	switch {
	case !validBookGate(o.ReleaseGate):
		return ErrBadBookGate
	case o.GateDelayDays < 0 || o.GateDelayDays > 365:
		return ErrBadDelay
	case len(o.Forms) == 0:
		return ErrNoBookForm
	case len(o.Forms) > 6:
		return ErrTooManyForms
	}
	for _, f := range o.Forms {
		if f.Format != mediafiles.BookEbook && f.Format != mediafiles.BookAudiobook {
			return ErrNoBookForm
		}
		if f.Label != "" {
			if _, err := CleanLabel(f.Label); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) books() (BookSource, error) {
	if s.Books == nil || !startup.FeatureOn(startup.Books) {
		return nil, ErrNoBookSource
	}
	return s.Books, nil
}

// LookupBook reads a book by id ("holyarrs:<id>", "isbn:<number>", etc.) from
// the configured book metadata source.
func (s *Service) LookupBook(ctx context.Context, id string) (metadata.Book, error) {
	p, err := s.books()
	if err != nil {
		return metadata.Book{}, err
	}
	return lookupBook(ctx, p, id)
}

// BookOnNeverAdd says whether any of the book's ids are on the Never-add list.
func BookOnNeverAdd(ctx context.Context, db database.Querier, ids []string) (bool, error) {
	return mediafiles.BookOnNeverAdd(ctx, db, ids)
}

// bookSourceKind is optionally implemented by a BookSource to report its
// active provider ("holyarrs", "openlibrary", or "" when off).
type bookSourceKind interface{ SourceKind() string }

func activeBookSource(p BookSource) string {
	if p == nil {
		return ""
	}
	if k, ok := p.(bookSourceKind); ok {
		return k.SourceKind()
	}
	return metadata.HolyArrsBookSource
}

// lookupBook reads the book id names, such as "holyarrs:<id>",
// "openlibrary:<OL...W>" or "isbn:<number>".
func lookupBook(ctx context.Context, p BookSource, id string) (metadata.Book, error) {
	site, value, _ := strings.Cut(strings.TrimSpace(id), ":")
	site, value = strings.ToLower(strings.TrimSpace(site)), strings.TrimSpace(value)
	switch {
	case value == "":
	case site == mediafiles.BookIDKey && metadata.ValidBookID(value):
		return p.Book(ctx, value, bookLanguage)
	case site == mediafiles.BookOpenLibraryKey && metadata.IsOpenLibraryWorkID(value):
		if activeBookSource(p) == metadata.OpenLibrarySource {
			return p.Book(ctx, value, bookLanguage)
		}
		return p.BookBy(ctx, site, value, bookLanguage)
	case slices.Contains(metadata.BookBySites, site):
		return p.BookBy(ctx, site, value, bookLanguage)
	}
	return metadata.Book{}, ErrBadBookID
}

// bookISBNs collects every unique clean ISBN from a book's editions (including
// print editions), ISBN-13 before ISBN-10.
func bookISBNs(b metadata.Book) []string {
	var isbn13, isbn10 []string
	seen := map[string]bool{}
	for _, e := range b.Editions {
		for _, raw := range e.ISBNs {
			c := metadata.CleanISBN(raw)
			if c == "" || seen[c] {
				continue
			}
			seen[c] = true
			if len(c) == 13 {
				isbn13 = append(isbn13, c)
			} else {
				isbn10 = append(isbn10, c)
			}
		}
	}
	return append(isbn13, isbn10...)
}

// refuseBook is the error for a book already in the Library: by the source's
// id, one it had before a merge, another site's id, or a shared ISBN.
func refuseBook(ctx context.Context, q database.Querier, except int64, b metadata.Book) error {
	id, err := findBookInLibrary(ctx, q, except, b)
	if err != nil {
		return err
	}
	if id != 0 {
		return &BookAlreadyAddedError{TitleID: id}
	}
	return nil
}

func findBookInLibrary(ctx context.Context, q database.Querier, except int64, b metadata.Book) (int64, error) {
	sites := map[string]string{}
	for k, v := range b.IDs {
		sites[k] = v
	}
	var serverIDs []string
	if metadata.BookSourceKind(b.Source) == metadata.OpenLibrarySource {
		if b.ID != "" {
			sites[mediafiles.BookOpenLibraryKey] = b.ID
		}
	} else {
		serverIDs = append([]string{b.ID}, b.MergedFrom...)
	}
	id, err := mediafiles.BookByIDs(ctx, q, except, serverIDs, sites)
	if err != nil || id != 0 {
		return id, err
	}
	return mediafiles.BookByISBNs(ctx, q, except, bookISBNs(b))
}

// AddBook adds a book by id: one Title with its single Item, its editions,
// authors and series, and a Version with one Slot for each form wanted. Each
// Slot starts not_out_yet or wanted by its own form's release day. A details
// refresh Job follows, which fetches the cover.
func (s *Service) AddBook(ctx context.Context, id string, opt BookAddOptions, by domain.Actor) (titleID, jobID int64, err error) {
	if err := opt.check(); err != nil {
		return 0, 0, err
	}
	p, err := s.books()
	if err != nil {
		return 0, 0, err
	}
	db, downloads := s.Store.Read(), s.DownloadFolders(ctx)
	first := opt.Forms[0]
	if first.LibraryFolderID == 0 {
		first.LibraryFolderID = opt.LibraryFolderID
	}
	var lf mediafiles.LibraryFolder
	var turn *Turn
	if opt.place != nil {
		lf = opt.place.lf // nothing is written there
	} else {
		var hands bool
		if lf, hands, turn, err = TitleFolder(ctx, s.Store, first.LibraryFolderID, "book", 0, downloads, opt.WhyAdded != "by_hand", by); err != nil {
			return 0, 0, err
		}
		defer DropTurn(turn)
		if h := CheckUse(lf, downloads); !hands && !h.Usable() {
			return 0, 0, &FolderError{Health: h}
		}
	}
	for _, f := range opt.Forms[1:] {
		if f.LibraryFolderID != 0 && f.LibraryFolderID != lf.ID {
			if _, err := CheckVersionFolder(ctx, db, f.LibraryFolderID, "book", downloads); err != nil {
				return 0, 0, err
			}
		}
	}
	b, err := lookupBook(ctx, p, id)
	if err != nil {
		return 0, 0, err
	}
	// Asked before the folder is listed, so a refusal never waits for the
	// disk, and again inside the write.
	if err := refuseBook(ctx, db, 0, b); err != nil {
		return 0, 0, err
	}
	ns, err := mediafiles.ReadNaming(ctx, db)
	if err != nil {
		return 0, 0, err
	}
	now := s.now()
	keep := opt.KeepUpToDate == nil || *opt.KeepUpToDate
	t := mediafiles.Title{Kind: "book", MetadataSource: metadata.BookSourceKind(b.Source), KeepUpToDate: keep, NewPartsPolicy: "all",
		ReleaseGate: opt.ReleaseGate, GateDelayDays: opt.GateDelayDays, GateDriver: "none", MusicTypes: []string{}, WhyAdded: opt.WhyAdded,
		Artwork: []string{}, State: "active", Tags: TitleTags(lf, opt.Tags)}
	applyBook(&t, b, true, now)
	want := bookFolder(ns, t, b)
	var onDisk FolderList
	if opt.place == nil {
		onDisk = listForAdd(lf.Path, want)
	}
	unlock, err := s.Store.LockFilesCtx(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer unlock()
	err = s.Store.Write(ctx, func(tx *sql.Tx) error {
		if err := refuseBook(ctx, tx, 0, b); err != nil {
			return err
		}
		if lf.LookOnly {
			keep, t.KeepUpToDate = false, false // look-only: never searched
		}
		if _, err := database.Insert(tx, "titles", &t, by); err != nil {
			return err
		}
		if _, err := database.Insert(tx, "items", &mediafiles.Item{TitleID: t.ID, Kind: "book", KeepUpToDate: keep}, by); err != nil {
			return err
		}
		if err := mediafiles.SetBookFirstOutTx(ctx, tx, t.ID, musicDate(b.FirstPublished)); err != nil {
			return err
		}
		if err := mediafiles.SyncBookTx(ctx, tx, t.ID, bookDetails(b), now, by); err != nil {
			return err
		}
		editions, err := mediafiles.BookEditions(ctx, tx, t.ID)
		if err != nil {
			return err
		}
		if opt.place != nil {
			for _, f := range opt.place.forms {
				in := VersionInput{BookFormat: f.format, LibraryFolderID: lf.ID, FolderName: f.folder, inPlace: true}
				if in.BookEditionID, err = editionRow(editions, f.edition); err != nil {
					return err
				}
				if err := s.placeFormTx(ctx, tx, t, in, f, by); err != nil {
					return err
				}
			}
			return nil
		}
		year := 0
		if t.Year != nil {
			year = *t.Year
		}
		folder, err := onDisk.FindForAdd(ctx, tx, lf.ID, &t, year, "", false)
		if err != nil {
			return err
		}
		if !ExistingVersionFolderOK(folder) {
			folder = want
		}
		if taken, err := mediafiles.FolderTaken(ctx, tx, lf.ID, folder); err != nil {
			return err
		} else if taken {
			folder = want + " [" + b.ID + "]" // another book of this name and year
		}
		for i, f := range opt.Forms {
			in := VersionInput{Label: f.Label, PickRulesID: f.PickRulesID, LibraryFolderID: f.LibraryFolderID, KeepUpToDate: f.KeepUpToDate, BookFormat: f.Format}
			if in.LibraryFolderID == 0 || i == 0 {
				in.LibraryFolderID = lf.ID
			}
			if i == 0 {
				in.FolderName, in.ExistingFolder = folder, true
			}
			if in.BookEditionID, err = editionRow(editions, f.EditionID); err != nil {
				return err
			}
			if _, err := addBookVersionTx(ctx, tx, t, in, now, by); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	KeepTurn(ctx, s.Store, turn)
	forms := make([]string, len(opt.Forms))
	for i, f := range opt.Forms {
		forms[i] = f.Format
	}
	s.Emit(ctx, &domain.Event{Actor: by, Kind: domain.EventTitleAdded, TitleID: &t.ID, Summary: "Added " + t.Name,
		Data: map[string]any{"why_added": t.WhyAdded, "release_gate": t.ReleaseGate, "gate_delay_days": t.GateDelayDays, "forms": forms}, GroupKey: GroupKey(t.ID)})
	jobID, _, err = s.Queue.Enqueue(ctx, KindRefreshTitle, &domain.Subject{Type: "title", ID: t.ID}, map[string]any{"new": true},
		KindRefreshTitle+":"+strconv.FormatInt(t.ID, 10), by)
	return t.ID, jobID, err
}

// bookSourceID is the source id kept with an edition, author or series.
func bookSourceID(id string) string { return mediafiles.BookQualifiedID("", id) }

// applyBook copies looked-up details onto a book. With takeID the Title takes
// the id answered by b's source while preserving all ids from other sources
// (holyarrs, openlibrary, goodreads, isbn, isbns, asin) and any user edits.
func applyBook(t *mediafiles.Title, b metadata.Book, takeID bool, now time.Time) {
	src := metadata.BookSourceKind(b.Source)
	existing := t.ID != 0
	ids := map[string]string{}
	for k, v := range t.SourceIDs {
		ids[k] = v
	}
	if takeID {
		if src == metadata.OpenLibrarySource {
			if b.ID != "" {
				ids[mediafiles.BookOpenLibraryKey] = b.ID
			}
		} else {
			was := strings.FieldsFunc(ids[mediafiles.BookWasKey], func(r rune) bool { return r == ',' })
			if old := ids[mediafiles.BookIDKey]; old != "" && old != b.ID && !slices.Contains(was, old) {
				was = append(was, old)
			}
			if len(was) > 0 {
				ids[mediafiles.BookWasKey] = strings.Join(was, ",")
			}
			ids[mediafiles.BookIDKey] = b.ID
		}
	}
	// Only the ids of sites about books: an id of its film would pull in
	// what the rest of the app knows about the film.
	for _, site := range mediafiles.BookSiteKeys {
		if v := b.IDs[site]; v != "" {
			ids[site] = v
		}
	}
	// Preserve every ISBN (including print editions) and any ASIN across source switches.
	mergeBookISBNs(ids, bookISBNs(b))
	if ids[mediafiles.BookASINKey] == "" {
		for _, e := range b.Editions {
			if len(e.ASINs) > 0 && e.ASINs[0] != "" {
				ids[mediafiles.BookASINKey] = e.ASINs[0]
				break
			}
		}
	}
	t.SourceIDs = ids
	t.MetadataSource = src
	t.BookMatchNote = ""
	t.ProviderName = b.Title
	if t.CustomName != nil && strings.TrimSpace(*t.CustomName) != "" {
		t.Name, t.SortName = *t.CustomName, SortName(*t.CustomName)
	} else {
		t.Name, t.SortName = b.Title, SortName(b.Title)
	}
	other := b.OtherNames
	if b.Subtitle != "" {
		other = append([]string{b.Title + ": " + b.Subtitle}, other...)
	}
	t.Aliases = MergeAliases(t.Aliases, b.Title, other)
	t.KeepSearchWords()
	str := func(v string) *string {
		if v == "" {
			return nil
		}
		return &v
	}
	if !existing || b.Overview != "" {
		t.Overview = str(b.Overview)
	}
	if !existing || b.Language != "" {
		t.OriginalLanguage = str(b.Language)
	}
	if first := musicDate(b.FirstPublished); first != nil {
		y := first.Year()
		t.Year = &y
		t.Status = "announced"
		if !now.Before(*first) {
			t.Status = "released"
		}
	} else if !existing {
		t.Year = nil
		t.Status = "announced"
	}
	genres := b.Genres
	if existing && len(genres) == 0 && len(t.Genres) > 0 {
		genres = t.Genres
	}
	rating := metadata.BookAgeRating(b.Adult)
	if existing && src == metadata.OpenLibrarySource && t.Rating != "" {
		rating = t.Rating // Open Library has no adult rating flag; keep what was known
	}
	score, votes := 0.0, 0
	if r := b.Rating; r != nil {
		score, votes = r.Value/r.Max*10, int(min(r.Votes, 1<<31-1))
	} else if existing && src == metadata.OpenLibrarySource && t.Score != nil {
		score, votes = *t.Score, t.Votes // Open Library work endpoints carry no ratings
	}
	ApplyDetails(t, "", "", genres, rating, nil, 0, score, votes)
}

func mergeBookISBNs(ids map[string]string, fresh []string) {
	var isbn13, isbn10 []string
	seen := map[string]bool{}
	add := func(raw string) {
		c := metadata.CleanISBN(raw)
		if c == "" || seen[c] {
			return
		}
		seen[c] = true
		if len(c) == 13 {
			isbn13 = append(isbn13, c)
		} else {
			isbn10 = append(isbn10, c)
		}
	}
	if v := ids[mediafiles.BookISBNKey]; v != "" {
		add(v)
	}
	for _, v := range strings.Split(ids[mediafiles.BookISBNsKey], ",") {
		add(v)
	}
	for _, v := range fresh {
		add(v)
	}
	all := append(isbn13, isbn10...)
	if len(all) == 0 {
		return
	}
	if len(all) > 50 {
		all = all[:50]
	}
	ids[mediafiles.BookISBNKey] = all[0]
	ids[mediafiles.BookISBNsKey] = strings.Join(all, ",")
}

// bookDetails are the rows kept with a book: its editions, authors and
// series. Printed editions are left out of book_editions; their ISBNs are kept
// on Title.SourceIDs by applyBook.
func bookDetails(b metadata.Book) mediafiles.BookDetails {
	src := metadata.BookSourceKind(b.Source)
	d := mediafiles.BookDetails{
		EditionsComplete: b.EditionsComplete,
		SeriesComplete:   b.EditionsComplete && src == metadata.HolyArrsBookSource,
	}
	for _, e := range b.Editions {
		if e.Format == metadata.BookPrint {
			continue
		}
		source := mediafiles.BookQualifiedID(src, e.ID)
		row := mediafiles.BookEdition{Format: e.Format, SourceID: &source, Name: e.Title, Language: e.Language,
			ReleaseDate: musicDate(e.Published), ReleaseDatePrecision: musicDatePrecision(e.Published),
			ISBNs: append([]string{}, e.ISBNs...), ASINs: append([]string{}, e.ASINs...), Narrators: append([]string{}, e.Narrators...),
			Abridged: e.Abridged, Production: e.Production, Preferred: e.ID == b.PreferredEbook || e.ID == b.PreferredAudiobook}
		if e.LengthMS > 0 {
			ms := e.LengthMS
			row.LengthMS = &ms
		}
		d.Editions = append(d.Editions, row)
	}
	for _, a := range b.Authors {
		source := mediafiles.BookQualifiedID(src, a.ID)
		d.Authors = append(d.Authors, mediafiles.BookAuthor{SourceID: &source, Name: a.Name, SortName: authorSortName(a.Name)})
	}
	for _, p := range b.Series {
		source := mediafiles.BookQualifiedID(src, p.ID)
		d.Series = append(d.Series, mediafiles.BookInSeries{BookSeries: mediafiles.BookSeries{SourceID: &source, Name: p.Name},
			Place: mediafiles.BookSeriesTitle{Position: p.Position, SortPosition: p.Sort, IsMain: p.Main}})
	}
	return d
}

// authorSortName puts the last word of a name first: "Writer, Dee".
func authorSortName(name string) string {
	at := strings.LastIndex(name, " ")
	if at < 0 {
		return name
	}
	return name[at+1:] + ", " + name[:at]
}

func authorNames(b metadata.Book) []string {
	out := make([]string, len(b.Authors))
	for i, a := range b.Authors {
		out[i] = a.Name
	}
	return out
}

// bookFolder is a new book's folder from the book naming patterns.
func bookFolder(ns mediafiles.NamingSettings, t mediafiles.Title, b metadata.Book) string {
	f := mediafiles.BookFacts{Title: t.Name}
	if t.Year != nil {
		f.Year = *t.Year
	}
	if len(b.Authors) > 0 {
		f.Author = b.Authors[0].Name
		f.AuthorSort = authorSortName(b.Authors[0].Name)
	}
	for _, s := range b.Series {
		if s.Main || f.Series == "" {
			f.Series, f.SeriesNumber = s.Name, s.Position
			if s.Main {
				break
			}
		}
	}
	if mediafiles.CleanWith(ns.For(mediafiles.PartBooks), f.Title) == "" {
		_, fallbackID := mediafiles.TitleBookRef(t)
		f.Title = "Book " + mediafiles.CleanWith(ns.For(mediafiles.PartBooks), fallbackID)
	}
	if len(b.Authors) == 0 {
		return mediafiles.BookFolder(ns, f)
	}
	return mediafiles.BookFolderPath(ns, f)
}
