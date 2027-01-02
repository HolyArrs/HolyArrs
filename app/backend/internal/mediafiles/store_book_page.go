package mediafiles

import (
	"context"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// ShownBookEdition is the edition whose facts stand for the Version: the one
// picked for it, else the one the details source shows for its format.
func ShownBookEdition(v Version, editions []BookEdition) (BookEdition, bool) {
	return keptEdition(v, editions)
}

// BookKin is where a book stands among others: its main series and its first
// author, by the details source's ids. Empty when it has none.
type BookKin struct {
	SetRow, AuthorRow       int64
	SetSource, AuthorSource string
	SetName, AuthorName     string
}

// BookKinOf reads the BookKin of a book.
func BookKinOf(ctx context.Context, q database.Lister, titleID int64) (BookKin, error) {
	var k BookKin
	rows, err := q.QueryContext(ctx, `SELECT * FROM (SELECT 1, s.id, coalesce(s.source_id, ''), s.name FROM book_series_titles l JOIN book_series s ON s.id = l.series_id
			WHERE l.title_id = ?1 AND l.is_main = 1 LIMIT 1)
		UNION ALL SELECT * FROM (SELECT 2, a.id, coalesce(a.source_id, ''), a.name FROM book_author_titles l JOIN book_authors a ON a.id = l.author_id
			WHERE l.title_id = ?1 ORDER BY l.position, a.id LIMIT 1)`, titleID)
	if err != nil {
		return k, err
	}
	defer rows.Close()
	for rows.Next() {
		var what int
		var id int64
		var source, name string
		if err := rows.Scan(&what, &id, &source, &name); err != nil {
			return k, err
		}
		source = strings.TrimPrefix(source, BookIDKey+":")
		if what == 1 {
			k.SetRow, k.SetSource, k.SetName = id, source, name
		} else {
			k.AuthorRow, k.AuthorSource, k.AuthorName = id, source, name
		}
	}
	return k, rows.Err()
}

// KinBook is a book in the Library as a shelf shows it.
type KinBook struct {
	TitleID  int64
	Source   string
	ServerID string
	WasIDs   []string // the ids the details source had for it before
	Name     string
	Year     *int
	Artwork  []string
	Position string // in the series asked for
	Order    *float64
	InSet    bool
	ByAuthor bool
	Forms    []KinForm
}

// bookWasIDs are the ids the details source had for a book before it merged them.
func bookWasIDs(t Title) []string {
	return strings.FieldsFunc(t.SourceIDs[BookWasKey], func(r rune) bool { return r == ',' })
}

// KinForm is a form of a KinBook: here, or still kept up to date.
type KinForm struct {
	Format string `json:"format"`
	Here   bool   `json:"here"`
}

// kinOf are the books of ?1, a series, and of ?2, an author.
const kinOf = `(SELECT title_id FROM book_series_titles WHERE series_id = ?1 UNION SELECT title_id FROM book_author_titles WHERE author_id = ?2)`

// KinBooks lists the books in the Library that are in the series or by the
// author of k, with their forms, by their place in the series and then newest
// first.
func KinBooks(ctx context.Context, q database.Lister, k BookKin) ([]KinBook, error) {
	titles, err := database.Select[Title](ctx, q, "titles", "kind = 'book' AND state != 'removed' AND id IN "+kinOf+" ORDER BY year IS NULL, year DESC, sort_name, id", k.SetRow, k.AuthorRow)
	if err != nil {
		return nil, err
	}
	out := make([]KinBook, len(titles))
	at := map[int64]*KinBook{}
	for i, t := range titles {
		src, sid := TitleBookRef(t)
		was := bookWasIDs(t)
		if ol := t.SourceIDs[BookOpenLibraryKey]; ol != "" && ol != sid {
			was = append(was, ol)
		}
		if h := t.SourceIDs[BookIDKey]; h != "" && h != sid {
			was = append(was, h)
		}
		out[i] = KinBook{TitleID: t.ID, Source: src, ServerID: sid, WasIDs: was, Name: t.Name, Year: t.Year, Artwork: t.Artwork, Forms: []KinForm{}}
		at[t.ID] = &out[i]
	}
	rows, err := q.QueryContext(ctx, `SELECT title_id, 1, position, sort_position FROM book_series_titles WHERE series_id = ?1
		UNION ALL SELECT title_id, 2, '', NULL FROM book_author_titles WHERE author_id = ?2`, k.SetRow, k.AuthorRow)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var what int
		var position string
		var order *float64
		if err := rows.Scan(&id, &what, &position, &order); err != nil {
			return nil, err
		}
		b := at[id]
		switch {
		case b == nil: // deleted from the Library
		case what == 1:
			b.InSet, b.Position, b.Order = true, position, order
		default:
			b.ByAuthor = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	forms, err := q.QueryContext(ctx, `SELECT v.title_id, v.book_format, max(coalesce(f.state = 'present', 0)), max(v.keep_up_to_date AND t.keep_up_to_date)
		FROM versions v JOIN titles t ON t.id = v.title_id LEFT JOIN slots s ON s.version_id = v.id LEFT JOIN files f ON f.id = s.file_id
		WHERE v.book_format != '' AND v.title_id IN `+kinOf+` GROUP BY v.title_id, v.book_format ORDER BY v.title_id, v.book_format DESC`, k.SetRow, k.AuthorRow)
	if err != nil {
		return nil, err
	}
	defer forms.Close()
	for forms.Next() {
		var id int64
		var f KinForm
		var keep bool
		if err := forms.Scan(&id, &f.Format, &f.Here, &keep); err != nil {
			return nil, err
		}
		if b := at[id]; b != nil && (f.Here || keep) {
			b.Forms = append(b.Forms, f)
		}
	}
	return out, forms.Err()
}
