package metadata

import (
	"context"
	"strconv"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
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
