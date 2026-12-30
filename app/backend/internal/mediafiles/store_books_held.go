package mediafiles

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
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

// BookSlotListSQL is true for a row whose list of Slots has one of a book.
func BookSlotListSQL(col string) string {
	return "EXISTS (SELECT 1 FROM json_each(" + col + ") bj JOIN slots bs ON bs.id = bj.value JOIN versions bv ON bv.id = bs.version_id WHERE bv.book_format != '')"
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

// HideBookEvents has f leave out the Events of books and of their Library
// folders while the switch is off.
func HideBookEvents(ctx context.Context, q database.Lister, f *database.EventFilter) error {
	if startup.FeatureOn(startup.Books) {
		return nil
	}
	f.HideKind = "book"
	var err error
	if f.HideTitles, err = idList(ctx, q, "SELECT id FROM titles WHERE kind = 'book'"); err != nil {
		return err
	}
	f.HideFolders, err = idList(ctx, q, "SELECT id FROM library_folders WHERE NOT ("+ShownFoldersSQL()+")")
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

// ofBook says whether the row what:id is of a book.
func (h *Handlers) ofBook(ctx context.Context, what string, id any) (yes bool, err error) {
	q := h.rowSQL(what)
	if q == "" {
		return false, nil
	}
	err = h.Store.Read().QueryRowContext(ctx, q, id).Scan(&yes)
	return yes, err
}
