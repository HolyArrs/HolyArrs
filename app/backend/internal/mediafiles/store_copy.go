package mediafiles

import (
	"context"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// Copy says which Version of each title a list is about.
type Copy int

const (
	MainCopy  Copy = iota // the main Version, which every title has
	FourKCopy             // the Version marked as the title's 4K copy; at most one a title
)

// Column is the versions column that marks the copy.
func (c Copy) Column() string {
	if c == FourKCopy {
		return "four_k"
	}
	return "is_main"
}

// TitlesWhere narrows a read of the titles table to the titles that have the
// copy. Every title has a main Version, so MainCopy narrows nothing.
func (c Copy) TitlesWhere() string {
	if c == FourKCopy {
		return " AND id IN (SELECT title_id FROM versions WHERE four_k = 1)"
	}
	return ""
}

// ItemsWhere is TitlesWhere for a read of the items table.
func (c Copy) ItemsWhere() string {
	if c == FourKCopy {
		return " AND title_id IN (SELECT title_id FROM versions WHERE four_k = 1)"
	}
	return ""
}

// FourKWantedSQL says a 4K copy's Slot s is wanted, for the Item i, the Title t
// and the Version v: the title is kept up to date and SlotKept keeps the Slot.
func FourKWantedSQL() string {
	return "(t.keep_up_to_date = 1 AND " + SlotKeptSQL("i.keep_up_to_date = 1") + ")"
}

// TitleHasCopy reports whether a title has the copy.
func TitleHasCopy(ctx context.Context, q database.Querier, c Copy, titleID int64) (bool, error) {
	if c == MainCopy {
		return true, nil
	}
	var n int
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM versions WHERE title_id = ? AND four_k = 1", titleID).Scan(&n)
	return n > 0, err
}

// FourKSlots keeps the Slots of slotIDs that belong to a 4K copy.
func FourKSlots(ctx context.Context, q database.Lister, slotIDs []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(slotIDs) == 0 {
		return out, nil
	}
	in, err := json.Marshal(slotIDs)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT s.id FROM slots s JOIN versions v ON v.id = s.version_id
		WHERE v.four_k = 1 AND s.id IN (SELECT value FROM json_each(?))`, string(in))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
