package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// ArtistTotalsRow holds one artist's album and track counts from a batched read.
type ArtistTotalsRow struct {
	Albums       int
	Included     int
	Tracks       int
	InLibrary    int
	Missing      int
	NotOutYet    int
	BetterWanted int
	FileMissing  int
	Downloading  int
	Failed       int
	NextRelease  *time.Time
	LastRelease  *time.Time
}

const ArtistTotalsPartsSQL = `SELECT title_id, count(*), COALESCE(sum(included AND dropped_at IS NULL), 0),
	min(CASE WHEN included AND release_date > ? THEN release_date END),
	max(CASE WHEN included AND release_date <= ? THEN release_date END)
	FROM parts WHERE title_id IN (SELECT value FROM json_each(?)) AND kind = 'album'
	GROUP BY title_id`

const ArtistTotalsTracksSQL = `WITH main_ver AS (
	SELECT title_id, id FROM (
		SELECT title_id, id, ROW_NUMBER() OVER (PARTITION BY title_id ORDER BY is_main DESC, id) AS rn
		FROM versions WHERE title_id IN (SELECT value FROM json_each(?))
	) WHERE rn = 1
)
SELECT i.title_id, count(*), COALESCE(sum(s.state IN (?, ?) AND f.id IS NULL), 0), COALESCE(sum(s.state IN (?, ?) AND f.id IS NOT NULL), 0), COALESCE(sum(s.state = ?), 0),
	COALESCE(sum(s.state = ?), 0), COALESCE(sum(s.state IN (?, ?, ?, ?) AND i.keep_up_to_date), 0),
	COALESCE(sum(s.state IN (?, ?, ?, ?)), 0), COALESCE(sum(s.state IN (?, ?)), 0)
	FROM items i
	JOIN parts p ON p.id = i.part_id AND p.title_id = i.title_id AND p.kind = 'album' AND p.included = 1 AND p.dropped_at IS NULL
	LEFT JOIN main_ver mv ON mv.title_id = i.title_id
	LEFT JOIN slots s ON s.item_id = i.id AND s.version_id = mv.id
	LEFT JOIN files f ON f.id = s.file_id AND f.state = 'missing'
	WHERE i.title_id IN (SELECT value FROM json_each(?)) AND i.kind = 'track' AND i.dropped_at IS NULL
	GROUP BY i.title_id`

// ReadArtistTotalsBatch counts albums and tracks for every artist in titleIDs
// in two aggregate queries so loading the Library does not query per artist.
func ReadArtistTotalsBatch(ctx context.Context, db database.Lister, titleIDs []int64, now time.Time) (map[int64]ArtistTotalsRow, error) {
	out := make(map[int64]ArtistTotalsRow, len(titleIDs))
	if len(titleIDs) == 0 {
		return out, nil
	}
	for _, id := range titleIDs {
		out[id] = ArtistTotalsRow{}
	}
	raw, err := json.Marshal(titleIDs)
	if err != nil {
		return nil, err
	}
	idsJSON := string(raw)
	nowText := database.FormatTime(now)
	pRows, err := db.QueryContext(ctx, ArtistTotalsPartsSQL, nowText, nowText, idsJSON)
	if err != nil {
		return nil, err
	}
	for pRows.Next() {
		var tid int64
		var next, last sql.NullString
		var t ArtistTotalsRow
		if err := pRows.Scan(&tid, &t.Albums, &t.Included, &next, &last); err != nil {
			_ = pRows.Close()
			return nil, err
		}
		if next.Valid {
			if at, err := time.Parse(database.TimeLayout, next.String); err == nil {
				t.NextRelease = &at
			}
		}
		if last.Valid {
			if at, err := time.Parse(database.TimeLayout, last.String); err == nil {
				t.LastRelease = &at
			}
		}
		out[tid] = t
	}
	if err := pRows.Err(); err != nil {
		_ = pRows.Close()
		return nil, err
	}
	_ = pRows.Close()

	tRows, err := db.QueryContext(ctx, ArtistTotalsTracksSQL, idsJSON,
		SlotInLibrary, SlotBetterWanted, SlotInLibrary, SlotBetterWanted, SlotBetterWanted, SlotNotOutYet,
		SlotWanted, SlotSearching, SlotHeld, SlotRejected,
		SlotChosen, SlotDownloading, SlotStalled, SlotImporting, SlotFailed, SlotNeedsADecision, idsJSON)
	if err != nil {
		return nil, err
	}
	for tRows.Next() {
		var tid int64
		var t ArtistTotalsRow
		if err := tRows.Scan(&tid, &t.Tracks, &t.InLibrary, &t.FileMissing, &t.BetterWanted, &t.NotOutYet, &t.Missing, &t.Downloading, &t.Failed); err != nil {
			_ = tRows.Close()
			return nil, err
		}
		cur := out[tid]
		cur.Tracks, cur.InLibrary, cur.FileMissing = t.Tracks, t.InLibrary, t.FileMissing
		cur.BetterWanted, cur.NotOutYet, cur.Missing = t.BetterWanted, t.NotOutYet, t.Missing
		cur.Downloading, cur.Failed = t.Downloading, t.Failed
		out[tid] = cur
	}
	if err := tRows.Err(); err != nil {
		_ = tRows.Close()
		return nil, err
	}
	_ = tRows.Close()
	return out, nil
}
