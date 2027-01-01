package mediafiles

import (
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// BookEdition is one published edition of a book in one format. For an
// audiobook that is one narration.
type BookEdition struct {
	database.Meta
	TitleID int64  `db:"title_id"`
	Format  string `db:"format"` // ebook, audiobook
	// SourceID is the metadata source's name and its own id; nil when only
	// the files are known. BookAuthor and BookSeries have the same.
	SourceID    *string    `db:"source_id"`
	Name        string     `db:"name"`
	Language    string     `db:"language"`
	ReleaseDate *time.Time `db:"release_date"`
	// ReleaseDatePrecision: day, month or year (nil when unknown).
	ReleaseDatePrecision *string  `db:"release_date_precision"`
	ISBNs                []string `db:"isbns,json"`
	ASINs                []string `db:"asins,json"`
	Narrators            []string `db:"narrators,json"`
	// Abridged is nil when it is not stated, which does not mean unabridged.
	Abridged *bool `db:"abridged"`
	// Production is how an audiobook was made, such as full_cast; empty when
	// it is not stated.
	Production string     `db:"production"`
	LengthMS   *int       `db:"length_ms"`
	DroppedAt  *time.Time `db:"dropped_at"` // the details source no longer lists the edition
	// Preferred marks the edition the details source shows for its format.
	Preferred bool `db:"preferred"`
}

// BookAuthor is a writer of books in the Library.
type BookAuthor struct {
	database.Meta
	SourceID *string `db:"source_id"`
	Name     string  `db:"name"`
	SortName string  `db:"sort_name"`
}

// BookAuthorTitle links an author to a book.
type BookAuthorTitle struct {
	AuthorID int64 `db:"author_id"`
	TitleID  int64 `db:"title_id"`
	Position int   `db:"position"` // the order of the names on the cover
}

// BookSeries is a named series of books.
type BookSeries struct {
	database.Meta
	SourceID *string `db:"source_id"`
	Name     string  `db:"name"`
}

// BookSeriesTitle is a book's place in a series.
type BookSeriesTitle struct {
	SeriesID     int64    `db:"series_id"`
	TitleID      int64    `db:"title_id"`
	Position     string   `db:"position"` // as written: 1.5, 1-3
	SortPosition *float64 `db:"sort_position"`
	IsMain       bool     `db:"is_main"` // the one series used in names
}
