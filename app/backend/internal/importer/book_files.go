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
	BookExtra   = books.Extra
	BookFile    = books.File
	BookRefused = books.RefusedFile

	BookDoubt     = books.Doubt
	BookDoubtKind = books.DoubtKind

	BookHint       = books.Hint
	BookSeriesHint = books.SeriesHint
	BookFit        = books.Fit
)

// The values of the fields above that the Library decides by.
const (
	BookEPUB = books.EPUB
	BookAZW3 = books.AZW3
	BookMOBI = books.MOBI
	BookPDF  = books.PDF

	BookOrderDiffers    = books.OrderDiffers
	BookOrderUnsure     = books.OrderUnsure
	BookPartMissing     = books.PartMissing
	BookPartRefused     = books.PartRefused
	BookSeveral         = books.SeveralBooks
	BookTitlesDiffer    = books.TitlesDiffer
	BookNarratorsDiffer = books.NarratorsDiffer
	BookAlbumsDiffer    = books.AlbumsDiffer

	BookPastLimit = books.PastLimit
	BookDamaged   = books.Damaged
	BookExtraPDF  = books.ExtraPDF
	BookExtraCue  = books.ExtraCue

	BookFromTag    = books.FromTag
	BookFromFolder = books.FromFolderName

	BookNoFit     = books.NoFit
	BookPieceFits = books.PieceFits
	BookFits      = books.Fits
)

// Names compared as those of books and the people of books are.
var (
	FitBookTitle   = books.FitTitle
	ShortBookTitle = books.ShortTitle
	SameBookName   = books.SameName
	SameBookPerson = books.SamePerson
	BookNameParts  = books.NameParts
	LeadBookPlace  = books.LeadPlace
	BookVolumes    = books.Volumes
	NaturalOrder   = books.NaturalOrder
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

// ReadLooseBooks is ReadBookFolder for the files directly in dir only.
func ReadLooseBooks(ctx context.Context, dir string) (BookFolder, error) {
	return books.ReadLoose(ctx, dir, LinkedFile)
}

// ReadBookFile reads what one ebook or audio file says of itself.
func ReadBookFile(path string) (BookFile, error) { return books.ReadFile(path) }

// IsBookFile says a file name can be that of an ebook or audiobook.
func IsBookFile(name string) bool { return books.IsBook(name) }
