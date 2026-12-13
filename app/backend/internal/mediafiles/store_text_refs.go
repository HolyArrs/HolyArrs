package mediafiles

import (
	"context"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// TextRefs gives the kind and TMDB id of the movies and shows among ids
// whose name the user has not set.
func TextRefs(ctx context.Context, q database.Lister, ids []int64) (map[int64][2]string, error) {
	out := map[int64][2]string{}
	for len(ids) > 0 {
		chunk := ids[:min(len(ids), 500)]
		ids = ids[len(chunk):]
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := q.QueryContext(ctx, `SELECT id, kind, COALESCE(CAST(json_extract(source_ids, '$.tmdb') AS TEXT), '') FROM titles
			WHERE custom_name IS NULL AND kind IN ('movie', 'show') AND id IN (?`+strings.Repeat(", ?", len(chunk)-1)+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var kind, tmdb string
			if rows.Scan(&id, &kind, &tmdb) == nil && tmdb != "" {
				out[id] = [2]string{kind, tmdb}
			}
		}
		_ = rows.Close()
	}
	return out, nil
}
