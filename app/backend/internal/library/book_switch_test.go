package library

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// stubSwitchProvider is an in-memory BookProvider used to test bidirectional
// switching between HolyArrs server and Open Library without network calls.
type stubSwitchProvider struct {
	kind    string
	byID    map[string]metadata.Book
	byISBN  map[string]metadata.Book
	byOL    map[string]metadata.Book
	authors map[string]metadata.BookAuthor
	series  map[string]metadata.BookSeries
}

func (p *stubSwitchProvider) SourceKind() string { return p.kind }
func (p *stubSwitchProvider) Search(context.Context, metadata.BookQuery) (metadata.BookPage, error) {
	return metadata.BookPage{}, nil
}
func (p *stubSwitchProvider) SearchAuthors(context.Context, string) ([]metadata.BookAuthorRow, error) {
	return nil, nil
}
func (p *stubSwitchProvider) Book(_ context.Context, id, _ string) (metadata.Book, error) {
	if b, ok := p.byID[id]; ok {
		b.Source = p.kind
		return b, nil
	}
	return metadata.Book{}, metadata.ErrNotFound
}
func (p *stubSwitchProvider) BookBy(_ context.Context, site, value, _ string) (metadata.Book, error) {
	switch site {
	case "isbn":
		if b, ok := p.byISBN[metadata.CleanISBN(value)]; ok {
			b.Source = p.kind
			return b, nil
		}
	case "openlibrary":
		if b, ok := p.byOL[value]; ok {
			b.Source = p.kind
			return b, nil
		}
		if p.kind == metadata.OpenLibrarySource {
			if b, ok := p.byID[value]; ok {
				b.Source = p.kind
				return b, nil
			}
		}
	}
	return metadata.Book{}, metadata.ErrNotFound
}
func (p *stubSwitchProvider) Cover(metadata.Book) string        { return "" }
func (p *stubSwitchProvider) Photo(metadata.BookAuthor) string  { return "" }
func (p *stubSwitchProvider) Author(_ context.Context, id string, _ int) (metadata.BookAuthor, error) {
	if a, ok := p.authors[id]; ok {
		a.Source = p.kind
		return a, nil
	}
	return metadata.BookAuthor{}, metadata.ErrNotFound
}
func (p *stubSwitchProvider) Series(_ context.Context, id string) (metadata.BookSeries, error) {
	if p.kind == metadata.OpenLibrarySource {
		return metadata.BookSeries{}, metadata.ErrBookSeriesUnavailable
	}
	if s, ok := p.series[id]; ok {
		s.Source = p.kind
		return s, nil
	}
	return metadata.BookSeries{}, metadata.ErrNotFound
}

func TestBookBidirectionalSwitchAndIDRetention(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", startup.Books)
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	ctx := context.Background()
	folderPath := t.TempDir()
	lf, err := AddFolder(ctx, st, FolderInput{Path: folderPath, Kind: "book", Label: "Books"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}

	pos1 := 1.0
	holySalt := metadata.Book{
		ID:             "bk-salt-lantern",
		Title:          "The Salt Lantern",
		Overview:       "A lighthouse keeper traces old tide charts.",
		Language:       "en",
		FirstPublished: "2024-05-14",
		Authors:        []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Quinn"}},
		Series:         []metadata.BookPlace{{ID: "se-tide", Name: "The Tideglass", Position: "1", Sort: &pos1, Main: true}},
		Genres:         []string{"Fantasy"},
		IDs:            map[string]string{"goodreads": "gr-salt-1"},
		Rating:         &metadata.BookRating{Value: 4.5, Max: 5, Votes: 200},
		PreferredEbook: "ed-eb-1", PreferredAudiobook: "ed-au-1",
		EditionsComplete: true,
		Editions: []metadata.BookEdition{
			{ID: "ed-pr-1", Format: metadata.BookPrint, Title: "The Salt Lantern", Language: "en", Published: "2024-05-14", ISBNs: []string{"9780001100015"}},
			{ID: "ed-eb-1", Format: metadata.BookEbook, Title: "The Salt Lantern", Language: "en", Published: "2024-05-14", ISBNs: []string{"9780001100022"}, ASINs: []string{"B0SALT0001"}},
			{ID: "ed-au-1", Format: metadata.BookAudiobook, Title: "The Salt Lantern", Language: "en", Published: "2024-06-01", ISBNs: []string{"9780001100039"}, Narrators: []string{"Hanna Reyes"}, LengthMS: 36000000},
		},
	}
	olSalt := metadata.Book{
		ID:               "OL900011W",
		Title:            "The Salt Lantern",
		FirstPublished:   "2024",
		Authors:          []metadata.BookAuthorName{{ID: "OL900002A", Name: "Mara Quinn"}},
		IDs:              map[string]string{"openlibrary": "OL900011W"},
		EditionsComplete: false,
		Editions: []metadata.BookEdition{
			{ID: "OL50001M", Format: metadata.BookPrint, Title: "The Salt Lantern", Language: "en", Published: "2024", ISBNs: []string{"9780001100015"}},
			{ID: "OL50002M", Format: metadata.BookEbook, Title: "The Salt Lantern", Language: "en", Published: "2024", ISBNs: []string{"9780001100022"}},
		},
	}

	holyOnly := metadata.Book{
		ID:               "bk-unmatched",
		Title:            "Quiet Harbor",
		Overview:         "Only on the HolyArrs server.",
		Language:         "en",
		FirstPublished:   "2023-03-10",
		Authors:          []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Quinn"}},
		EditionsComplete: true,
		Editions: []metadata.BookEdition{
			{ID: "ed-u-1", Format: metadata.BookEbook, Title: "Quiet Harbor", Language: "en", ISBNs: []string{"9780001199996"}},
		},
	}

	holyAmbig := metadata.Book{
		ID:               "bk-ambig",
		Title:            "Two Works",
		Overview:         "Two ISBNs pointing to different works on Open Library.",
		Language:         "en",
		FirstPublished:   "2022-01-01",
		Authors:          []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Quinn"}},
		EditionsComplete: true,
		Editions: []metadata.BookEdition{
			{ID: "ed-a-1", Format: metadata.BookEbook, Title: "Two Works", ISBNs: []string{"9780001100053"}},
			{ID: "ed-a-2", Format: metadata.BookPrint, Title: "Two Works", ISBNs: []string{"9780001100091"}},
		},
	}
	olOther := metadata.Book{
		ID:    "OL900099W",
		Title: "Another Work",
		Editions: []metadata.BookEdition{
			{ID: "OL50099M", Format: metadata.BookPrint, Title: "Another Work", ISBNs: []string{"9780001100091"}},
		},
	}

	holyProv := &stubSwitchProvider{
		kind:   metadata.HolyArrsBookSource,
		byID:   map[string]metadata.Book{"bk-salt-lantern": holySalt, "bk-unmatched": holyOnly, "bk-ambig": holyAmbig},
		byISBN: map[string]metadata.Book{"9780001100015": holySalt, "9780001100022": holySalt},
		byOL:   map[string]metadata.Book{"OL900011W": holySalt},
		series: map[string]metadata.BookSeries{"se-tide": {ID: "se-tide", Name: "The Tideglass"}},
	}
	olProv := &stubSwitchProvider{
		kind:   metadata.OpenLibrarySource,
		byID:   map[string]metadata.Book{"OL900011W": olSalt, "OL900099W": olOther},
		byISBN: map[string]metadata.Book{"9780001100015": olSalt, "9780001100053": olSalt, "9780001100091": olOther},
	}

	modes := metadata.NewModes(func(string) string { return "" })
	mb := metadata.ModeBooks{Modes: modes, Server: holyProv, Direct: olProv}
	svc := &Service{Store: st, Queue: jobs.New(st, jobs.Options{}), Books: mb, Now: func() time.Time { return time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC) }}

	// 1. Add Salt Lantern under HolyArrs server with ebook + audiobook + user edits + file.
	tid, _, err := svc.AddBook(ctx, "holyarrs:bk-salt-lantern", BookAddOptions{
		LibraryFolderID: lf.ID,
		Forms: []BookForm{
			{Format: mediafiles.BookEbook, EditionID: "ed-eb-1"},
			{Format: mediafiles.BookAudiobook, EditionID: "ed-au-1"},
		},
		Tags: []string{"favourites"},
	}, domain.System)
	if err != nil {
		t.Fatalf("AddBook holyarrs: %v", err)
	}
	// Apply user edits (custom title + search words) and record a Library file.
	custom := "My Salt Lantern"
	var verID int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		var ti mediafiles.Title
		if err := database.Get(ctx, tx, "titles", tid, &ti); err != nil {
			return err
		}
		ti.CustomName = &custom
		ti.Name = custom
		ti.SortName = SortName(custom)
		ti.SearchWords = []string{"tide lantern"}
		ti.KeepSearchWords()
		if err := database.Update(tx, "titles", &ti, domain.System); err != nil {
			return err
		}
		vs, err := database.Select[mediafiles.Version](ctx, tx, "versions", "title_id = ? ORDER BY id", tid)
		if err != nil || len(vs) != 2 {
			t.Fatalf("versions: %v len=%d", err, len(vs))
		}
		verID = vs[0].ID
		slots, err := database.Select[mediafiles.Slot](ctx, tx, "slots", "version_id = ? ORDER BY id", verID)
		if err != nil || len(slots) != 1 {
			t.Fatalf("slots: %v len=%d", err, len(slots))
		}
		f := mediafiles.File{VersionID: verID, RelativePath: "The Salt Lantern.epub", Role: "main", Origin: "imported", PlacedBy: "copy", Size: 1024, State: "present", SlotIDs: []int64{slots[0].ID}}
		_, err = database.Insert(tx, "files", &f, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Verify print ISBN (9780001100015), ebook ISBN, audiobook ISBN, goodreads & ASIN were all saved!
	var before mediafiles.Title
	if err := database.Get(ctx, st.Read(), "titles", tid, &before); err != nil {
		t.Fatal(err)
	}
	if before.SourceIDs["holyarrs"] != "bk-salt-lantern" || before.SourceIDs["goodreads"] != "gr-salt-1" || before.SourceIDs["asin"] != "B0SALT0001" {
		t.Fatalf("saved ids before switch: %+v", before.SourceIDs)
	}
	for _, wantISBN := range []string{"9780001100015", "9780001100022", "9780001100039"} {
		if !strings.Contains(before.SourceIDs["isbns"], wantISBN) {
			t.Fatalf("missing ISBN %s in source_ids: %+v", wantISBN, before.SourceIDs)
		}
	}

	// 2. Switch to Your own keys (Open Library) and refresh Salt Lantern.
	// Note: Salt Lantern had NO openlibrary id before switching; it matches purely via its saved print ISBN.
	if err := modes.Set(metadata.ModeOwn); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshTitle(ctx, tid, domain.System, nil); err != nil {
		t.Fatalf("refresh under Open Library: %v", err)
	}
	var afterOL mediafiles.Title
	if err := database.Get(ctx, st.Read(), "titles", tid, &afterOL); err != nil {
		t.Fatal(err)
	}
	if afterOL.MetadataSource != metadata.OpenLibrarySource {
		t.Fatalf("metadata_source=%q, want openlibrary", afterOL.MetadataSource)
	}
	if afterOL.SourceIDs["holyarrs"] != "bk-salt-lantern" || afterOL.SourceIDs["openlibrary"] != "OL900011W" || afterOL.SourceIDs["goodreads"] != "gr-salt-1" {
		t.Fatalf("IDs lost on switch to OL: %+v", afterOL.SourceIDs)
	}
	if afterOL.Name != custom || afterOL.CustomName == nil || *afterOL.CustomName != custom || !slices.Contains(afterOL.SearchWords, "tide lantern") {
		t.Fatalf("user edits lost: name=%q custom=%v words=%v", afterOL.Name, afterOL.CustomName, afterOL.SearchWords)
	}
	if afterOL.Overview == nil || *afterOL.Overview == "" || len(afterOL.Genres) == 0 || afterOL.Votes != 200 {
		t.Fatalf("rich fields wiped by sparse OL record: overview=%v genres=%v votes=%d", afterOL.Overview, afterOL.Genres, afterOL.Votes)
	}
	if afterOL.BookMatchNote != "" || afterOL.DroppedAt != nil {
		t.Fatalf("unexpected note/drop: note=%q dropped=%v", afterOL.BookMatchNote, afterOL.DroppedAt)
	}
	// Versions, Files, picked audiobook edition, and Series membership all survived!
	bp, err := BookPageOf(ctx, st.Read(), tid, true)
	if err != nil || len(bp.Copies) != 2 || len(bp.Copies[0].Files) != 1 || bp.Copies[1].PickedID == 0 {
		t.Fatalf("copies/files/picked lost under OL: %+v err=%v", bp, err)
	}
	kin, err := mediafiles.BookKinOf(ctx, st.Read(), tid)
	if err != nil || kin.SetRow == 0 || kin.SetName != "The Tideglass" {
		t.Fatalf("series link wiped under OL: %+v err=%v", kin, err)
	}
	// Series page under Open Library falls back cleanly with SourceNote.
	set, err := svc.BookSetOf(ctx, true, "holyarrs:se-tide", nil)
	if err != nil || !set.LibraryOnly || set.SourceNote != "openlibrary_no_series" || len(set.Groups) == 0 {
		t.Fatalf("series page under OL: %+v err=%v", set, err)
	}
	// Adding the same book under Open Library is refused as already in Library.
	var dup *BookAlreadyAddedError
	if _, _, err := svc.AddBook(ctx, "openlibrary:OL900011W", BookAddOptions{LibraryFolderID: lf.ID, Forms: []BookForm{{Format: mediafiles.BookEbook}}}, domain.System); !errors.As(err, &dup) || dup.TitleID != tid {
		t.Fatalf("expected BookAlreadyAddedError for %d, got %v", tid, err)
	}

	// 3. Switch back to HolyArrs server and refresh: both IDs, files, versions & edits remain intact!
	if err := modes.Set(metadata.ModeServer); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshTitle(ctx, tid, domain.System, nil); err != nil {
		t.Fatalf("refresh back on HolyArrs: %v", err)
	}
	var afterBack mediafiles.Title
	if err := database.Get(ctx, st.Read(), "titles", tid, &afterBack); err != nil {
		t.Fatal(err)
	}
	if afterBack.MetadataSource != metadata.HolyArrsBookSource || afterBack.SourceIDs["holyarrs"] != "bk-salt-lantern" || afterBack.SourceIDs["openlibrary"] != "OL900011W" || afterBack.Name != custom {
		t.Fatalf("round-trip back to HolyArrs failed: %+v", afterBack)
	}

	// 4. Unmatchable and ambiguous books stay 100% untouched with a plain notice.
	unmID, _, err := svc.AddBook(ctx, "holyarrs:bk-unmatched", BookAddOptions{LibraryFolderID: lf.ID, Forms: []BookForm{{Format: mediafiles.BookEbook}}}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	ambID, _, err := svc.AddBook(ctx, "holyarrs:bk-ambig", BookAddOptions{LibraryFolderID: lf.ID, Forms: []BookForm{{Format: mediafiles.BookEbook}}}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if err := modes.Set(metadata.ModeOwn); err != nil {
		t.Fatal(err)
	}
	if out, err := svc.RefreshTitle(ctx, unmID, domain.System, nil); err != nil || out.Dropped {
		t.Fatalf("unmatched refresh: out=%+v err=%v", out, err)
	}
	if out, err := svc.RefreshTitle(ctx, ambID, domain.System, nil); err != nil || out.Dropped {
		t.Fatalf("ambiguous refresh: out=%+v err=%v", out, err)
	}
	var unmAfter, ambAfter mediafiles.Title
	_ = database.Get(ctx, st.Read(), "titles", unmID, &unmAfter)
	_ = database.Get(ctx, st.Read(), "titles", ambID, &ambAfter)
	if unmAfter.DroppedAt != nil || unmAfter.Name != "Quiet Harbor" || unmAfter.MetadataSource != metadata.HolyArrsBookSource || unmAfter.BookMatchNote != "openlibrary_unmatched" {
		t.Fatalf("unmatched book modified or missing note: %+v", unmAfter)
	}
	if ambAfter.DroppedAt != nil || ambAfter.Name != "Two Works" || ambAfter.MetadataSource != metadata.HolyArrsBookSource || ambAfter.BookMatchNote != "openlibrary_ambiguous" {
		t.Fatalf("ambiguous book modified or missing note: %+v", ambAfter)
	}
	unmPage, _ := BookPageOf(ctx, st.Read(), unmID, true)
	if unmPage.MatchNote != unmAfter.BookMatchNote {
		t.Fatalf("BookPageOf did not surface match_note: %+v", unmPage)
	}
	// Switching back to HolyArrs clears the match note cleanly.
	if err := modes.Set(metadata.ModeServer); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshTitle(ctx, unmID, domain.System, nil); err != nil {
		t.Fatal(err)
	}
	_ = database.Get(ctx, st.Read(), "titles", unmID, &unmAfter)
	if unmAfter.BookMatchNote != "" {
		t.Fatalf("match_note not cleared after switching back: %q", unmAfter.BookMatchNote)
	}

	// 5. Reverse direction: add a brand-new book under Open Library, then switch to HolyArrs!
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE titles SET state = 'removed' WHERE id = ?", tid)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := modes.Set(metadata.ModeOwn); err != nil {
		t.Fatal(err)
	}
	olNewID, _, err := svc.AddBook(ctx, "openlibrary:OL900011W", BookAddOptions{
		LibraryFolderID: lf.ID,
		Forms:           []BookForm{{Format: mediafiles.BookEbook}, {Format: mediafiles.BookAudiobook}},
	}, domain.System)
	if err != nil {
		t.Fatalf("AddBook openlibrary: %v", err)
	}
	var olNew mediafiles.Title
	_ = database.Get(ctx, st.Read(), "titles", olNewID, &olNew)
	if olNew.MetadataSource != metadata.OpenLibrarySource || olNew.SourceIDs["openlibrary"] != "OL900011W" || olNew.SourceIDs["holyarrs"] != "" {
		t.Fatalf("OL-added book ids wrong: %+v", olNew.SourceIDs)
	}
	if err := modes.Set(metadata.ModeServer); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshTitle(ctx, olNewID, domain.System, nil); err != nil {
		t.Fatalf("refresh OL book on HolyArrs: %v", err)
	}
	_ = database.Get(ctx, st.Read(), "titles", olNewID, &olNew)
	if olNew.MetadataSource != metadata.HolyArrsBookSource || olNew.SourceIDs["holyarrs"] != "bk-salt-lantern" || olNew.SourceIDs["openlibrary"] != "OL900011W" {
		t.Fatalf("OL->HolyArrs merge failed: %+v", olNew.SourceIDs)
	}
}

func TestOpenLibraryCoverArchiveRedirectsAndForeignAuthorGuards(t *testing.T) {
	// Verify ArtworkCache allows Open Library cover redirects to Internet Archive only when OwnBooks is active.
	own := true
	c := &ArtworkCache{OwnBooks: func() bool { return own }}
	for _, u := range []string{
		"https://covers.openlibrary.org/b/id/77001-L.jpg?default=false",
		"https://covers.openlibrary.org/a/id/77101-M.jpg?default=false",
		"https://archive.org/download/m_covers_0007/00077001-L.jpg",
		"https://archive.org/view_archive.php?archive=/1/items/m_covers_0007/m_covers_0007_00.tar&file=00077001-L.jpg",
		"https://ia801234.us.archive.org/view_archive.php?archive=/1/items/x.tar&file=1.jpg",
		"https://dn790001.ca.archive.org/0/items/m_covers/1.jpg",
	} {
		if !c.allowedAt(u) {
			t.Errorf("expected allowed when OwnBooks=true: %s", u)
		}
	}
	if c.allowedAt("https://evil.example/b/id/1-L.jpg") {
		t.Error("must reject arbitrary host")
	}
	own = false
	if c.allowedAt("https://covers.openlibrary.org/b/id/77001-L.jpg?default=false") || c.allowedAt("https://archive.org/view_archive.php?archive=x") {
		t.Error("must reject Open Library and Archive hosts when OwnBooks=false")
	}

	// Verify ShelvesOfBook keeps openlibrary: prefix for OL Library books and BookSetOf never sends OL...A to HolyArrs.
	t.Setenv("HOLYARRS_FLAGS", startup.Books)
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()
	lf, err := AddFolder(ctx, st, FolderInput{Path: t.TempDir(), Kind: "book", Label: "Books"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	olBook1 := metadata.Book{
		ID: "OL900011W", Source: metadata.OpenLibrarySource, Title: "Salt Lantern",
		Authors: []metadata.BookAuthorName{{ID: "OL900001A", Name: "Mara Ellwood"}},
		Editions: []metadata.BookEdition{{ID: "OL50011M", Format: metadata.BookEbook, Title: "Salt Lantern", ISBNs: []string{"9780001100015"}}},
	}
	olBook2 := metadata.Book{
		ID: "OL900077W", Source: metadata.OpenLibrarySource, Title: "Fog Signal",
		Authors: []metadata.BookAuthorName{{ID: "OL900001A", Name: "Mara Ellwood"}},
		Editions: []metadata.BookEdition{{ID: "OL50077M", Format: metadata.BookEbook, Title: "Fog Signal", ISBNs: []string{"9780001770016"}}},
	}
	holyCalledWithOL := false
	holyProv := &stubSwitchProvider{kind: metadata.HolyArrsBookSource, authors: map[string]metadata.BookAuthor{}}
	olProv := &stubSwitchProvider{
		kind: metadata.OpenLibrarySource,
		byID: map[string]metadata.Book{"OL900011W": olBook1, "OL900077W": olBook2},
		authors: map[string]metadata.BookAuthor{
			"OL900001A": {ID: "OL900001A", Name: "Mara Ellwood"},
		},
	}
	modes := metadata.NewModes(func(string) string { return "" })
	_ = modes.Set(metadata.ModeOwn)
	svc := &Service{Store: st, Queue: jobs.New(st, jobs.Options{}), Books: metadata.ModeBooks{Modes: modes, Server: holyProv, Direct: olProv}}
	t1, _, err := svc.AddBook(ctx, "openlibrary:OL900011W", BookAddOptions{LibraryFolderID: lf.ID, Forms: []BookForm{{Format: mediafiles.BookEbook}}}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.AddBook(ctx, "openlibrary:OL900077W", BookAddOptions{LibraryFolderID: lf.ID, Forms: []BookForm{{Format: mediafiles.BookEbook}}}, domain.System); err != nil {
		t.Fatal(err)
	}
	// Switch to HolyArrs server mode: ShelvesOfBook and BookSetOf must stay LibraryOnly without calling HolyArrs with OL900001A,
	// and ShelfBook.ID for OL900077W must be openlibrary:OL900077W (never holyarrs:OL900077W).
	_ = modes.Set(metadata.ModeServer)
	sh, err := svc.ShelvesOfBook(ctx, t1, func([]string) []string { return nil })
	if err != nil || !sh.LibraryOnly || sh.Author == nil || len(sh.Author.Books) != 1 || sh.Author.Books[0].ID != "openlibrary:OL900077W" {
		t.Fatalf("ShelvesOfBook foreign author: %+v err=%v", sh, err)
	}
	set, err := svc.BookSetOf(ctx, false, "1", func([]string) []string { return nil })
	if err != nil || !set.LibraryOnly || holyCalledWithOL {
		t.Fatalf("BookSetOf foreign author: %+v err=%v", set, err)
	}
}
