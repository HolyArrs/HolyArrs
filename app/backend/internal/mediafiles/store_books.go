package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A book's id at the metadata server in Title.SourceIDs, and the ids it had
// before the server merged them into this one, with commas between them.
const (
	BookIDKey          = "holyarrs"
	BookWasKey         = "holyarrs_was"
	BookOpenLibraryKey = "openlibrary"
	BookISBNKey        = "isbn"
	BookISBNsKey       = "isbns"
	BookASINKey        = "asin"
)

// BookQualifiedID prefixes id with source (defaulting empty source to holyarrs).
func BookQualifiedID(source, id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if strings.Contains(id, ":") {
		return id
	}
	return metadata.BookSourceKind(source) + ":" + id
}

// SplitBookRef separates a book, author or series ref into its source
// ("holyarrs" or "openlibrary") and raw id.
func SplitBookRef(raw string) (source, id string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if site, val, ok := strings.Cut(raw, ":"); ok {
		return strings.ToLower(strings.TrimSpace(site)), strings.TrimSpace(val)
	}
	if metadata.IsOpenLibraryID(raw) {
		return BookOpenLibraryKey, raw
	}
	return BookIDKey, raw
}

// TitleBookRef returns the preferred (source, id) pair for a Library book.
func TitleBookRef(t Title) (source, id string) {
	if t.MetadataSource == BookOpenLibraryKey {
		if v := t.SourceIDs[BookOpenLibraryKey]; v != "" {
			return BookOpenLibraryKey, v
		}
	}
	if v := t.SourceIDs[BookIDKey]; v != "" {
		return BookIDKey, v
	}
	if v := t.SourceIDs[BookOpenLibraryKey]; v != "" {
		return BookOpenLibraryKey, v
	}
	return "", ""
}

// What a book's Version holds.
const (
	BookEbook     = "ebook"
	BookAudiobook = "audiobook"
)

// BookSiteKeys are the other sites whose id for a book is kept with it.
var BookSiteKeys = []string{"openlibrary", "goodreads"}

// Refusals of what a book's Version is to hold.
var (
	ErrBookFormat  = errors.New("a book's Version holds an ebook or an audiobook, and never changes from one to the other")
	ErrBookEdition = errors.New("that edition is not one of this book in this format")
)

// BookDetails are the details source's editions, authors and series of a
// book, ready to store. Row ids are not filled in.
type BookDetails struct {
	Editions []BookEdition
	// EditionsComplete says Editions is every edition the source knows. Only
	// then is one that is missing from it gone.
	EditionsComplete bool
	// SeriesComplete says Series is every series the source knows. While false
	// (such as Open Library), an empty Series slice keeps existing series links.
	SeriesComplete bool
	Authors        []BookAuthor // in the order on the cover
	Series         []BookInSeries
}

// BookInSeries is a series and the book's place in it.
type BookInSeries struct {
	BookSeries
	Place BookSeriesTitle
}

// BookByIDs finds a book in the Library, other than except, that has or had
// one of the metadata server's ids, or that another site knows by the same id;
// 0 when none.
func BookByIDs(ctx context.Context, q database.Querier, except int64, server []string, sites map[string]string) (int64, error) {
	find := func(cond string, value string) (int64, error) {
		var id int64
		err := q.QueryRowContext(ctx, "SELECT id FROM titles WHERE kind = 'book' AND state != 'removed' AND id != ?1 AND "+cond+" ORDER BY id LIMIT 1", except, value).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return id, err
	}
	for _, id := range server {
		if id == "" {
			continue
		}
		conds := []string{
			"json_extract(source_ids, '$." + BookIDKey + "') = ?2",
			"instr(',' || coalesce(json_extract(source_ids, '$." + BookWasKey + "'), '') || ',', ',' || ?2 || ',') > 0",
		}
		if metadata.IsOpenLibraryWorkID(id) {
			conds = append(conds, "json_extract(source_ids, '$."+BookOpenLibraryKey+"') = ?2")
		}
		for _, cond := range conds {
			if got, err := find(cond, id); err != nil || got != 0 {
				return got, err
			}
		}
	}
	for _, site := range BookSiteKeys {
		if sites[site] == "" {
			continue
		}
		if got, err := find("json_extract(source_ids, '$."+site+"') = ?2", sites[site]); err != nil || got != 0 {
			return got, err
		}
	}
	return 0, nil
}

// BookByISBNs finds a book in the Library, other than except, that carries
// any of the given ISBNs on Title.SourceIDs or any of its book_editions rows.
func BookByISBNs(ctx context.Context, q database.Querier, except int64, isbns []string) (int64, error) {
	seen := map[string]bool{}
	for _, raw := range isbns {
		isbn := metadata.CleanISBN(raw)
		if isbn == "" || seen[isbn] {
			continue
		}
		seen[isbn] = true
		var id int64
		err := q.QueryRowContext(ctx, `SELECT id FROM titles WHERE kind = 'book' AND state != 'removed' AND id != ?1 AND (
			json_extract(source_ids, '$.`+BookISBNKey+`') = ?2 OR
			instr(',' || coalesce(json_extract(source_ids, '$.`+BookISBNsKey+`'), '') || ',', ',' || ?2 || ',') > 0 OR
			EXISTS (SELECT 1 FROM book_editions be WHERE be.title_id = titles.id AND EXISTS (SELECT 1 FROM json_each(be.isbns) j WHERE j.value = ?2))
		) ORDER BY id LIMIT 1`, except, isbn).Scan(&id)
		if err == nil && id != 0 {
			return id, nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	return 0, nil
}

// BookSavedISBNs collects all unique clean ISBNs kept for a book (ISBN-13
// before ISBN-10), from both its book_editions rows and Title.SourceIDs.
func BookSavedISBNs(ctx context.Context, q database.Lister, titleID int64, sourceIDs map[string]string) ([]string, error) {
	editions, err := BookEditions(ctx, q, titleID)
	if err != nil {
		return nil, err
	}
	var isbn13, isbn10 []string
	seen := map[string]bool{}
	add := func(raw string) {
		c := metadata.CleanISBN(raw)
		if c == "" || seen[c] {
			return
		}
		seen[c] = true
		if len(c) == 13 {
			isbn13 = append(isbn13, c)
		} else {
			isbn10 = append(isbn10, c)
		}
	}
	if v := sourceIDs[BookISBNKey]; v != "" {
		add(v)
	}
	for _, v := range strings.Split(sourceIDs[BookISBNsKey], ",") {
		add(v)
	}
	for _, e := range editions {
		for _, v := range e.ISBNs {
			add(v)
		}
	}
	return append(isbn13, isbn10...), nil
}

// SetBookMatchNote stores the cross-source match notice code on a book Title
// without touching any of its metadata, IDs, editions, Versions or Files.
func SetBookMatchNote(ctx context.Context, st *database.Store, titleID int64, note string) error {
	return st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE titles SET book_match_note = ? WHERE id = ? AND state != 'removed'", note, titleID)
		return err
	})
}

// BookEditions lists a book's editions, oldest row first.
func BookEditions(ctx context.Context, q database.Lister, titleID int64) ([]BookEdition, error) {
	return database.Select[BookEdition](ctx, q, "book_editions", "title_id = ? ORDER BY id", titleID)
}

// SyncBookTx brings a book's editions, authors and series in line with d. An
// edition the source no longer lists goes away only when d holds them all,
// and one picked for a Version stays, marked dropped, unless the source lists
// the same one (by ISBN or ASIN) under another id.
func SyncBookTx(ctx context.Context, tx *sql.Tx, titleID int64, d BookDetails, now time.Time, by database.Actor) error {
	if err := syncBookEditionsTx(ctx, tx, titleID, d, now, by); err != nil {
		return err
	}
	// A book has an author; a source that names none does not know, so the
	// ones there stay.
	if len(d.Authors) > 0 {
		if _, err := tx.ExecContext(ctx, "DELETE FROM book_author_titles WHERE title_id = ?", titleID); err != nil {
			return err
		}
		for i, a := range d.Authors {
			id, err := sourceRowTx(ctx, tx, "book_authors", a.SourceID, &a, by)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO book_author_titles (author_id, title_id, position) VALUES (?, ?, ?)", id, titleID, i+1); err != nil {
				return err
			}
		}
	}
	// Keep existing series links when a source does not provide series catalogs
	// (such as Open Library) and returned no series.
	if len(d.Series) > 0 || d.SeriesComplete {
		if _, err := tx.ExecContext(ctx, "DELETE FROM book_series_titles WHERE title_id = ?", titleID); err != nil {
			return err
		}
		for _, s := range d.Series {
			id, err := sourceRowTx(ctx, tx, "book_series", s.SourceID, &s.BookSeries, by)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO book_series_titles (series_id, title_id, position, sort_position, is_main) VALUES (?, ?, ?, ?, ?)",
				id, titleID, s.Place.Position, s.Place.SortPosition, s.Place.IsMain); err != nil {
				return err
			}
		}
	}
	return nil
}

func syncBookEditionsTx(ctx context.Context, tx *sql.Tx, titleID int64, d BookDetails, now time.Time, by database.Actor) error {
	have, err := BookEditions(ctx, tx, titleID)
	if err != nil {
		return err
	}
	picked, err := pickedEditionsTx(ctx, tx, titleID)
	if err != nil {
		return err
	}
	bySource := map[string]BookEdition{}
	for _, e := range have {
		if e.SourceID != nil {
			bySource[*e.SourceID] = e
		}
	}
	for _, e := range d.Editions {
		if e.SourceID == nil {
			continue
		}
		old, known := bySource[*e.SourceID]
		if known && old.Format != e.Format && picked[old.ID] {
			continue // no longer the ebook or audiobook a Version was set to
		}
		delete(bySource, *e.SourceID)
		e.TitleID, e.Meta = titleID, old.Meta
		if e.Preferred {
			// One edition of a format is preferred, also when an incomplete
			// list leaves out the one that was.
			if _, err := tx.ExecContext(ctx, "UPDATE book_editions SET preferred = 0 WHERE title_id = ? AND format = ?", titleID, e.Format); err != nil {
				return err
			}
		}
		if known {
			err = database.Update(tx, "book_editions", &e, by)
		} else {
			_, err = database.Insert(tx, "book_editions", &e, by)
		}
		if err != nil {
			return err
		}
	}
	if !d.EditionsComplete {
		clear(bySource) // one that is missing may still be there
	}
	for _, e := range bySource {
		q, args := "DELETE FROM book_editions WHERE id = ?", []any{e.ID}
		if picked[e.ID] {
			q, args = "UPDATE book_editions SET preferred = 0, dropped_at = COALESCE(dropped_at, ?) WHERE id = ?", []any{database.FormatTime(now), e.ID}
		}
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return repickEditionsTx(ctx, tx, titleID, now, by)
}

// pickedEditionsTx are the editions picked for the book's Versions.
func pickedEditionsTx(ctx context.Context, tx *sql.Tx, titleID int64) (map[int64]bool, error) {
	ids, err := idList(ctx, tx, "SELECT book_edition_id FROM versions WHERE title_id = ? AND book_edition_id IS NOT NULL", titleID)
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// sourceRowTx is the id of the row in table with this source id, written with
// row's fields: many books share one author or series.
func sourceRowTx(ctx context.Context, tx *sql.Tx, table string, source *string, row any, by database.Actor) (int64, error) {
	if source == nil {
		return database.Insert(tx, table, row, by)
	}
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM "+table+" WHERE source_id = ?", *source).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return database.Insert(tx, table, row, by)
	}
	if err != nil {
		return 0, err
	}
	switch r := row.(type) {
	case *BookAuthor:
		_, err = tx.ExecContext(ctx, "UPDATE book_authors SET name = ?1, sort_name = ?2 WHERE id = ?3 AND (name != ?1 OR sort_name != ?2)", r.Name, r.SortName, id)
	case *BookSeries:
		_, err = tx.ExecContext(ctx, "UPDATE book_series SET name = ?1 WHERE id = ?2 AND name != ?1", r.Name, id)
	}
	return id, err
}

// SetVersionBookTx says what a book's Version holds: format, and the edition
// picked for it (nil: any edition in that format). It is the only place that
// writes the two, so an edition is always one of the same book in the same
// format. A Version keeps the format it was made with.
func SetVersionBookTx(ctx context.Context, tx *sql.Tx, versionID int64, format string, editionID *int64, now time.Time, by database.Actor) error {
	var titleID int64
	var kind, was string
	err := tx.QueryRowContext(ctx, "SELECT v.title_id, t.kind, v.book_format FROM versions v JOIN titles t ON t.id = v.title_id WHERE v.id = ?", versionID).Scan(&titleID, &kind, &was)
	if errors.Is(err, sql.ErrNoRows) {
		return database.ErrNotFound
	}
	if err != nil {
		return err
	}
	if kind != "book" || format != BookEbook && format != BookAudiobook || was != "" && was != format {
		return ErrBookFormat
	}
	if editionID != nil {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM book_editions WHERE id = ? AND title_id = ? AND format = ?", *editionID, titleID, format).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrBookEdition
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE versions SET book_format = ?, book_edition_id = ?, updated_at = ?, updated_by = ? WHERE id = ?",
		format, editionID, database.FormatTime(now), actorJSON(by), versionID)
	return err
}

// BookOutAt is the day the Version's ebook or audiobook comes out: that of
// the edition picked for it, else the first of its format in the language
// the details source shows the book in. first, the day the book itself first
// came out, answers when no edition says; nil when nothing is known.
func BookOutAt(v Version, editions []BookEdition, first *time.Time) *time.Time {
	language := ""
	for _, e := range editions {
		if v.BookEditionID != nil && e.ID == *v.BookEditionID && e.ReleaseDate != nil {
			return e.ReleaseDate
		}
		if e.Format == v.BookFormat && e.Preferred && e.DroppedAt == nil {
			language = e.Language
		}
	}
	earliest := func(language string) *time.Time {
		var out *time.Time
		for _, e := range editions {
			if e.Format != v.BookFormat || e.DroppedAt != nil || e.ReleaseDate == nil || language != "" && e.Language != language {
				continue
			}
			if out == nil || e.ReleaseDate.Before(*out) {
				out = e.ReleaseDate
			}
		}
		return out
	}
	if out := earliest(language); out != nil {
		return out
	}
	if out := earliest(""); out != nil {
		return out
	}
	return first
}

// BooksWithClosedSlots lists the books that have a Slot waiting for its
// release day.
func BooksWithClosedSlots(ctx context.Context, q database.Lister) ([]int64, error) {
	return idList(ctx, q, `SELECT DISTINCT i.title_id FROM slots s JOIN items i ON i.id = s.item_id JOIN titles t ON t.id = i.title_id
		WHERE i.kind = 'book' AND s.state = 'not_out_yet' AND t.state != 'removed'`)
}

// SetBookFirstOutTx keeps the day a book first came out, in any format.
func SetBookFirstOutTx(ctx context.Context, tx *sql.Tx, titleID int64, first *time.Time) error {
	var at any
	if first != nil {
		at = database.FormatTime(*first)
	}
	_, err := tx.ExecContext(ctx, "UPDATE items SET air_date = ? WHERE title_id = ? AND kind = 'book'", at, titleID)
	return err
}

// ForgetBookTx takes a book's authors, series and editions off it before it
// becomes another book. An edition picked for a Version stays, marked
// dropped, until SyncBookTx finds the same one again.
func ForgetBookTx(ctx context.Context, tx *sql.Tx, titleID int64, now time.Time, by database.Actor) error {
	for _, table := range []string{"book_author_titles", "book_series_titles"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE title_id = ?", titleID); err != nil {
			return err
		}
	}
	return syncBookEditionsTx(ctx, tx, titleID, BookDetails{EditionsComplete: true}, now, by)
}

// repickEditionsTx moves each Version whose picked edition is dropped to the
// listed edition with one of the same ISBNs or ASINs, when there is one.
func repickEditionsTx(ctx context.Context, tx *sql.Tx, titleID int64, now time.Time, by database.Actor) error {
	editions, err := BookEditions(ctx, tx, titleID)
	if err != nil {
		return err
	}
	versions, err := database.Select[Version](ctx, tx, "versions", "title_id = ? AND book_edition_id IS NOT NULL ORDER BY id", titleID)
	if err != nil {
		return err
	}
	for _, v := range versions {
		var was BookEdition
		for _, e := range editions {
			if e.ID == *v.BookEditionID {
				was = e
			}
		}
		if was.ID == 0 || was.DroppedAt == nil {
			continue
		}
		for _, e := range editions {
			if e.DroppedAt != nil || e.Format != was.Format || !overlap(e.ISBNs, was.ISBNs) && !overlap(e.ASINs, was.ASINs) {
				continue
			}
			if err := SetVersionBookTx(ctx, tx, v.ID, v.BookFormat, &e.ID, now, by); err != nil {
				return err
			}
			break
		}
	}
	return nil
}

func overlap(a, b []string) bool {
	return slices.ContainsFunc(a, func(v string) bool { return slices.Contains(b, v) })
}

// FolderTaken says whether a Version has the folder already. A deleted
// title's no longer hold theirs.
func FolderTaken(ctx context.Context, q database.Querier, libraryFolderID int64, name string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM versions WHERE library_folder_id = ? AND lower(folder_name) = lower(?)
		AND title_id IN (SELECT id FROM titles WHERE state != 'removed')`, libraryFolderID, name).Scan(&n)
	return n > 0, err
}

// EverydayRulesID is the row of the ready-made everyday Pick rules.
func EverydayRulesID(ctx context.Context, q database.Querier) (id int64, err error) {
	err = q.QueryRowContext(ctx, "SELECT id FROM pick_rules WHERE name = ?", GoodEverydayName).Scan(&id)
	return id, err
}

// DefaultBookRulesID returns the ready-made Pick rules id for a book form
// ("ebook" or "audiobook").
func DefaultBookRulesID(ctx context.Context, q database.Querier, format string) (id int64, err error) {
	name := EbookFirstName
	if format == BookAudiobook {
		name = AudiobookStandardName
	}
	err = q.QueryRowContext(ctx, "SELECT id FROM pick_rules WHERE name = ? AND kinds LIKE ?", name, `%"`+format+`"%`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = q.QueryRowContext(ctx, "SELECT id FROM pick_rules WHERE kinds LIKE ? ORDER BY preset DESC, id LIMIT 1", `%"`+format+`"%`).Scan(&id)
	}
	return id, err
}

// BookSearchInfo holds the authors, series and editions of a book needed for
// searching Sources and judging Releases.
type BookSearchInfo struct {
	Authors  []string
	Series   []BookSeriesRef
	Editions []BookEdition
}

// LoadBookSearchInfo reads a book's authors, series and editions in three queries.
func LoadBookSearchInfo(ctx context.Context, q database.Lister, titleID int64) (BookSearchInfo, error) {
	var out BookSearchInfo
	rows, err := q.QueryContext(ctx, `SELECT a.name FROM book_author_titles l JOIN book_authors a ON a.id = l.author_id WHERE l.title_id = ? ORDER BY l.position, a.id`, titleID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return out, err
		}
		out.Authors = append(out.Authors, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	srows, err := q.QueryContext(ctx, `SELECT s.name, l.position FROM book_series_titles l JOIN book_series s ON s.id = l.series_id WHERE l.title_id = ? ORDER BY l.is_main DESC, s.id`, titleID)
	if err != nil {
		return out, err
	}
	for srows.Next() {
		var ref BookSeriesRef
		if err := srows.Scan(&ref.Name, &ref.Position); err != nil {
			srows.Close()
			return out, err
		}
		out.Series = append(out.Series, ref)
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return out, err
	}
	out.Editions, err = BookEditions(ctx, q, titleID)
	return out, err
}

// BookAuthorsByTitle returns each book title's author names in display order.
func BookAuthorsByTitle(ctx context.Context, q database.Lister, titleIDs []int64) map[int64][]string {
	out := map[int64][]string{}
	if len(titleIDs) == 0 {
		return out
	}
	raw, _ := json.Marshal(titleIDs)
	rows, err := q.QueryContext(ctx, `SELECT l.title_id, a.name FROM book_author_titles l JOIN book_authors a ON a.id = l.author_id WHERE l.title_id IN (SELECT value FROM json_each(?)) ORDER BY l.title_id, l.position, a.id`, string(raw))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var tid int64
		var name string
		if rows.Scan(&tid, &name) == nil && name != "" {
			out[tid] = append(out[tid], name)
		}
	}
	return out
}

// BookFormatForEvent returns the book form ("ebook" or "audiobook") of the
// first matching Slot or Version, or "" when none is a book copy.
func BookFormatForEvent(ctx context.Context, q database.Querier, slotIDs []int64, versionID int64) string {
	var form string
	if versionID > 0 {
		_ = q.QueryRowContext(ctx, `SELECT coalesce(book_format, '') FROM versions WHERE id = ?`, versionID).Scan(&form)
		if form != "" {
			return form
		}
	}
	for _, sid := range slotIDs {
		if sid <= 0 {
			continue
		}
		_ = q.QueryRowContext(ctx, `SELECT coalesce(v.book_format, '') FROM slots s JOIN versions v ON v.id = s.version_id WHERE s.id = ?`, sid).Scan(&form)
		if form != "" {
			return form
		}
	}
	return ""
}

// IsBookTitle reports whether the Title with id is a book.
func IsBookTitle(ctx context.Context, q database.Querier, titleID int64) bool {
	if titleID <= 0 {
		return false
	}
	var kind string
	return q.QueryRowContext(ctx, `SELECT kind FROM titles WHERE id = ?`, titleID).Scan(&kind) == nil && kind == "book"
}

// BookFileVersionFormat returns the version ID and book form ("ebook" or
// "audiobook") of a File, or (0, "") when it is not a book copy.
func BookFileVersionFormat(ctx context.Context, q database.Querier, fileID int64) (int64, string) {
	if fileID <= 0 {
		return 0, ""
	}
	var verID int64
	var form string
	if q.QueryRowContext(ctx, `SELECT v.id, coalesce(v.book_format, '') FROM files f JOIN versions v ON v.id = f.version_id WHERE f.id = ?`, fileID).Scan(&verID, &form) == nil && form != "" {
		return verID, form
	}
	return 0, ""
}
