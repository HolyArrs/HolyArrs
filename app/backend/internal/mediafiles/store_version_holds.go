package mediafiles

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// VersionHold says what one Version of a title still holds.
type VersionHold struct {
	ID   int64
	Main bool
	// Present: a file on disk that fills it, not one a scan only noted.
	Present bool
	// Stuck: an old copy waits in the holding folder because it could not be
	// put back; it is often the only one left.
	Stuck bool
}

// VersionHolds lists what a title's Versions hold, the oldest first.
// holdingPrefix is where the holding folder's paths start.
func VersionHolds(ctx context.Context, q database.Lister, titleID int64, holdingPrefix string) ([]VersionHold, error) {
	rows, err := q.QueryContext(ctx, `SELECT v.id, v.is_main,
			EXISTS (SELECT 1 FROM files f WHERE f.version_id = v.id AND f.state = 'present' AND NOT (`+scanNote+`)),
			EXISTS (SELECT 1 FROM files f WHERE f.version_id = v.id AND f.hold_unresolved = 1 AND substr(f.relative_path, 1, length(?1)) = ?1)
		FROM versions v WHERE v.title_id = ?2 ORDER BY v.id`, holdingPrefix, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VersionHold
	for rows.Next() {
		var h VersionHold
		if err := rows.Scan(&h.ID, &h.Main, &h.Present, &h.Stuck); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
