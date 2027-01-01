package library

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// KeptInFourK says which of the ids are kept up to date in their title's 4K
// copy: movies by title id with byTitle, else items. A movie that is off is
// not; an episode says only what it and the copy say, as on the main address.
func KeptInFourK(ctx context.Context, q database.Lister, byTitle bool, ids []int64) (map[int64]bool, error) {
	col, kept := "s.item_id", mediafiles.SlotKeptSQL("i.keep_up_to_date = 1")
	if byTitle {
		col, kept = "i.title_id", mediafiles.FourKWantedSQL()
	}
	rows, err := q.QueryContext(ctx, `SELECT `+col+` FROM slots s JOIN versions v ON v.id = s.version_id AND v.four_k = 1
		JOIN items i ON i.id = s.item_id JOIN titles t ON t.id = i.title_id
		WHERE `+kept+` AND `+col+` IN `+idTuple(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
