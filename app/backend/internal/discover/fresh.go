package discover

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/music"
	engine "github.com/HolyArrs/holyarrs/app/backend/internal/suggest"
)

type freshRowKey struct{}

// WithFreshRow names the row type the cards are joined for, so their strip
// never repeats the row's own meaning (engine.RowSuppress).
func WithFreshRow(ctx context.Context, row string) context.Context {
	return context.WithValue(ctx, freshRowKey{}, row)
}

func FreshRowOf(ctx context.Context) string {
	s, _ := ctx.Value(freshRowKey{}).(string)
	return s
}

const (
	freshTitlesBatchSQL = `SELECT id, created_at, COALESCE(digital_date, cinema_date, '') FROM titles WHERE id IN (SELECT value FROM json_each(?))`
	freshShowLastAirSQL = `SELECT title_id, COALESCE(max(air_date), '') FROM items WHERE title_id IN (SELECT value FROM json_each(?)) AND kind = 'episode' AND air_date != '' AND substr(air_date, 1, 10) <= ? GROUP BY title_id`
	freshShowSeasonsSQL = `SELECT p.title_id, p.number, COALESCE(min(i.air_date), p.release_date, '') FROM parts p LEFT JOIN items i ON i.part_id = p.id AND i.kind = 'episode' AND i.air_date != ''
		WHERE p.title_id IN (SELECT value FROM json_each(?)) AND p.kind = 'season' AND p.number > 0 GROUP BY p.id ORDER BY p.title_id, p.number`
)

type freshTarget struct {
	TitleID int64
	Kind    string
}

type freshSeasonDate struct {
	number int
	start  string
}

type freshEntry struct {
	added   string
	release string
	lastAir string
	seasons []freshSeasonDate
}

type freshBatchKey struct{}

type freshBatch map[int64]*freshEntry

func freshBatchOf(ctx context.Context) freshBatch {
	b, _ := ctx.Value(freshBatchKey{}).(freshBatch)
	return b
}

// WithFreshBatch reads freshness dates for all in-library targets in up to
// three queries and keeps them on ctx so CardFresh avoids per-card reads.
func WithFreshBatch(ctx context.Context, db database.Lister, now time.Time, targets []freshTarget) (context.Context, error) {
	if len(targets) == 0 {
		return ctx, nil
	}
	seen := make(map[int64]bool, len(targets))
	allIDs := make([]int64, 0, len(targets))
	var showIDs []int64
	for _, t := range targets {
		if t.TitleID == 0 || seen[t.TitleID] {
			continue
		}
		seen[t.TitleID] = true
		allIDs = append(allIDs, t.TitleID)
		if t.Kind == "show" {
			showIDs = append(showIDs, t.TitleID)
		}
	}
	if len(allIDs) == 0 {
		return ctx, nil
	}
	batch := make(freshBatch, len(allIDs))
	for _, id := range allIDs {
		batch[id] = &freshEntry{}
	}
	rawIDs, err := json.Marshal(allIDs)
	if err != nil {
		return ctx, err
	}
	rows, err := db.QueryContext(ctx, freshTitlesBatchSQL, string(rawIDs))
	if err != nil {
		return ctx, err
	}
	for rows.Next() {
		var id int64
		var added, release string
		if err := rows.Scan(&id, &added, &release); err != nil {
			_ = rows.Close()
			return ctx, err
		}
		batch[id].added, batch[id].release = added, release
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return ctx, err
	}
	_ = rows.Close()

	if len(showIDs) > 0 {
		rawShows, err := json.Marshal(showIDs)
		if err != nil {
			return ctx, err
		}
		today := now.UTC().Format("2006-01-02")
		lRows, err := db.QueryContext(ctx, freshShowLastAirSQL, string(rawShows), today)
		if err != nil {
			return ctx, err
		}
		for lRows.Next() {
			var tid int64
			var last string
			if err := lRows.Scan(&tid, &last); err != nil {
				_ = lRows.Close()
				return ctx, err
			}
			if e := batch[tid]; e != nil {
				e.lastAir = last
			}
		}
		if err := lRows.Err(); err != nil {
			_ = lRows.Close()
			return ctx, err
		}
		_ = lRows.Close()

		sRows, err := db.QueryContext(ctx, freshShowSeasonsSQL, string(rawShows))
		if err != nil {
			return ctx, err
		}
		for sRows.Next() {
			var tid int64
			var sd freshSeasonDate
			if err := sRows.Scan(&tid, &sd.number, &sd.start); err != nil {
				_ = sRows.Close()
				return ctx, err
			}
			if e := batch[tid]; e != nil {
				e.seasons = append(e.seasons, sd)
			}
		}
		if err := sRows.Err(); err != nil {
			_ = sRows.Close()
			return ctx, err
		}
		_ = sRows.Close()
	}
	return context.WithValue(ctx, freshBatchKey{}, batch), nil
}

func applyFreshSeasons(f *engine.FreshFacts, now time.Time, seasons []freshSeasonDate) {
	first := true
	for _, sd := range seasons {
		d := engine.ParseDay(sd.start)
		if d.IsZero() {
			continue
		}
		if first {
			// The show's first air date stands in for its release.
			f.Released, first = d, false
		}
		if d.After(now) {
			if f.NextSeason.IsZero() {
				f.NextSeason, f.NextSeasonNumber = d, sd.number
			}
		} else if sd.number > 1 {
			f.SeasonStart = d
		}
	}
}

// CardFresh is the card's one freshness strip: the Library's dates when
// the title is in it, else the release date the list gave.
func CardFresh(ctx context.Context, store *database.Store, now time.Time, it metadata.DiscoverItem, titleID int64) (*engine.Fresh, error) {
	f := engine.FreshFacts{Kind: it.Kind, InLibrary: titleID != 0, Released: engine.ParseDay(it.Released)}
	if titleID != 0 {
		if b := freshBatchOf(ctx); b != nil {
			if e, ok := b[titleID]; ok {
				f.Added = engine.ParseDay(e.added)
				if r := engine.ParseDay(e.release); !r.IsZero() {
					f.Released = r
				}
				if it.Kind == "show" {
					f.LastEpisode = engine.ParseDay(e.lastAir)
					applyFreshSeasons(&f, now, e.seasons)
				}
				return engine.PickFreshIn(f, now, FreshRowOf(ctx)), nil
			}
		}
		db := store.Read()
		var added, release string
		if err := db.QueryRowContext(ctx, "SELECT created_at, COALESCE(digital_date, cinema_date, '') FROM titles WHERE id = ?", titleID).Scan(&added, &release); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		f.Added = engine.ParseDay(added)
		if r := engine.ParseDay(release); !r.IsZero() {
			f.Released = r
		}
		if it.Kind == "show" {
			today := now.UTC().Format("2006-01-02")
			var last string
			if err := db.QueryRowContext(ctx, "SELECT COALESCE(max(air_date), '') FROM items WHERE title_id = ? AND kind = 'episode' AND air_date != '' AND substr(air_date, 1, 10) <= ?",
				titleID, today).Scan(&last); err != nil {
				return nil, err
			}
			f.LastEpisode = engine.ParseDay(last)
			rows, err := db.QueryContext(ctx, `SELECT p.number, COALESCE(min(i.air_date), p.release_date, '') FROM parts p LEFT JOIN items i ON i.part_id = p.id AND i.kind = 'episode' AND i.air_date != ''
				WHERE p.title_id = ? AND p.kind = 'season' AND p.number > 0 GROUP BY p.id ORDER BY p.number`, titleID)
			if err != nil {
				return nil, err
			}
			first := true
			for rows.Next() {
				var n int
				var start string
				if err := rows.Scan(&n, &start); err != nil {
					rows.Close()
					return nil, err
				}
				d := engine.ParseDay(start)
				if d.IsZero() {
					continue
				}
				if first {
					// The show's first air date stands in for its release.
					f.Released, first = d, false
				}
				if d.After(now) {
					if f.NextSeason.IsZero() {
						f.NextSeason, f.NextSeasonNumber = d, n
					}
				} else if n > 1 {
					f.SeasonStart = d
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return nil, err
			}
		}
	}
	return engine.PickFreshIn(f, now, FreshRowOf(ctx)), nil
}

// MusicFresh is a music card's strip: New release on New from artists you
// have.
func MusicFresh(now time.Time, row string, c music.MusicCard) *engine.Fresh {
	f := engine.FreshFacts{Kind: c.Kind, Music: true}
	switch row {
	case "new_from":
		if !c.Upcoming {
			f.Released = engine.ParseDay(c.Date)
		}
	default:
		return nil
	}
	return engine.PickFreshIn(f, now, row)
}
