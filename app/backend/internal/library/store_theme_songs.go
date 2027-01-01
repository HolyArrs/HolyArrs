package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// themeRow is a title's row in theme_songs.
type themeRow struct {
	State      string
	Path       string
	Size       int64
	Provider   string
	Source     string
	Candidates []ThemeCandidate
	Links      []ThemeLink
	Note       string
	TriedAt    time.Time
}

func readThemeRow(ctx context.Context, db database.Querier, titleID int64) (themeRow, bool, error) {
	var r themeRow
	var cands, links, tried string
	err := db.QueryRowContext(ctx, `SELECT state, path, size, provider, source_url, candidates, links, note, tried_at
		FROM theme_songs WHERE title_id = ?`, titleID).
		Scan(&r.State, &r.Path, &r.Size, &r.Provider, &r.Source, &cands, &links, &r.Note, &tried)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	_ = json.Unmarshal([]byte(cands), &r.Candidates)
	_ = json.Unmarshal([]byte(links), &r.Links)
	r.TriedAt, _ = time.Parse(database.TimeLayout, tried)
	return r, true, nil
}

func writeThemeRow(ctx context.Context, st *database.Store, titleID int64, r themeRow) error {
	cands, err := json.Marshal(nonNilCandidates(r.Candidates))
	if err != nil {
		return err
	}
	links, err := json.Marshal(nonNilLinks(r.Links))
	if err != nil {
		return err
	}
	return st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO theme_songs (title_id, state, path, size, provider, source_url, candidates, links, note, tried_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (title_id) DO UPDATE SET state = excluded.state, path = excluded.path, size = excluded.size,
			provider = excluded.provider, source_url = excluded.source_url, candidates = excluded.candidates,
			links = excluded.links, note = excluded.note, tried_at = excluded.tried_at`,
			titleID, r.State, r.Path, r.Size, r.Provider, r.Source, string(cands), string(links), r.Note, database.FormatTime(time.Now().UTC()))
		return err
	})
}

// claimThemeRow marks a title as queued unless it has a row already, and
// says whether it did: a title is looked up after its first import only.
func claimThemeRow(ctx context.Context, st *database.Store, titleID int64) (bool, error) {
	var n int64
	err := st.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO theme_songs (title_id, state, tried_at) VALUES (?, 'queued', ?)
			ON CONFLICT (title_id) DO NOTHING`, titleID, database.FormatTime(time.Now().UTC()))
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n == 1, err
}

// dropQueuedTheme forgets a queued row whose look did not happen, so a
// later import or Fill missing themes may queue the title again.
func dropQueuedTheme(ctx context.Context, st *database.Store, titleID int64) error {
	return st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM theme_songs WHERE title_id = ? AND state = 'queued'", titleID)
		return err
	})
}

// themeStates answers each looked-at title's state.
func themeStates(ctx context.Context, db database.Lister) (map[int64]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT title_id, state FROM theme_songs")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var state string
		if err := rows.Scan(&id, &state); err != nil {
			return nil, err
		}
		out[id] = state
	}
	return out, rows.Err()
}

func nonNilCandidates(c []ThemeCandidate) []ThemeCandidate {
	if c == nil {
		return []ThemeCandidate{}
	}
	return c
}

func nonNilLinks(l []ThemeLink) []ThemeLink {
	if l == nil {
		return []ThemeLink{}
	}
	return l
}
