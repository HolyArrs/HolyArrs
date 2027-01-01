package requests

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// AskBrief is an open ask shown next to a looked-up movie.
type AskBrief struct {
	ID         int64  `json:"id"`
	State      string `json:"state"`
	StateLabel string `json:"state_label"`
	Mine       bool   `json:"mine"`
	People     int    `json:"people"`
	Seasons    []int  `json:"seasons,omitempty"` // a show ask's seasons; empty: the whole show
	// Albums are an artist ask's albums; empty: the whole artist.
	Albums []domain.AskAlbum `json:"albums,omitempty"`
}

// OpenMovieLineAsks finds the open asks for a movie on lines kept as their
// own copy other than 4K (a dub kept beside the original), by line id.
func OpenMovieLineAsks(ctx context.Context, db *sql.DB, tmdbID string, me int64) (map[string]*AskBrief, error) {
	rows, err := db.QueryContext(ctx, openLineAsksSQL, me, tmdbID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*AskBrief{}
	for rows.Next() {
		var line string
		var b AskBrief
		if err := rows.Scan(&line, &b.ID, &b.State, &b.Mine, &b.People); err != nil {
			return nil, err
		}
		b.StateLabel = StateLabels[b.State]
		out[line] = &b
	}
	if len(out) == 0 {
		return nil, rows.Err()
	}
	return out, rows.Err()
}

type openAsksBatchKey struct{}

type openAsksBatch struct {
	me       int64
	movies   map[string]*AskBrief
	shows    map[string]*AskBrief
	hasMovie map[string]bool
	hasShow  map[string]bool
}

func openAsksOf(ctx context.Context, me int64) *openAsksBatch {
	b, _ := ctx.Value(openAsksBatchKey{}).(*openAsksBatch)
	if b == nil || b.me != me {
		return nil
	}
	return b
}

func dedupeIDs(ids []string) ([]string, map[string]bool) {
	has := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || has[id] {
			continue
		}
		has[id] = true
		out = append(out, id)
	}
	return out, has
}

// WithOpenAsks reads open plain movie and TMDB show asks for the requested
// ids in two queries and stores them on ctx so OpenMovieAsk/OpenShowAsk avoid
// per-card lookups.
func WithOpenAsks(ctx context.Context, db database.Lister, movieTMDBIDs, showTMDBIDs []string, me int64) (context.Context, error) {
	mIDs, hasMovie := dedupeIDs(movieTMDBIDs)
	sIDs, hasShow := dedupeIDs(showTMDBIDs)
	if len(mIDs) == 0 && len(sIDs) == 0 {
		return ctx, nil
	}
	batch := &openAsksBatch{
		me: me, movies: map[string]*AskBrief{}, shows: map[string]*AskBrief{},
		hasMovie: hasMovie, hasShow: hasShow,
	}
	if len(mIDs) > 0 {
		raw, err := json.Marshal(mIDs)
		if err != nil {
			return ctx, err
		}
		rows, err := db.QueryContext(ctx, openMovieAsksBatchSQL, me, string(raw))
		if err != nil {
			return ctx, err
		}
		for rows.Next() {
			var tmdb string
			var b AskBrief
			if err := rows.Scan(&tmdb, &b.ID, &b.State, &b.Mine, &b.People); err != nil {
				_ = rows.Close()
				return ctx, err
			}
			b.StateLabel = StateLabels[b.State]
			batch.movies[tmdb] = &b
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return ctx, err
		}
		_ = rows.Close()
	}
	if len(sIDs) > 0 {
		raw, err := json.Marshal(sIDs)
		if err != nil {
			return ctx, err
		}
		rows, err := db.QueryContext(ctx, openShowAsksBatchSQL, me, string(raw))
		if err != nil {
			return ctx, err
		}
		for rows.Next() {
			var tmdb, seasons string
			var b AskBrief
			if err := rows.Scan(&tmdb, &b.ID, &b.State, &seasons, &b.Mine, &b.People); err != nil {
				_ = rows.Close()
				return ctx, err
			}
			if _, exists := batch.shows[tmdb]; exists {
				continue // ORDER BY a.id keeps the oldest open ask
			}
			b.StateLabel = StateLabels[b.State]
			b.Seasons = []int{}
			_ = json.Unmarshal([]byte(seasons), &b.Seasons)
			batch.shows[tmdb] = &b
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return ctx, err
		}
		_ = rows.Close()
	}
	return context.WithValue(ctx, openAsksBatchKey{}, batch), nil
}

// OpenMovieAsk finds the open plain or 4K ask for a movie, if any. The
// plain one is the main copy's: an ask on a line kept as its own copy is
// told by OpenMovieLineAsks.
func OpenMovieAsk(ctx context.Context, db *sql.DB, tmdbID string, me int64, fourK bool) (*AskBrief, error) {
	if !fourK {
		if b := openAsksOf(ctx, me); b != nil && b.hasMovie[tmdbID] {
			return b.movies[tmdbID], nil
		}
	}
	var b AskBrief
	err := db.QueryRowContext(ctx, openMovieAskSQL,
		me, tmdbID, fourK).Scan(&b.ID, &b.State, &b.Mine, &b.People)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	b.StateLabel = StateLabels[b.State]
	return &b, nil
}

// OpenShowAsk finds the oldest open ask for a show with any of ids, if any.
func OpenShowAsk(ctx context.Context, db *sql.DB, ids map[string]string, me int64) (*AskBrief, error) {
	if len(ids) == 1 && ids["tmdb"] != "" {
		if b := openAsksOf(ctx, me); b != nil && b.hasShow[ids["tmdb"]] {
			return b.shows[ids["tmdb"]], nil
		}
	}
	var or []string
	var args []any
	args = append(args, me)
	for _, k := range []string{"tmdb", "tvdb", "tvmaze", "imdb"} {
		if ids[k] != "" {
			or = append(or, "json_extract(a.source_ids, '$."+k+"') = ?")
			args = append(args, ids[k])
		}
	}
	if len(or) == 0 {
		return nil, nil
	}
	var b AskBrief
	var seasons string
	err := db.QueryRowContext(ctx, openShowAskSQL+strings.Join(or, " OR ")+`)
		ORDER BY a.id LIMIT 1`, args...).Scan(&b.ID, &b.State, &seasons, &b.Mine, &b.People)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	b.StateLabel = StateLabels[b.State]
	b.Seasons = []int{}
	_ = json.Unmarshal([]byte(seasons), &b.Seasons)
	return &b, nil
}

// HideDeciderNames drops the decider's sign-in name from asks shown to
// people who do not approve; the display name stays.
func HideDeciderNames(vs []View) {
	for i := range vs {
		if vs[i].DecidedBy != nil {
			vs[i].DecidedBy.Name = ""
		}
	}
}

// TitleAsks are the asks that led to a Title: who asked and who decided.
// People who do not approve see only the asks they are part of.
func (s *Service) TitleAsks(ctx context.Context, titleID int64) ([]View, error) {
	who, ok := webserver.From(ctx)
	if !ok || who.Has(webserver.PermApprove) {
		return s.Views(ctx, "a.title_id = ?", titleID)
	}
	vs, err := s.Views(ctx, titleAsksMineSQL, titleID, who.UserID)
	for i := range vs {
		vs[i].Mine = true
	}
	HideDeciderNames(vs)
	return vs, err
}

// OpenArtistAsks lists every open ask for an artist, oldest first (an
// artist can have several, for different albums).
func OpenArtistAsks(ctx context.Context, db *sql.DB, mbid string, me int64) ([]AskBrief, error) {
	rows, err := db.QueryContext(ctx, openArtistAsksSQL, me, mbid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AskBrief
	for rows.Next() {
		var b AskBrief
		var albums string
		if err := rows.Scan(&b.ID, &b.State, &albums, &b.Mine, &b.People); err != nil {
			return nil, err
		}
		b.StateLabel = StateLabels[b.State]
		b.Albums = []domain.AskAlbum{}
		_ = json.Unmarshal([]byte(albums), &b.Albums)
		out = append(out, b)
	}
	return out, rows.Err()
}
