package mediafiles

import (
	"context"
	"database/sql"
)

// ShowEpisodesOfFile reads the show whose main Version holds the file and
// the episodes the file holds, for the arr API's episode file calls. An
// unknown file, one of another Version or of a removed show gives none.
func ShowEpisodesOfFile(ctx context.Context, db *sql.DB, fileID int64) (int64, []int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT i.title_id, s.item_id FROM slots s
		JOIN versions v ON v.id = s.version_id AND v.is_main = 1
		JOIN items i ON i.id = s.item_id JOIN titles t ON t.id = i.title_id
		WHERE s.file_id = ? AND t.kind = 'show' AND t.state != 'removed' ORDER BY s.item_id`, fileID)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var show int64
	var items []int64
	for rows.Next() {
		var t, it int64
		if err := rows.Scan(&t, &it); err != nil {
			return 0, nil, err
		}
		show, items = t, append(items, it)
	}
	return show, items, rows.Err()
}
