package metadata

import (
	"context"
	"strconv"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
)

// booksFresh is how long a kept book, author or series is used before it is
// asked for again behind the answer.
const booksFresh = 24 * time.Hour

// Books reads books, authors and series through the metadata server and keeps
// each answer on disk, so one seen before opens at once and still opens while
// the server is down. Searches are asked each time: they hold the person's
// words. Reads with NoCache ask the server and answer what it says.
type Books struct {
	Service *Service
	Store   *database.Store
}

// Search finds books by words, ISBN or ASIN.
func (b Books) Search(ctx context.Context, q BookQuery) (BookPage, error) {
	return b.Service.SearchBooks(ctx, q)
}

// SearchAuthors finds authors by name.
func (b Books) SearchAuthors(ctx context.Context, name string) ([]BookAuthorRow, error) {
	return b.Service.SearchBookAuthors(ctx, name)
}

// Book reads one book by id, in the asker's language.
func (b Books) Book(ctx context.Context, id, lang string) (Book, error) {
	return keptBooks(ctx, b.Store, bookKey(id, lang), func(ctx context.Context) (Book, error) { return b.Service.Book(ctx, id, lang) })
}

// BookBy reads one book by an ISBN, an ASIN or another site's id
// (BookBySites). The answer is kept as the book's own.
func (b Books) BookBy(ctx context.Context, site, value, lang string) (Book, error) {
	out, err := b.Service.BookBy(ctx, site, value, lang)
	if err == nil {
		KeepOnDisk(ctx, b.Store, bookKey(out.ID, lang), out)
	}
	return out, err
}

// Cover is the address of the book's own cover for the artwork cache, "" when
// it has none.
func (b Books) Cover(book Book) string {
	return b.Service.BookPicture(BookCoverPicture, book.ID, book.Cover, 500)
}

// Photo is the address of the author's picture for the artwork cache, "" when
// there is none.
func (b Books) Photo(a BookAuthor) string {
	return b.Service.BookPicture(AuthorPicture, a.ID, a.Photo, 500)
}

// Author reads one author with one page of the books, from page 1.
func (b Books) Author(ctx context.Context, id string, page int) (BookAuthor, error) {
	key := "book_author|" + id + "|" + strconv.Itoa(max(page, 1))
	return keptBooks(ctx, b.Store, key, func(ctx context.Context) (BookAuthor, error) { return b.Service.BookAuthor(ctx, id, page) })
}

// Series reads one series with its books in order.
func (b Books) Series(ctx context.Context, id string) (BookSeries, error) {
	return keptBooks(ctx, b.Store, "book_series|"+id, func(ctx context.Context) (BookSeries, error) { return b.Service.BookSeries(ctx, id) })
}

func bookKey(id, lang string) string { return "book|" + id + "|" + bookLanguageCode(lang) }

// BookProvider is a source of book details: Books (the metadata server) or
// OpenLibrary (direct, Your own keys).
type BookProvider interface {
	Search(ctx context.Context, q BookQuery) (BookPage, error)
	SearchAuthors(ctx context.Context, name string) ([]BookAuthorRow, error)
	Book(ctx context.Context, id, lang string) (Book, error)
	BookBy(ctx context.Context, site, value, lang string) (Book, error)
	Cover(book Book) string
	Photo(a BookAuthor) string
	Author(ctx context.Context, id string, page int) (BookAuthor, error)
	Series(ctx context.Context, id string) (BookSeries, error)
	SourceKind() string
}

// SourceKind names the provider behind Books.
func (Books) SourceKind() string { return HolyArrsBookSource }

// ModeBooks picks the metadata server or Open Library according to the
// metadata mode: HolyArrs server in full mode (and in Your own keys when the
// books extra is ticked), Open Library in Your own keys otherwise, and
// ErrSourceOff when lookups are off.
type ModeBooks struct {
	Modes  *Modes
	Server BookProvider
	Direct BookProvider
}

func (m ModeBooks) pick() (BookProvider, error) {
	if !startup.FeatureOn(startup.Books) {
		return nil, ErrSourceOff
	}
	switch m.Modes.Current() {
	case ModeServer:
		if m.Server != nil {
			return m.Server, nil
		}
	case ModeOwn:
		if m.Modes.ExtraOn(BooksExtra) {
			if m.Server != nil {
				return m.Server, nil
			}
			return nil, ErrSourceOff
		}
		if m.Direct != nil {
			return m.Direct, nil
		}
	}
	return nil, ErrSourceOff
}

// SourceKind names the currently active book metadata source, or "" when off.
func (m ModeBooks) SourceKind() string {
	p, err := m.pick()
	if err != nil {
		return ""
	}
	return p.SourceKind()
}

// Search finds books with the source the mode picks.
func (m ModeBooks) Search(ctx context.Context, q BookQuery) (BookPage, error) {
	p, err := m.pick()
	if err != nil {
		return BookPage{}, err
	}
	return p.Search(ctx, q)
}

// SearchAuthors finds authors with the source the mode picks.
func (m ModeBooks) SearchAuthors(ctx context.Context, name string) ([]BookAuthorRow, error) {
	p, err := m.pick()
	if err != nil {
		return nil, err
	}
	return p.SearchAuthors(ctx, name)
}

// Book reads one book by id with the source the mode picks.
func (m ModeBooks) Book(ctx context.Context, id, lang string) (Book, error) {
	p, err := m.pick()
	if err != nil {
		return Book{}, err
	}
	return p.Book(ctx, id, lang)
}

// BookBy reads one book by ISBN, ASIN or another site's id with the active source.
func (m ModeBooks) BookBy(ctx context.Context, site, value, lang string) (Book, error) {
	p, err := m.pick()
	if err != nil {
		return Book{}, err
	}
	return p.BookBy(ctx, site, value, lang)
}

// Cover builds the cover address using the source that produced book (or the active source).
func (m ModeBooks) Cover(book Book) string {
	if book.Source == OpenLibrarySource || (book.Source == "" && IsOpenLibraryWorkID(book.ID)) {
		if m.Direct != nil {
			return m.Direct.Cover(book)
		}
		return ""
	}
	if m.Server != nil {
		return m.Server.Cover(book)
	}
	return ""
}

// Photo builds the author photo address using the source that produced a.
func (m ModeBooks) Photo(a BookAuthor) string {
	if a.Source == OpenLibrarySource || (a.Source == "" && IsOpenLibraryAuthorID(a.ID)) {
		if m.Direct != nil {
			return m.Direct.Photo(a)
		}
		return ""
	}
	if m.Server != nil {
		return m.Server.Photo(a)
	}
	return ""
}

// Author reads one author with the source the mode picks.
func (m ModeBooks) Author(ctx context.Context, id string, page int) (BookAuthor, error) {
	p, err := m.pick()
	if err != nil {
		return BookAuthor{}, err
	}
	return p.Author(ctx, id, page)
}

// Series reads one series with the source the mode picks.
func (m ModeBooks) Series(ctx context.Context, id string) (BookSeries, error) {
	p, err := m.pick()
	if err != nil {
		return BookSeries{}, err
	}
	return p.Series(ctx, id)
}

// keptBooks answers from disk, refreshing an old answer behind it, and asks
// when nothing is kept. Only whole answers are kept.
func keptBooks[T any](ctx context.Context, store *database.Store, key string, ask func(context.Context) (T, error)) (T, error) {
	if k, ok := LoadKept[T](ctx, store, key); ok && !Fresh(ctx) {
		if time.Since(k.At) >= booksFresh {
			RefreshOnce(key, func(ctx context.Context) {
				if v, err := ask(ctx); err == nil {
					KeepOnDisk(ctx, store, key, v)
				}
			})
		}
		return k.V, nil
	}
	v, err := ask(ctx)
	if err == nil {
		KeepOnDisk(ctx, store, key, v)
	}
	return v, err
}
