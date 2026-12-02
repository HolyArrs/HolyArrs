package importer

import (
	"context"
	"database/sql"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// titleOf is the name of the title an item belongs to, "" when unread.
func titleOf(ctx context.Context, db *sql.DB, itemID int64) string {
	var name string
	_ = db.QueryRowContext(ctx, "SELECT t.name FROM items i JOIN titles t ON t.id = i.title_id WHERE i.id = ?", itemID).Scan(&name)
	return name
}

// albumTracks is the album of the track item and the tracks it should hold,
// with their lengths when known. A read error leaves them out: the plugin
// still gets the files.
func albumTracks(ctx context.Context, db *sql.DB, itemID int64) (string, []CheckTrack) {
	var partID int64
	var album string
	if db.QueryRowContext(ctx, "SELECT p.id, p.name FROM items i JOIN parts p ON p.id = i.part_id WHERE i.id = ?", itemID).Scan(&partID, &album) != nil {
		return "", nil
	}
	items, err := database.Select[mediafiles.Item](ctx, db, "items", "part_id = ? AND kind = 'track' AND dropped_at IS NULL ORDER BY COALESCE(json_extract(numbers, '$.disc'), 1), COALESCE(json_extract(numbers, '$.track'), 0), id", partID)
	if err != nil {
		return album, nil
	}
	out := make([]CheckTrack, 0, len(items))
	for _, it := range items {
		t := CheckTrack{Disc: 1}
		if it.Numbers.Disc != nil {
			t.Disc = *it.Numbers.Disc
		}
		if it.Numbers.Track != nil {
			t.Number = *it.Numbers.Track
		}
		if it.Name != nil {
			t.Title = *it.Name
		}
		if it.LengthMS != nil {
			t.Seconds = (*it.LengthMS + 500) / 1000
		}
		out = append(out, t)
	}
	return album, out
}
