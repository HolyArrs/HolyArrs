package library

import (
	"cmp"
	"context"
	"errors"
	"path"
	"slices"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// BookPage is what a book's page shows besides the title: each copy with its
// files, and the editions there are to pick from.
type BookPage struct {
	Copies   []BookPageCopy    `json:"copies"`
	Editions []BookPageEdition `json:"editions"`
	// MatchNote is set when switching metadata sources could not match this
	// saved book with certainty; every saved detail and file was left intact.
	MatchNote string `json:"match_note,omitempty"`
}

// BookPageCopy is one Version of the book.
type BookPageCopy struct {
	VersionID int64  `json:"version_id"`
	Format    string `json:"format"`
	// PickedID is the edition picked for this copy, left out for any; ShownID is
	// the one whose narrators and length stand for it.
	PickedID int64 `json:"picked_id,omitempty"`
	ShownID  int64 `json:"shown_id,omitempty"`
	// OutAt is the day this copy comes out, when it is known.
	OutAt        *time.Time     `json:"out_at,omitempty"`
	OutPrecision string         `json:"out_precision,omitempty"` // day, month or year
	Files        []BookPageFile `json:"files"`                   // the parts of an audiobook in order
	// Doubts are what is unsure about the parts: one that is not there, or their
	// order. The detail is left out for who may not see where files are.
	Doubts []mediafiles.BookDoubt `json:"doubts,omitempty"`
}

// BookPageFile is a file of a copy. Name is left out for who may not see where
// files are.
type BookPageFile struct {
	ID       int64  `json:"id"`
	Name     string `json:"name,omitempty"`
	Type     string `json:"type"` // such as epub or mp3
	Part     int    `json:"part,omitempty"`
	LengthMS int64  `json:"length_ms,omitempty"`
	Size     int64  `json:"size"`
	State    string `json:"state"` // present or missing
}

// BookPageEdition is an edition of the book; for an audiobook, a narration.
type BookPageEdition struct {
	ID        int64      `json:"id"`
	Format    string     `json:"format"`
	Name      string     `json:"name"`
	Language  string     `json:"language,omitempty"`
	OutAt     *time.Time `json:"out_at,omitempty"`
	Precision string     `json:"out_precision,omitempty"` // day, month or year
	Narrators []string   `json:"narrators"`
	LengthMS  int        `json:"length_ms,omitempty"`
	// Abridged is left out when it is not stated.
	Abridged *bool `json:"abridged,omitempty"`
	// Production is how an audiobook was made, such as full_cast.
	Production string   `json:"production,omitempty"`
	ISBNs      []string `json:"isbns"`
	// Dropped: the details source no longer lists it.
	Dropped bool `json:"dropped,omitempty"`
}

// BookPageOf reads the BookPage of a book, with file names when names is true.
func BookPageOf(ctx context.Context, q database.Lister, titleID int64, names bool) (BookPage, error) {
	out := BookPage{Copies: []BookPageCopy{}, Editions: []BookPageEdition{}}
	if ts, err := database.Select[mediafiles.Title](ctx, q, "titles", "id = ? LIMIT 1", titleID); err == nil && len(ts) > 0 {
		out.MatchNote = ts[0].BookMatchNote
	}
	versions, err := database.Select[mediafiles.Version](ctx, q, "versions", "title_id = ? ORDER BY is_main DESC, id", titleID)
	if err != nil {
		return out, err
	}
	editions, err := mediafiles.BookEditions(ctx, q, titleID)
	if err != nil {
		return out, err
	}
	items, err := database.Select[mediafiles.Item](ctx, q, "items", "title_id = ? AND kind = 'book' LIMIT 1", titleID)
	if err != nil {
		return out, err
	}
	var first *time.Time
	if len(items) > 0 {
		first = items[0].AirDate
	}
	for _, e := range editions {
		row := BookPageEdition{ID: e.ID, Format: e.Format, Name: e.Name, Language: e.Language, OutAt: e.ReleaseDate, Narrators: append([]string{}, e.Narrators...),
			Abridged: e.Abridged, Production: e.Production, ISBNs: append([]string{}, e.ISBNs...), Dropped: e.DroppedAt != nil}
		if e.ReleaseDatePrecision != nil {
			row.Precision = *e.ReleaseDatePrecision
		}
		if e.LengthMS != nil {
			row.LengthMS = *e.LengthMS
		}
		out.Editions = append(out.Editions, row)
	}
	for _, v := range versions {
		c := BookPageCopy{VersionID: v.ID, Format: v.BookFormat, Files: []BookPageFile{}}
		c.OutAt, c.OutPrecision = mediafiles.BookOutDay(v, editions, first)
		if v.BookEditionID != nil {
			c.PickedID = *v.BookEditionID
		}
		if e, ok := mediafiles.ShownBookEdition(v, editions); ok {
			c.ShownID = e.ID
		}
		files, err := mediafiles.BookFilesOf(ctx, q, v.ID)
		if err != nil {
			return out, err
		}
		for _, f := range files.Files {
			row := BookPageFile{ID: f.ID, Type: f.BookType(), Part: f.BookPart(), LengthMS: f.BookLength(), Size: f.Size, State: f.State}
			if names {
				row.Name = path.Base(f.RelativePath)
			}
			c.Files = append(c.Files, row)
			// They stay with the file that was the first when it was read.
			for _, d := range f.PartDoubts() {
				if !names {
					d.Detail = ""
				}
				if !slices.Contains(c.Doubts, d) {
					c.Doubts = append(c.Doubts, d)
				}
			}
		}
		out.Copies = append(out.Copies, c)
	}
	return out, nil
}

// shelfBooks is the most books on one shelf.
const shelfBooks = 30

// BookShelf is a row of other books on a book's page.
type BookShelf struct {
	Name  string      `json:"name"`
	Books []ShelfBook `json:"books"`
}

// ShelfBook is a book on a shelf. TitleID and Forms are of one in the Library.
type ShelfBook struct {
	ID       string               `json:"id"` // holyarrs:<id>
	Name     string               `json:"name"`
	Year     int                  `json:"year,omitempty"`
	Position string               `json:"position,omitempty"`
	Poster   string               `json:"poster,omitempty"`
	TitleID  int64                `json:"title_id,omitempty"`
	Forms    []mediafiles.KinForm `json:"forms"`
	Adult    bool                 `json:"-"`
}

// BookShelves are the other books of a book's series and of its first author.
type BookShelves struct {
	Set    *BookShelf `json:"series,omitempty"`
	Author *BookShelf `json:"author,omitempty"`
	// LibraryOnly: the metadata source did not answer (or lacks series lists),
	// so a shelf holds only what the Library has.
	LibraryOnly bool `json:"library_only,omitempty"`
	// SourceNote names why a shelf is partial (for example openlibrary_no_series).
	SourceNote string `json:"source_note,omitempty"`
}

// ShelvesOfBook reads the BookShelves of a book: what the metadata server
// knows, with what of it is in the Library. art is a stored picture's link.
func (s *Service) ShelvesOfBook(ctx context.Context, titleID int64, art func([]string) []string) (BookShelves, error) {
	var out BookShelves
	db := s.Store.Read()
	kin, err := mediafiles.BookKinOf(ctx, db, titleID)
	if err != nil {
		return out, err
	}
	have, err := mediafiles.KinBooks(ctx, db, kin)
	if err != nil {
		return out, err
	}
	p, err := s.books()
	if err != nil {
		return out, err
	}
	byID := map[string]mediafiles.KinBook{}
	seen := map[int64]bool{titleID: true}
	for _, b := range have {
		// The server can still list a book it merged under its old id.
		for _, id := range append(b.WasIDs, b.ServerID) {
			byID[id] = b
		}
	}
	shown := map[string]bool{} // by the server's ids
	fromLibrary := func(b mediafiles.KinBook) ShelfBook {
		row := ShelfBook{ID: mediafiles.BookQualifiedID(b.Source, b.ServerID), Name: b.Name, Position: b.Position, TitleID: b.TitleID, Forms: b.Forms}
		if b.Year != nil {
			row.Year = *b.Year
		}
		if links := art(b.Artwork); len(links) > 0 {
			row.Poster = links[0]
		}
		return row
	}
	// shelf puts the server's books in its order, then what only the Library has.
	shelf := func(name string, rows []metadata.BookRow, at func(metadata.BookRow) string, mine []mediafiles.KinBook) *BookShelf {
		out := &BookShelf{Name: name, Books: []ShelfBook{}}
		for _, r := range rows {
			b, inLibrary := byID[r.ID]
			if shown[r.ID] || inLibrary && seen[b.TitleID] || r.Adult && !inLibrary {
				continue
			}
			shown[r.ID] = true
			row := ShelfBook{ID: mediafiles.BookQualifiedID(r.Source, r.ID), Name: r.Title, Forms: []mediafiles.KinForm{}, Adult: r.Adult}
			if d := musicDate(r.FirstPublished); d != nil {
				row.Year = d.Year()
			}
			if inLibrary {
				seen[b.TitleID] = true
				row = fromLibrary(b)
				row.Adult = r.Adult
			}
			row.Position = at(r)
			if row.Poster == "" {
				row.Poster = coverLink(p.Cover(metadata.Book{ID: r.ID, Source: r.Source, Cover: r.Cover}))
			}
			out.Books = append(out.Books, row)
		}
		for _, b := range mine {
			if !seen[b.TitleID] {
				seen[b.TitleID] = true
				out.Books = append(out.Books, fromLibrary(b))
			}
		}
		if len(out.Books) == 0 {
			return nil
		}
		out.Books = out.Books[:min(len(out.Books), shelfBooks)]
		return out
	}
	active := activeBookSource(p)
	if kin.SetRow != 0 {
		var rows []metadata.BookRow
		if kin.SetSource != "" {
			setSite, rawSetID := mediafiles.SplitBookRef(kin.SetSource)
			if active == metadata.OpenLibrarySource {
				out.LibraryOnly = true
				out.SourceNote = "openlibrary_no_series"
			} else if setSite != active {
				out.LibraryOnly = true
			} else {
				set, err := p.Series(ctx, rawSetID)
				if errors.Is(err, metadata.ErrBookSeriesUnavailable) {
					out.LibraryOnly = true
					out.SourceNote = "openlibrary_no_series"
				} else {
					out.LibraryOnly = out.LibraryOnly || err != nil
				}
				rows = set.Books
			}
		}
		mine := slices.DeleteFunc(slices.Clone(have), func(b mediafiles.KinBook) bool { return !b.InSet })
		slices.SortStableFunc(mine, func(a, b mediafiles.KinBook) int { return cmp.Compare(orderOf(a), orderOf(b)) })
		out.Set = shelf(kin.SetName, rows, func(r metadata.BookRow) string {
			_, rawSetID := mediafiles.SplitBookRef(kin.SetSource)
			for _, p := range r.Series {
				if p.ID == rawSetID {
					return p.Position
				}
			}
			return ""
		}, mine)
	}
	if kin.AuthorRow != 0 {
		var rows []metadata.BookRow
		if kin.AuthorSource != "" {
			authorSite, rawAuthorID := mediafiles.SplitBookRef(kin.AuthorSource)
			if authorSite != active {
				out.LibraryOnly = true
			} else {
				author, err := p.Author(ctx, rawAuthorID, 1)
				out.LibraryOnly = out.LibraryOnly || err != nil
				rows = author.Books
			}
		}
		mine := slices.DeleteFunc(slices.Clone(have), func(b mediafiles.KinBook) bool { return !b.ByAuthor })
		out.Author = shelf(kin.AuthorName, rows, func(metadata.BookRow) string { return "" }, mine)
	}
	return out, nil
}

// orderOf sorts a book in its series; one without a number comes last.
func orderOf(b mediafiles.KinBook) float64 {
	if b.Order == nil {
		return 1e9
	}
	return *b.Order
}
