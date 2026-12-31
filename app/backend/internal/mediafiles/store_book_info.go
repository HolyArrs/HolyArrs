package mediafiles

import (
	"context"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
)

// BookInfo is what a book has besides the shared Title fields. Its ebook and
// its audiobook are Versions, told apart by their book_format.
type BookInfo struct {
	// Authors are in the order of the names on the cover.
	Authors []BookPerson `json:"authors"`
	// Set is the series used in names and lists; nil when the book is in none.
	Set *BookPlace `json:"series,omitempty"`
	// Narrators and LengthMS are of the audiobook the Library keeps: the
	// edition picked for it, else the one the details source shows.
	Narrators []string `json:"narrators"`
	LengthMS  int      `json:"length_ms,omitempty"`
}

// BookPerson is an author, with the name to sort by.
type BookPerson struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	SortName string `json:"sort_name"`
}

// BookPlace is a book's place in a series. Position is as written (1.5, 1-3)
// and Order is the number to sort by, nil when it has none.
type BookPlace struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Position string   `json:"position"`
	Order    *float64 `json:"order,omitempty"`
}

// BooksOf reads the BookInfo of the selected books in three queries, however
// many there are. versions are the selected Titles' Versions, main first.
func BooksOf(ctx context.Context, db database.Lister, selection TitleSelection, versions map[int64][]Version) (map[int64]*BookInfo, error) {
	out := map[int64]*BookInfo{}
	if !selection.Holds("book") || !startup.FeatureOn(startup.Books) {
		return out, nil
	}
	of := func(id int64) *BookInfo {
		b := out[id]
		if b == nil {
			b = &BookInfo{Authors: []BookPerson{}, Narrators: []string{}}
			out[id] = b
		}
		return b
	}
	rows, err := db.QueryContext(ctx, `SELECT l.title_id, a.id, a.name, a.sort_name FROM book_author_titles l JOIN book_authors a ON a.id = l.author_id
		WHERE 1 = 1`+selection.And("l.title_id")+` ORDER BY l.title_id, l.position, a.id`, selection.Args()...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var p BookPerson
		if err := rows.Scan(&id, &p.ID, &p.Name, &p.SortName); err != nil {
			return nil, err
		}
		b := of(id)
		b.Authors = append(b.Authors, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	places, err := db.QueryContext(ctx, `SELECT l.title_id, s.id, s.name, l.position, l.sort_position FROM book_series_titles l JOIN book_series s ON s.id = l.series_id
		WHERE l.is_main = 1`+selection.And("l.title_id"), selection.Args()...)
	if err != nil {
		return nil, err
	}
	defer places.Close()
	for places.Next() {
		var id int64
		var p BookPlace
		if err := places.Scan(&id, &p.ID, &p.Name, &p.Position, &p.Order); err != nil {
			return nil, err
		}
		of(id).Set = &p
	}
	if err := places.Err(); err != nil {
		return nil, err
	}
	editions, err := database.Select[BookEdition](ctx, db, "book_editions", "format = 'audiobook'"+selection.And("title_id")+" ORDER BY title_id, id", selection.Args()...)
	if err != nil {
		return nil, err
	}
	byTitle := map[int64][]BookEdition{}
	for _, e := range editions {
		byTitle[e.TitleID] = append(byTitle[e.TitleID], e)
	}
	for id, vs := range versions {
		i := slices.IndexFunc(vs, func(v Version) bool { return v.BookFormat == BookAudiobook })
		if i < 0 {
			continue
		}
		if e, ok := keptEdition(vs[i], byTitle[id]); ok {
			b := of(id)
			b.Narrators = append([]string{}, e.Narrators...)
			if e.LengthMS != nil {
				b.LengthMS = *e.LengthMS
			}
		}
	}
	return out, nil
}

// keptEdition is the edition picked for the Version, else the one the details
// source shows for its format.
func keptEdition(v Version, editions []BookEdition) (BookEdition, bool) {
	i := slices.IndexFunc(editions, func(e BookEdition) bool { return v.BookEditionID != nil && e.ID == *v.BookEditionID })
	if i < 0 {
		i = slices.IndexFunc(editions, func(e BookEdition) bool { return e.Format == v.BookFormat && e.Preferred })
	}
	if i < 0 {
		return BookEdition{}, false
	}
	return editions[i], true
}
