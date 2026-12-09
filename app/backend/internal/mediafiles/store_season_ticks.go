package mediafiles

import (
	"context"
	"database/sql"
)

// SeasonFollowsEpisodeTx keeps an episode's season in line with its ticks
// (HolyArrsDev): on while any of its episodes is kept up to date, off when
// none is. An episode is only looked for while its season is on too, so
// ticking one episode of a season that is off switches the season on, and
// leaves the season's other episodes as they are. Only HolyArrs's own
// episode switch calls this; the old-app API keeps Sonarr's meaning.
func SeasonFollowsEpisodeTx(ctx context.Context, tx *sql.Tx, itemID int64, at, who string) error {
	const anyKept = `CASE WHEN EXISTS (SELECT 1 FROM items WHERE part_id = parts.id AND kind = 'episode' AND keep_up_to_date = 1) THEN 1 ELSE 0 END`
	_, err := tx.ExecContext(ctx, `UPDATE parts SET keep_up_to_date = `+anyKept+`, updated_at = ?, updated_by = ?
		WHERE kind = 'season' AND id = (SELECT part_id FROM items WHERE id = ? AND kind = 'episode') AND keep_up_to_date != `+anyKept, at, who, itemID)
	return err
}
