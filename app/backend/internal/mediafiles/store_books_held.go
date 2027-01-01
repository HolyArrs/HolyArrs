package mediafiles

import (
	"context"

	"database/sql"
	"errors"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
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

// ofBook says whether the row what:id is of a book.
func (h *Handlers) ofBook(ctx context.Context, what string, id any) (yes bool, err error) {
	q := h.rowSQL(what)
	if q == "" {
		return false, nil
	}
	err = h.Store.Read().QueryRowContext(ctx, q, id).Scan(&yes)
	return yes, err
}
