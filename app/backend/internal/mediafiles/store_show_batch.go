package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// ShowSeasonRow is one season part row read for batched show summaries.
type ShowSeasonRow struct {
	ID           int64
	TitleID      int64
	Number       int
	Name         string
	KeepUpToDate bool
	Dropped      bool
}

// ShowEpisodeRow is one episode and its main-version slot state for batched show summaries.
type ShowEpisodeRow struct {
	PartID       int64
	AirDate      sql.NullString
	AirDay       string
	KeepUpToDate bool
	SlotState    string
	HasFile      bool
	LastReason   string
}

// ShowSeasonRows reads season parts for the given show title IDs in one query.
func ShowSeasonRows(ctx context.Context, db database.Lister, titleIDs []int64) ([]ShowSeasonRow, error) {
	if len(titleIDs) == 0 {
		return nil, nil
	}
	idsJSON, err := json.Marshal(titleIDs)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT id, title_id, number, name, keep_up_to_date, dropped_at
		FROM parts WHERE kind = 'season' AND title_id IN (SELECT value FROM json_each(?)) ORDER BY title_id, number`, string(idsJSON))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShowSeasonRow
	for rows.Next() {
		var r ShowSeasonRow
		var num sql.NullInt64
		var dropped sql.NullString
		if err := rows.Scan(&r.ID, &r.TitleID, &num, &r.Name, &r.KeepUpToDate, &dropped); err != nil {
			return nil, err
		}
		if num.Valid {
			r.Number = int(num.Int64)
		}
		r.Dropped = dropped.Valid
		out = append(out, r)
	}
	return out, rows.Err()
}

// ShowEpisodeRows reads episodes and their main-version slot states for the given show title IDs in one query.
func ShowEpisodeRows(ctx context.Context, db database.Lister, titleIDs []int64) ([]ShowEpisodeRow, error) {
	if len(titleIDs) == 0 {
		return nil, nil
	}
	idsJSON, err := json.Marshal(titleIDs)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT i.part_id, i.air_date, COALESCE(i.air_day, ''), i.keep_up_to_date,
		COALESCE(s.state, ''), s.file_id IS NOT NULL, COALESCE(s.last_reason, '')
		FROM items i
		JOIN parts p ON p.id = i.part_id AND p.kind = 'season'
		LEFT JOIN slots s ON s.item_id = i.id AND s.version_id = (
			SELECT id FROM versions WHERE title_id = p.title_id ORDER BY is_main DESC, id LIMIT 1
		)
		WHERE p.title_id IN (SELECT value FROM json_each(?))`, string(idsJSON))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShowEpisodeRow
	for rows.Next() {
		var r ShowEpisodeRow
		if err := rows.Scan(&r.PartID, &r.AirDate, &r.AirDay, &r.KeepUpToDate, &r.SlotState, &r.HasFile, &r.LastReason); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ShowLastAired reads the newest aired episode date per show for the given title IDs in one query.
func ShowLastAired(ctx context.Context, db database.Lister, titleIDs []int64, now time.Time) (map[int64]*time.Time, error) {
	out := map[int64]*time.Time{}
	if len(titleIDs) == 0 {
		return out, nil
	}
	idsJSON, err := json.Marshal(titleIDs)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT title_id, max(air_date) FROM items
		WHERE title_id IN (SELECT value FROM json_each(?)) AND kind = 'episode' AND air_date IS NOT NULL AND air_date <= ?
		GROUP BY title_id`, string(idsJSON), database.FormatTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var titleID int64
		var raw sql.NullString
		if err := rows.Scan(&titleID, &raw); err != nil {
			return nil, err
		}
		if raw.Valid && raw.String != "" {
			if parsed, err := time.Parse(database.TimeLayout, raw.String); err == nil {
				out[titleID] = &parsed
			}
		}
	}
	return out, rows.Err()
}
