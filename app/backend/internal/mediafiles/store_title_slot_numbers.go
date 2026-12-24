package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// NumberedSlot is a Slot with its item's season and episode (both 0 for a
// movie), so a release name can be matched to it.
type NumberedSlot struct {
	ID       int64
	Season   int
	Episode  int
	Absolute int    // anime running number, 0 when unknown
	AirDate  string // YYYY-MM-DD, empty when unknown
	// NamedSeason and NamedEpisode are how release names number the
	// episode in a chosen episode order, or 0 when it has no such numbers.
	NamedSeason, NamedEpisode int
	Aliases                   []EpisodeAlias // alternate provider numbers
}

// NamedIs says release names call this Slot's episode by the number, in the
// show's chosen episode order (not the stored TMDB number).
func (n NumberedSlot) NamedIs(season, episode int) bool {
	return n.NamedSeason == season && n.NamedEpisode == episode
}

// StoredIs says the number is the Slot's stored season and episode.
func (n NumberedSlot) StoredIs(season, episode int) bool {
	return n.Season == season && n.Episode == episode
}

// AliasOf returns the alias with the number, or false when the Slot has none.
func (n NumberedSlot) AliasOf(season, episode int) (EpisodeAlias, bool) {
	for _, a := range n.Aliases {
		if a.Season == season && a.Episode == episode {
			return a, true
		}
	}
	return EpisodeAlias{}, false
}

// TitleSlotNumbers lists every Slot of a title that is not removed.
func TitleSlotNumbers(ctx context.Context, q database.Lister, titleID int64) ([]NumberedSlot, error) {
	rows, err := q.QueryContext(ctx, `SELECT s.id, COALESCE(json_extract(i.numbers, '$.season'), 0), COALESCE(json_extract(i.numbers, '$.episode'), 0),
		COALESCE(json_extract(i.numbers, '$.absolute'), 0), COALESCE(substr(i.air_date, 1, 10), ''), COALESCE(json_extract(i.numbers, '$.aliases'), '[]'),
		CASE WHEN json_extract(i.numbers, '$.alt_season') > 0 AND json_extract(i.numbers, '$.alt_episode') > 0 THEN json_extract(i.numbers, '$.alt_season') ELSE 0 END,
		CASE WHEN json_extract(i.numbers, '$.alt_season') > 0 AND json_extract(i.numbers, '$.alt_episode') > 0 THEN json_extract(i.numbers, '$.alt_episode') ELSE 0 END
		FROM slots s JOIN items i ON i.id = s.item_id WHERE i.title_id = ? AND s.state != 'removed' ORDER BY s.id`, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NumberedSlot
	for rows.Next() {
		var n NumberedSlot
		var se, ep, ab, altS, altE sql.NullInt64
		var aliases string
		if err := rows.Scan(&n.ID, &se, &ep, &ab, &n.AirDate, &aliases, &altS, &altE); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(aliases), &n.Aliases); err != nil {
			return nil, err
		}
		n.Season, n.Episode, n.Absolute = int(se.Int64), int(ep.Int64), int(ab.Int64)
		n.NamedSeason, n.NamedEpisode = int(altS.Int64), int(altE.Int64)
		out = append(out, n)
	}
	return out, rows.Err()
}
