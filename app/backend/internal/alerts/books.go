package alerts

import (
	"context"
	"database/sql"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Book names the book a message is about, with its author and copy form.
type Book struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Year   *int   `json:"year,omitempty"`
	Author string `json:"author,omitempty"`
	Format string `json:"format,omitempty"` // "ebook" or "audiobook"
}

// bookOf fills a Book for a Library Event from its Title, authors and copy form.
func bookOf(ctx context.Context, db *sql.DB, id int64, name string, year *int, e domain.Event) *Book {
	b := &Book{ID: id, Name: name, Year: year}
	if authors := mediafiles.BookAuthorsByTitle(ctx, db, []int64{id}); len(authors[id]) > 0 {
		b.Author = strings.Join(authors[id], ", ")
	}
	b.Format = bookEventFormat(ctx, db, e)
	return b
}

func bookEventFormat(ctx context.Context, db *sql.DB, e domain.Event) string {
	for _, k := range []string{"book_format", "format"} {
		if f, _ := e.Data[k].(string); f == mediafiles.BookEbook || f == mediafiles.BookAudiobook {
			return f
		}
	}
	var verID int64
	switch v := e.Data["version_id"].(type) {
	case int64:
		verID = v
	case int:
		verID = int64(v)
	case float64:
		verID = int64(v)
	}
	return mediafiles.BookFormatForEvent(ctx, db, slotIDsOf(ctx, db, e), verID)
}

// bookSubjectName formats a book for an Alert subject in the same shape as
// music ("Author – Title (Form)"), naming the copy form when known.
func bookSubjectName(b *Book) string {
	if b == nil {
		return ""
	}
	name := b.Name
	if b.Author != "" {
		name = b.Author + " – " + name
	}
	switch b.Format {
	case mediafiles.BookEbook:
		name += " (Ebook)"
	case mediafiles.BookAudiobook:
		name += " (Audiobook)"
	}
	return name
}

// isHiddenBook reports whether e is about a book (or a book Library folder)
// while the books switch is off.
func (s *Sender) isHiddenBook(ctx context.Context, e domain.Event) bool {
	if startup.FeatureOn(startup.Books) {
		return false
	}
	if e.TitleID != nil && mediafiles.IsBookTitle(ctx, s.Store.Read(), *e.TitleID) {
		return true
	}
	if k, _ := e.Data["kind"].(string); k == "book" {
		return true
	}
	return false
}

// isHiddenBookMessage reports whether m is about a book while the books switch
// is off (including direct Sender.Send calls carrying Book, TitleID or Report).
func (s *Sender) isHiddenBookMessage(ctx context.Context, m Message) bool {
	if startup.FeatureOn(startup.Books) {
		return false
	}
	if m.Book != nil {
		return true
	}
	if m.Event != nil && s.isHiddenBook(ctx, *m.Event) {
		return true
	}
	if m.TitleID != 0 && mediafiles.IsBookTitle(ctx, s.Store.Read(), m.TitleID) {
		return true
	}
	if m.Report != nil && m.Report.TitleID != 0 && mediafiles.IsBookTitle(ctx, s.Store.Read(), m.Report.TitleID) {
		return true
	}
	return false
}
