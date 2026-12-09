package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// TitleFacts is what a Library title says of itself: its name and year and
// the ids it holds in other sources.
type TitleFacts struct {
	Name string
	Year int
	IDs  map[string]string
}

// TitleFactsByTMDB reads a kept (not removed) Library title by its TMDB id;
// ok is false when the Library holds none.
func TitleFactsByTMDB(ctx context.Context, db database.Lister, kind, tmdbID string) (TitleFacts, bool, error) {
	rows, err := db.QueryContext(ctx, "SELECT name, year, source_ids FROM titles WHERE kind = ? AND state != 'removed' AND json_extract(source_ids, '$.tmdb') = ? ORDER BY id LIMIT 1",
		kind, tmdbID)
	if err != nil {
		return TitleFacts{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return TitleFacts{}, false, rows.Err()
	}
	var f TitleFacts
	var year sql.NullInt64
	var ids string
	if err := rows.Scan(&f.Name, &year, &ids); err != nil {
		return TitleFacts{}, false, err
	}
	if json.Unmarshal([]byte(ids), &f.IDs) != nil {
		return TitleFacts{}, false, nil
	}
	f.Year = int(year.Int64)
	return f, true, rows.Err()
}
