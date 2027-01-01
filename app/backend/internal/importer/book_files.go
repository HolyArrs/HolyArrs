package importer

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books"
)

// What the files of a folder say about the books in it; package books
// documents each field.
type (
	BookFolder  = books.Folder
	BookFiles   = books.Book
	BookForm    = books.Form
	BookPart    = books.Part
	BookHints   = books.Hints
	BookRefusal = books.Refusal
)

// ReadBookFolder reads the ebooks and audiobooks in a folder, or one file, and
// sorts them into books. It changes nothing. Links count as the files they
// point to only when the person turned that on.
func ReadBookFolder(ctx context.Context, dir string) (BookFolder, error) {
	return books.ReadFolder(ctx, dir, LinkedFile)
}

// ReadBookCover reads the cover inside a book file; nil when there is none.
// Links count as in ReadBookFolder.
func ReadBookCover(path string) ([]byte, error) {
	data, _, err := books.ReadCover(path, LinkedFile)
	return data, err
}
