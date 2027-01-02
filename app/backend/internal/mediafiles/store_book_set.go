package mediafiles

import (
	"context"
	"encoding/json"
	"path"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// BookSetRow is a stored author or series with its id at the details source,
// empty when it has none.
type BookSetRow struct {
	ID       int64
	SourceID string
	Name     string
}

// setTables are the rows and links of authors and of series.
func setTables(series bool) (rows, links, key string) {
	if series {
		return "book_series", "book_series_titles", "series_id"
	}
	return "book_authors", "book_author_titles", "author_id"
}

// BookSetRows finds stored authors, or series, by row id or by the details
// source's ids. More than one answers when the source merged them.
func BookSetRows(ctx context.Context, q database.Lister, series bool, id int64, sources []string) ([]BookSetRow, error) {
	table, _, _ := setTables(series)
	named := make([]string, 0, len(sources))
	for _, s := range sources {
		site, val := SplitBookRef(s)
		if val == "" {
			continue
		}
		named = append(named, site+":"+val)
	}
	raw, err := json.Marshal(named)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT id, coalesce(source_id, ''), name FROM "+table+" WHERE id = ? OR source_id IN (SELECT value FROM json_each(?)) ORDER BY id", id, string(raw))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BookSetRow
	for rows.Next() {
		var r BookSetRow
		if err := rows.Scan(&r.ID, &r.SourceID, &r.Name); err != nil {
			return nil, err
		}
		r.SourceID = strings.TrimPrefix(r.SourceID, BookIDKey+":")
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetBook is a book in the Library as an author's or a series' page shows it.
type SetBook struct {
	Title
	// ServerIDs are the details source's id of the book and the ones it had.
	ServerIDs []string
	// Linked: the book is stored under the author or series asked for.
	Linked  bool
	Authors []BookSetRow
	Places  []SetPlace
	Copies  []SetCopy
}

// SetPlace is a book's place in one of its series.
type SetPlace struct {
	BookSetRow
	Position string
	Order    *float64
	Main     bool
}

// SetCopy is a copy of a book: one that is here, or is kept up to date.
type SetCopy struct {
	Format string `json:"format"` // ebook or audiobook
	Label  string `json:"label"`
	State  string `json:"state"` // here, missing or soon
	// OutAt is the day a copy that is not out yet comes out, when known.
	OutAt        *time.Time `json:"out_at,omitempty"`
	OutPrecision string     `json:"out_precision,omitempty"` // day, month or year
	Type         string     `json:"type,omitempty"`          // of its file, such as epub
	Parts        int        `json:"parts,omitempty"`
	Size         int64      `json:"size,omitempty"`
	LengthMS     int64      `json:"length_ms,omitempty"`
	Narrators    []string   `json:"narrators"`
}

// SetBooks lists the books in the Library that are stored under one of the
// authors or series, or that the details source knows by one of its ids.
func SetBooks(ctx context.Context, q database.Lister, series bool, sets []BookSetRow, server []string) ([]SetBook, error) {
	ids := []int64{}
	for _, s := range sets {
		ids = append(ids, s.ID)
	}
	rawSets, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rawServer, err := json.Marshal(append([]string{}, server...))
	if err != nil {
		return nil, err
	}
	_, links, key := setTables(series)
	linked := "SELECT title_id FROM " + links + " WHERE " + key + " IN (SELECT value FROM json_each(?1))"
	was := "json_extract(source_ids, '$." + BookWasKey + "')"
	titles, err := database.Select[Title](ctx, q, "titles", `kind = 'book' AND state != 'removed' AND (id IN (`+linked+`)
		OR json_extract(source_ids, '$.`+BookIDKey+`') IN (SELECT value FROM json_each(?2))
		OR json_extract(source_ids, '$.`+BookOpenLibraryKey+`') IN (SELECT value FROM json_each(?2))
		OR `+was+` IS NOT NULL AND EXISTS (SELECT 1 FROM json_each(?2) j WHERE instr(',' || `+was+` || ',', ',' || j.value || ',') > 0)) ORDER BY id`, string(rawSets), string(rawServer))
	if err != nil || len(titles) == 0 {
		return nil, err
	}
	out := make([]SetBook, len(titles))
	at := map[int64]*SetBook{}
	titleIDs := make([]int64, len(titles))
	for i, t := range titles {
		sids := append(bookWasIDs(t), t.SourceIDs[BookIDKey])
		if ol := t.SourceIDs[BookOpenLibraryKey]; ol != "" {
			sids = append(sids, ol)
		}
		out[i] = SetBook{Title: t, ServerIDs: sids}
		at[t.ID], titleIDs[i] = &out[i], t.ID
	}
	raw := idsJSON(titleIDs)
	mine, err := idList(ctx, q, linked, string(rawSets))
	if err != nil {
		return nil, err
	}
	for _, id := range mine {
		if b := at[id]; b != nil {
			b.Linked = true
		}
	}
	if err := setNames(ctx, q, raw, at); err != nil {
		return nil, err
	}
	return out, setCopies(ctx, q, raw, at)
}

// setNames fills in the authors and the places of the books.
func setNames(ctx context.Context, q database.Lister, raw string, at map[int64]*SetBook) error {
	rows, err := q.QueryContext(ctx, `SELECT l.title_id, 1, a.id, coalesce(a.source_id, ''), a.name, '', NULL, 0, l.position
			FROM book_author_titles l JOIN book_authors a ON a.id = l.author_id WHERE l.title_id IN (SELECT value FROM json_each(?1))
		UNION ALL SELECT l.title_id, 2, s.id, coalesce(s.source_id, ''), s.name, l.position, l.sort_position, l.is_main, 1 - l.is_main
			FROM book_series_titles l JOIN book_series s ON s.id = l.series_id WHERE l.title_id IN (SELECT value FROM json_each(?1))
		ORDER BY 1, 2, 9, 3`, raw)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var title int64
		var what, rank int
		var p SetPlace
		if err := rows.Scan(&title, &what, &p.ID, &p.SourceID, &p.Name, &p.Position, &p.Order, &p.Main, &rank); err != nil {
			return err
		}
		p.SourceID = strings.TrimPrefix(p.SourceID, BookIDKey+":")
		if b := at[title]; what == 1 {
			b.Authors = append(b.Authors, p.BookSetRow)
		} else {
			b.Places = append(b.Places, p)
		}
	}
	return rows.Err()
}

// setCopies fills in the copies of the books, ebooks first. A copy that is
// not here and no longer kept up to date is left out.
func setCopies(ctx context.Context, q database.Lister, raw string, at map[int64]*SetBook) error {
	const ofTitles = "title_id IN (SELECT value FROM json_each(?))"
	versions, err := database.Select[Version](ctx, q, "versions", ofTitles+" AND book_format != '' ORDER BY title_id, book_format DESC, is_main DESC, id", raw)
	if err != nil {
		return err
	}
	editions, err := database.Select[BookEdition](ctx, q, "book_editions", ofTitles+" ORDER BY title_id, id", raw)
	if err != nil {
		return err
	}
	byTitle := map[int64][]BookEdition{}
	for _, e := range editions {
		byTitle[e.TitleID] = append(byTitle[e.TitleID], e)
	}
	items, err := database.Select[Item](ctx, q, "items", "kind = 'book' AND "+ofTitles, raw)
	if err != nil {
		return err
	}
	first := map[int64]*time.Time{}
	for _, i := range items {
		first[i.TitleID] = i.AirDate
	}
	type disk struct {
		soon, here          bool
		name                string
		parts               int
		size, length, timed int64
	}
	onDisk := map[int64]disk{}
	rows, err := q.QueryContext(ctx, `SELECT v.id, coalesce(s.state = 'not_out_yet', 0), coalesce(f.state = 'present', 0), coalesce(f.relative_path, ''), coalesce(p.n, 0), coalesce(p.size, 0), coalesce(p.length, 0), coalesce(p.timed, 0)
		FROM versions v LEFT JOIN slots s ON s.version_id = v.id LEFT JOIN files f ON f.id = s.file_id
		LEFT JOIN (SELECT version_id, count(*) n, sum(size) size, sum(json_extract(media_info, '$.length_ms')) length, count(json_extract(media_info, '$.length_ms')) timed
			FROM files WHERE role = 'main' AND state = 'present' AND slot_ids != '[]' AND version_id IN (SELECT id FROM versions WHERE title_id IN (SELECT value FROM json_each(?1))) GROUP BY version_id) p ON p.version_id = v.id
		WHERE v.book_format != '' AND v.title_id IN (SELECT value FROM json_each(?1))`, raw)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var d disk
		if err := rows.Scan(&id, &d.soon, &d.here, &d.name, &d.parts, &d.size, &d.length, &d.timed); err != nil {
			return err
		}
		onDisk[id] = d
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, v := range versions {
		b, d := at[v.TitleID], onDisk[v.ID]
		if !d.here && (!v.KeepUpToDate || !b.KeepUpToDate) {
			continue
		}
		c := SetCopy{Format: v.BookFormat, Label: v.Label, State: "missing", Narrators: []string{}}
		if e, ok := ShownBookEdition(v, byTitle[v.TitleID]); ok {
			c.Narrators = append(c.Narrators, e.Narrators...)
			if e.LengthMS != nil {
				c.LengthMS = int64(*e.LengthMS)
			}
		}
		switch {
		case d.here:
			c.State, c.Parts, c.Size = "here", d.parts, d.size
			c.Type = strings.TrimPrefix(strings.ToLower(path.Ext(d.name)), ".")
			// The files say how long the copy plays when each of them does.
			if d.length > 0 && d.timed == int64(d.parts) {
				c.LengthMS = d.length
			}
		case d.soon:
			c.State = "soon"
			c.OutAt, c.OutPrecision = BookOutDay(v, byTitle[v.TitleID], first[v.TitleID])
		}
		b.Copies = append(b.Copies, c)
	}
	return nil
}

// BookOutDay is BookOutAt with how exact it is: day, month or year, empty
// when that is not known.
func BookOutDay(v Version, editions []BookEdition, first *time.Time) (*time.Time, string) {
	out := BookOutAt(v, editions, first)
	for _, e := range editions {
		if out != nil && e.Format == v.BookFormat && e.ReleaseDate != nil && e.ReleaseDate.Equal(*out) && e.ReleaseDatePrecision != nil {
			return out, *e.ReleaseDatePrecision
		}
	}
	return out, ""
}
