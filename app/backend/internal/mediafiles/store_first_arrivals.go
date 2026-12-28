package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"
)

// firstArrivalsSQL reads the first file time of each Item's Slots, by the
// Slots' item index.
const firstArrivalsSQL = `SELECT item_id, min(first_file_at) FROM slots
	WHERE item_id IN (SELECT value FROM json_each(?)) AND first_file_at IS NOT NULL
	GROUP BY item_id`

// FirstArrivals says when each of these Items got its first main File, in
// any Version, as the stored added_at text: a better copy replaces the File,
// not the arrival. Each Slot keeps that time in first_file_at, which the
// database sets when the Slot gets a main File and leaves alone when a File
// is unlinked: it holds through an upgrade, a swap on disk, a match by hand
// that replaces, a download again after a delete, and an upgrade of one
// episode of a file of several. A File that leaves a Slot because it was
// never the Slot's takes back the time it gave (UnlinkWrongFileTx,
// LinkFileInPlaceTx). A changed match keeps the time of a Slot whose File
// stays and clears it on the others, empty or with a File it frees
// (ForgetMatchTx, FreeFilesTx).
// An Item with no such time is left out.
func FirstArrivals(ctx context.Context, db *sql.DB, itemIDs []int64) (map[int64]string, error) {
	items, err := json.Marshal(itemIDs)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, firstArrivalsSQL, string(items))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	first := map[int64]string{}
	for rows.Next() {
		var item int64
		var at string
		if err := rows.Scan(&item, &at); err != nil {
			return nil, err
		}
		first[item] = at
	}
	return first, rows.Err()
}
