package mediafiles

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// While the books switch is off the rows of books stay as they are and
// nobody sees or changes them. The conditions here keep them out of reads
// that do not name a kind.

// ShownTitlesSQL is the condition on titles, under the name alias, for the
// titles people see and the timed work looks at.
func ShownTitlesSQL(alias string) string {
	if startup.FeatureOn(startup.Books) {
		return "1 = 1"
	}
	return alias + ".kind != 'book'"
}

// ShownVersionsSQL is ShownTitlesSQL for a read that has only the Versions.
func ShownVersionsSQL(alias string) string {
	if startup.FeatureOn(startup.Books) {
		return "1 = 1"
	}
	return alias + ".book_format = ''"
}

// ShownSlotListSQL is the same for a row that names its Slots in a list,
// such as a Download or a Release; col is the list's column.
func ShownSlotListSQL(col string) string {
	if startup.FeatureOn(startup.Books) {
		return "1 = 1"
	}
	return "NOT " + BookSlotListSQL(col)
}

// BookSlotListSQL is true for a row whose list of Slots has one of a book,
// also when that Slot went away with its Version or Library folder: the
// database keeps the ids of those in gone_book_slots.
func BookSlotListSQL(col string) string {
	return "EXISTS (SELECT 1 FROM json_each(" + col + ") bj WHERE EXISTS (SELECT 1 FROM gone_book_slots WHERE slot_id = bj.value)" +
		" OR EXISTS (SELECT 1 FROM slots bs JOIN versions bv ON bv.id = bs.version_id WHERE bs.id = bj.value AND bv.book_format != ''))"
}

// ShownTitleIDSQL is the same for a row that may name a Title by id.
func ShownTitleIDSQL(col string) string {
	if startup.FeatureOn(startup.Books) {
		return "1 = 1"
	}
	return "NOT " + BookTitleIDSQL(col)
}

// BookTitleIDSQL is true for a row that names a book by its Title id.
func BookTitleIDSQL(col string) string {
	return "EXISTS (SELECT 1 FROM titles bt WHERE bt.id = " + col + " AND bt.kind = 'book')"
}

// BookFileIDSQL is true for a row that names a file of a book.
func BookFileIDSQL(col string) string {
	return "EXISTS (SELECT 1 FROM files bf JOIN versions bv ON bv.id = bf.version_id WHERE bf.id = " + col + " AND bv.book_format != '')"
}

// AllowedTitles says which of the given Library title ids v allows.
func AllowedTitles(ctx context.Context, q database.Querier, v metadata.View, ids []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	for _, id := range ids {
		if _, done := out[id]; done {
			continue
		}
		var kind, rating string
		err := q.QueryRowContext(ctx, "SELECT kind, rating FROM titles WHERE id = ?", id).Scan(&kind, &rating)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		out[id] = err == nil && v.Allows(kind, rating)
	}
	return out, nil
}

// HideBookEvents has f leave out the Events of books and of their Library
// folders while the switch is off. An Event about a Library folder says its
// kind, because the folder may be gone by now.
func HideBookEvents(ctx context.Context, q database.Lister, f *database.EventFilter) error {
	if startup.FeatureOn(startup.Books) {
		return nil
	}
	f.HideKind = "book"
	var err error
	f.HideTitles, err = idList(ctx, q, "SELECT id FROM titles WHERE kind = 'book'")
	return err
}

// heldBackRows says, for what an id can name, whether it is of a book. The
// rows of other modules come from Handlers.BookRows.
var heldBackRows = map[string]string{
	"title":   "SELECT EXISTS (SELECT 1 FROM titles WHERE id = ? AND kind = 'book')",
	"item":    "SELECT EXISTS (SELECT 1 FROM items WHERE id = ? AND kind = 'book')",
	"version": "SELECT EXISTS (SELECT 1 FROM versions WHERE id = ? AND book_format != '')",
	"slot":    "SELECT EXISTS (SELECT 1 FROM slots s JOIN versions v ON v.id = s.version_id WHERE s.id = ? AND v.book_format != '')",
	"file":    "SELECT EXISTS (SELECT 1 FROM files f JOIN versions v ON v.id = f.version_id WHERE f.id = ? AND v.book_format != '')",
}

// anyBooks says whether there is a book at all, removed ones too.
func anyBooks(ctx context.Context, q database.Querier) (yes bool, err error) {
	err = q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM titles WHERE kind = 'book')").Scan(&yes)
	return yes, err
}

// rowSQL is the question whether a row of what is of a book, "" when nothing
// answers it.
func (h *Handlers) rowSQL(what string) string {
	if q := heldBackRows[what]; q != "" {
		return q
	}
	return h.BookRows[what]
}

// BookFormInLibrary reports whether titleID already has a Version of format
// and whether that Version has a present file in the Library.
func BookFormInLibrary(ctx context.Context, db database.Querier, titleID int64, format string) (hasForm, ready bool, err error) {
	var total, present int
	err = db.QueryRowContext(ctx, `SELECT count(v.id),
			count(CASE WHEN s.state IN ('in_library', 'better_wanted') AND (s.file_id IS NULL OR NOT EXISTS (SELECT 1 FROM files mf WHERE mf.id = s.file_id AND mf.state = 'missing')) THEN 1 END)
		FROM versions v LEFT JOIN slots s ON s.version_id = v.id
		WHERE v.title_id = ? AND v.book_format = ?`, titleID, format).Scan(&total, &present)
	return total > 0, present > 0, err
}

// BookWantedSlotID returns the wanted Slot id of titleID for the given book form,
// or 0 when none is wanted.
func BookWantedSlotID(ctx context.Context, db database.Querier, titleID int64, format string) (int64, error) {
	var id int64
	err := db.QueryRowContext(ctx, `SELECT s.id
		FROM slots s JOIN versions v ON v.id = s.version_id JOIN items i ON i.id = s.item_id
		WHERE i.title_id = ? AND v.book_format = ? AND s.state = 'wanted'
		ORDER BY v.is_main DESC, v.id LIMIT 1`, titleID, format).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// BookOnNeverAdd reports whether any of the book's ids are on the Never-add list.
func BookOnNeverAdd(ctx context.Context, db database.Querier, ids []string) (bool, error) {
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM never_add WHERE kind = 'book' AND (
			json_extract(source_ids, '$.holyarrs') = ?1 OR
			json_extract(source_ids, '$.goodreads') = ?1 OR
			json_extract(source_ids, '$.openlibrary') = ?1 OR
			json_extract(source_ids, '$.isbn') = ?1
		)`, id).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

// RemoveMovedVersionTx removes a non-main Version added by a migration (along
// with its slots and file rows) without touching any files on disk. It returns
// removed=false when the version is already gone, became the main copy, or has
// an active download.
func RemoveMovedVersionTx(ctx context.Context, tx *sql.Tx, titleID, versionID int64) (removed bool, busy bool, err error) {
	var isMain int
	err = tx.QueryRowContext(ctx, "SELECT is_main FROM versions WHERE id = ? AND title_id = ?", versionID, titleID).Scan(&isMain)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if isMain != 0 {
		return false, true, nil
	}
	var active int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM slots WHERE version_id = ? AND active_download_id IS NOT NULL", versionID).Scan(&active); err != nil {
		return false, false, err
	}
	if active > 0 {
		return false, true, nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM slots WHERE version_id = ?", versionID); err != nil {
		return false, false, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM files WHERE version_id = ? AND parent_file_id IS NOT NULL", versionID); err != nil {
		return false, false, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM files WHERE version_id = ?", versionID); err != nil {
		return false, false, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM versions WHERE id = ?", versionID); err != nil {
		return false, false, err
	}
	return true, false, nil
}

// AddBookNeverAddTx records a deleted book on the Never-add list if not already there.
func AddBookNeverAddTx(ctx context.Context, tx *sql.Tx, t Title, by domain.Actor) error {
	var check []string
	for _, k := range []string{BookIDKey, BookOpenLibraryKey, "goodreads", BookISBNKey} {
		if v := strings.TrimSpace(t.SourceIDs[k]); v != "" {
			check = append(check, v)
		}
	}
	if len(check) == 0 {
		return nil
	}
	if on, err := BookOnNeverAdd(ctx, tx, check); err != nil || on {
		return err
	}
	ids := map[string]string{}
	for k, v := range t.SourceIDs {
		ids[k] = v
	}
	n := NeverAdd{Kind: "book", SourceIDs: ids, Name: t.Name, Reason: "deleted from the Library"}
	_, err := database.Insert(tx, "never_add", &n, by)
	return err
}

// BookOwnedFormats lists the distinct book forms ("ebook", "audiobook") owned
// by titleID in Version order.
func BookOwnedFormats(ctx context.Context, db database.Lister, titleID int64) ([]string, error) {
	vs, err := database.Select[Version](ctx, db, "versions", "title_id = ? ORDER BY is_main DESC, id", titleID)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, v := range vs {
		if v.BookFormat != "" && !containsString(out, v.BookFormat) {
			out = append(out, v.BookFormat)
		}
	}
	return out, nil
}

// RecentBookTitles returns up to limit active Library book titles, newest first.
func RecentBookTitles(ctx context.Context, db database.Lister, limit int) ([]Title, error) {
	if limit <= 0 {
		limit = 20
	}
	return database.Select[Title](ctx, db, "titles", "kind = 'book' AND state != 'removed' ORDER BY id DESC LIMIT ?", limit)
}

// BookTitleSourceIDs returns a Library book's holyarrs id, title name, age
// rating, author source_ids and series source_ids so follow notices can match
// and enforce Kid/hidden limits.
func BookTitleSourceIDs(ctx context.Context, db *sql.DB, titleID int64) (bookID, name, rating string, authors, series []string, err error) {
	var t Title
	if err = database.Get(ctx, db, "titles", titleID, &t); err != nil {
		return "", "", "", nil, nil, err
	}
	if t.Kind != "book" || t.State == "removed" {
		return "", "", "", nil, nil, database.ErrNotFound
	}
	_, bookID = TitleBookRef(t)
	name = t.Name
	rating = t.Rating
	aRows, err := db.QueryContext(ctx, `SELECT a.source_id FROM book_author_titles l
		JOIN book_authors a ON a.id = l.author_id WHERE l.title_id = ? AND a.source_id != '' ORDER BY l.position, a.id`, titleID)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	for aRows.Next() {
		var s string
		if err = aRows.Scan(&s); err != nil {
			_ = aRows.Close()
			return "", "", "", nil, nil, err
		}
		s = strings.TrimPrefix(strings.TrimSpace(s), BookIDKey+":")
		if s != "" && !containsString(authors, s) {
			authors = append(authors, s)
		}
	}
	if err = aRows.Close(); err != nil {
		return "", "", "", nil, nil, err
	}
	if err = aRows.Err(); err != nil {
		return "", "", "", nil, nil, err
	}
	sRows, err := db.QueryContext(ctx, `SELECT s.source_id FROM book_series_titles l
		JOIN book_series s ON s.id = l.series_id WHERE l.title_id = ? AND s.source_id != '' ORDER BY l.is_main DESC, s.id`, titleID)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	for sRows.Next() {
		var s string
		if err = sRows.Scan(&s); err != nil {
			_ = sRows.Close()
			return "", "", "", nil, nil, err
		}
		s = strings.TrimPrefix(strings.TrimSpace(s), BookIDKey+":")
		if s != "" && !containsString(series, s) {
			series = append(series, s)
		}
	}
	if err = sRows.Close(); err != nil {
		return "", "", "", nil, nil, err
	}
	return bookID, name, rating, authors, series, sRows.Err()
}

// BookSetSourceID resolves a numeric DB row id for an author or series to its
// canonical metadata source_id (without holyarrs: prefix) and stored name.
func BookSetSourceID(ctx context.Context, db database.Querier, isSeries bool, rowID int64) (sourceID, name string, err error) {
	q := "SELECT coalesce(source_id, ''), name FROM book_authors WHERE id = ?"
	if isSeries {
		q = "SELECT coalesce(source_id, ''), name FROM book_series WHERE id = ?"
	}
	err = db.QueryRowContext(ctx, q, rowID).Scan(&sourceID, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", database.ErrNotFound
	}
	return strings.TrimPrefix(strings.TrimSpace(sourceID), BookIDKey+":"), name, err
}

// BookAuthorSourceByName returns the canonical metadata source_id (without the
// holyarrs: prefix) and stored name of a Library book author matching name.
func BookAuthorSourceByName(ctx context.Context, db database.Querier, name string) (sourceID, storedName string, found bool, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", false, nil
	}
	err = db.QueryRowContext(ctx, `SELECT coalesce(source_id, ''), name FROM book_authors
		WHERE lower(trim(name)) = lower(?) AND source_id != '' ORDER BY id LIMIT 1`, name).Scan(&sourceID, &storedName)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return strings.TrimPrefix(strings.TrimSpace(sourceID), BookIDKey+":"), storedName, sourceID != "", nil
}

// BookAlreadyOrSkipped reports whether a book with id bookID (HolyArrs or
// Open Library) is or was ever in the Library (including removed titles) or
// is on Never-add.
func BookAlreadyOrSkipped(ctx context.Context, db database.Querier, bookID string) (bool, error) {
	_, bookID = SplitBookRef(bookID)
	if bookID == "" {
		return false, nil
	}
	var n int
	err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM titles WHERE kind = 'book' AND (json_extract(source_ids, '$.holyarrs') = ?1 OR json_extract(source_ids, '$.openlibrary') = ?1)) +
		(SELECT count(*) FROM never_add WHERE kind = 'book' AND (json_extract(source_ids, '$.holyarrs') = ?1 OR json_extract(source_ids, '$.openlibrary') = ?1))`,
		bookID).Scan(&n)
	return n > 0, err
}

// BookCalendarRow is one Version of a Library book with the fields needed to
// place its ebook or audiobook release day on the Calendar.
type BookCalendarRow struct {
	Title        Title
	Version      Version
	SlotState    string
	ItemAirDate  *time.Time
	Editions     []BookEdition
	Authors      []string
}

// BookCalendarRows loads active Library books with their Versions, book item
// dates, Slot states, editions and author names.
func BookCalendarRows(ctx context.Context, db database.Lister) ([]BookCalendarRow, error) {
	if !startup.FeatureOn(startup.Books) {
		return nil, nil
	}
	ts, err := database.Select[Title](ctx, db, "titles", "kind = 'book' AND state != 'removed' ORDER BY sort_name, id")
	if err != nil || len(ts) == 0 {
		return nil, err
	}
	sel := SelectTitleIDs(ts)
	verMap := map[int64][]Version{}
	allVers, err := database.Select[Version](ctx, db, "versions", "book_format IN ('ebook', 'audiobook') AND title_id IN (SELECT id FROM titles WHERE kind = 'book' AND state != 'removed') ORDER BY title_id, is_main DESC, id")
	if err != nil {
		return nil, err
	}
	for _, v := range allVers {
		verMap[v.TitleID] = append(verMap[v.TitleID], v)
	}
	infos, err := BooksOf(ctx, db, sel, verMap)
	if err != nil {
		return nil, err
	}
	var out []BookCalendarRow
	for _, t := range ts {
		vs := verMap[t.ID]
		if len(vs) == 0 {
			continue
		}
		editions, err := BookEditions(ctx, db, t.ID)
		if err != nil {
			return nil, err
		}
		items, err := database.Select[Item](ctx, db, "items", "title_id = ? AND kind = 'book' ORDER BY id LIMIT 1", t.ID)
		if err != nil {
			return nil, err
		}
		var air *time.Time
		slotStates := map[int64]string{}
		if len(items) > 0 {
			air = items[0].AirDate
			sRows, err := db.QueryContext(ctx, `SELECT s.version_id,
				CASE WHEN s.state IN ('in_library', 'better_wanted') AND EXISTS (SELECT 1 FROM files mf WHERE mf.id = s.file_id AND mf.state = 'missing') THEN 'wanted' ELSE s.state END
				FROM slots s WHERE s.item_id = ? AND s.state != 'removed'`, items[0].ID)
			if err != nil {
				return nil, err
			}
			for sRows.Next() {
				var vid int64
				var st string
				if err := sRows.Scan(&vid, &st); err != nil {
					_ = sRows.Close()
					return nil, err
				}
				slotStates[vid] = st
			}
			if err := sRows.Close(); err != nil {
				return nil, err
			}
			if err := sRows.Err(); err != nil {
				return nil, err
			}
		}
		var authors []string
		if info := infos[t.ID]; info != nil {
			for _, a := range info.Authors {
				authors = append(authors, a.Name)
			}
		}
		for _, v := range vs {
			out = append(out, BookCalendarRow{
				Title:       t,
				Version:     v,
				SlotState:   slotStates[v.ID],
				ItemAirDate: air,
				Editions:    editions,
				Authors:     authors,
			})
		}
	}
	return out, nil
}

// BookFollowKeys are the canonical metadata ids of a Library book, its authors
// and its series, used to match author/series follows on Calendar rows.
type BookFollowKeys struct {
	BookID  string
	Authors []string
	Series  []string
}

// BookTitleFollowKeys reads canonical book, author and series source_ids for a
// set of Library book title ids.
func BookTitleFollowKeys(ctx context.Context, db *sql.DB, titleIDs []int64) (map[int64]BookFollowKeys, error) {
	out := map[int64]BookFollowKeys{}
	for _, tid := range titleIDs {
		if _, done := out[tid]; done || tid <= 0 {
			continue
		}
		bid, _, _, authors, series, err := BookTitleSourceIDs(ctx, db, tid)
		if err != nil {
			if errors.Is(err, database.ErrNotFound) {
				continue
			}
			return nil, err
		}
		out[tid] = BookFollowKeys{BookID: bid, Authors: authors, Series: series}
	}
	return out, nil
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// ofBook says whether the row what:id is of a book.
func (h *Handlers) ofBook(ctx context.Context, what string, id any) (yes bool, err error) {
	q := h.rowSQL(what)
	if q == "" {
		return false, nil
	}
	err = h.Store.Read().QueryRowContext(ctx, q, id).Scan(&yes)
	return yes, err
}
