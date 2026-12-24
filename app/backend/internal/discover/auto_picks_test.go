package discover

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
	engine "github.com/HolyArrs/holyarrs/app/backend/internal/suggest"
)

type autoPicksTestMeta struct {
	metadata.Provider
	movies map[string]metadata.Movie
}

func (m autoPicksTestMeta) Movie(_ context.Context, id string) (metadata.Movie, error) {
	if mv, ok := m.movies[id]; ok {
		return mv, nil
	}
	return metadata.Movie{IDs: map[string]string{"tmdb": id}, Name: "Movie " + id, Year: 2025}, nil
}

func setupAutoPicksTest(t *testing.T) (*Handlers, int64, *time.Time) {
	t.Helper()
	st, err := database.Open(t.TempDir()+"/test.db", database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	var userID, serverID, movieID int64
	err = st.Write(context.Background(), func(tx *sql.Tx) error {
		ts := now.Format(time.RFC3339)
		sys := `{"kind":"system"}`
		res, err := tx.Exec(`INSERT INTO users (created_at, created_by, updated_at, updated_by, name, role, perms, state, password_hash) VALUES (?, ?, ?, ?, 'ana', 'owner', '["ask","auto_approve"]', 'active', '')`, ts, sys, ts, sys)
		if err != nil {
			return err
		}
		userID, _ = res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO media_servers (created_at, created_by, updated_at, updated_by, name, kind, url) VALUES (?, ?, ?, ?, 'Silo', 'silo', 'http://silo.local')`, ts, sys, ts, sys)
		if err != nil {
			return err
		}
		serverID, _ = res.LastInsertId()
		if _, err := tx.Exec(`INSERT INTO user_links (user_id, provider, external_id, created_at) VALUES (?, 'silo', 'ana-silo', ?)`, userID, ts); err != nil {
			return err
		}
		res, err = tx.Exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, source_ids, metadata_source, why_added, state) VALUES (?, ?, ?, ?, 'movie', 'Watched Seed', 'watched seed', '{"tmdb":"999"}', 'tmdb', 'by_hand', 'active')`, ts, sys, ts, sys)
		if err != nil {
			return err
		}
		movieID, _ = res.LastInsertId()
		if err := database.PutSetting(tx, "links", "watch_history", "on", domain.System, now); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO watch_state (media_server_id, account_key, account_name, title_id, kind, season, episode, plays, last_watched_at, read_at)
			VALUES (?, 'ana-silo', 'ana', ?, 'movie', 0, 0, 1, '2026-05-02T10:00:00Z', ?)`, serverID, movieID, ts)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	md := autoPicksTestMeta{movies: map[string]metadata.Movie{
		"101": {IDs: map[string]string{"tmdb": "101"}, Name: "Good Pick", Year: 2025},
		"102": {IDs: map[string]string{"tmdb": "102"}, Name: "Second Pick", Year: 2025},
		"103": {IDs: map[string]string{"tmdb": "103"}, Name: "Hidden Pick", Year: 2025},
		"104": {IDs: map[string]string{"tmdb": "104"}, Name: "Low Vote Pick", Year: 2025},
		"105": {IDs: map[string]string{"tmdb": "105"}, Name: "Never Add Pick", Year: 2025},
		"106": {IDs: map[string]string{"tmdb": "106"}, Name: "Turned Down Pick", Year: 2025},
	}}
	lib := &library.Service{Store: st}
	asks := &requests.Service{Store: st, Library: lib, Metadata: md}
	exp := &Explore{
		Store: func() *database.Store { return st },
		Clock: func() time.Time { return now },
	}
	pool := engine.Pool{
		Version: engine.PoolVersion,
		Date:    engine.Day(now),
		Built:   now,
		Switch:  "all",
		Rows: []engine.Row{{
			ID:   "top_picks",
			Type: engine.TypeTopPicks,
			Items: []engine.Item{
				{TMDBID: "103", Kind: "movie", Name: "Hidden Pick", Vote: 8.5, Votes: 500},
				{TMDBID: "104", Kind: "movie", Name: "Low Vote Pick", Vote: 8.5, Votes: 10},
				{TMDBID: "105", Kind: "movie", Name: "Never Add Pick", Vote: 8.5, Votes: 500},
				{TMDBID: "106", Kind: "movie", Name: "Turned Down Pick", Vote: 8.5, Votes: 500},
				{TMDBID: "101", Kind: "movie", Name: "Good Pick", Vote: 8.1, Votes: 300},
				{TMDBID: "102", Kind: "movie", Name: "Second Pick", Vote: 7.9, Votes: 250},
			},
		}},
	}
	rawPool, err := json.Marshal(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO explore_pool (member_id, type_switch, day, built_at, pool, stale) VALUES (?, 'all', ?, ?, ?, 0)`,
			userID, pool.Date, now.Format(time.RFC3339), string(rawPool))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h := &Handlers{Deps: Deps{
		Store:   st,
		Asks:    asks,
		Explore: exp,
		UserID:  func(*http.Request) int64 { return userID },
		Actor:   func(*http.Request) domain.Actor { return domain.Actor{Kind: "user", ID: userID} },
	}}
	return h, userID, &now
}

func TestAutoPicksWatchGateAndFilters(t *testing.T) {
	h, userID, now := setupAutoPicksTest(t)
	ctx := context.Background()

	// Seed hidden, never_add, and turned_down asks.
	if _, _, err := insertHide(ctx, h.Store, Hide{Kind: "movie", TMDBID: "103", Name: "Hidden Pick", UserID: userID}, domain.System); err != nil {
		t.Fatal(err)
	}
	err := h.Store.Write(ctx, func(tx *sql.Tx) error {
		ts := now.Format(time.RFC3339)
		sys := `{"kind":"system"}`
		if _, err := tx.Exec(`INSERT INTO never_add (created_at, created_by, updated_at, updated_by, kind, source_ids, name) VALUES (?, ?, ?, ?, 'movie', '{"tmdb":"105"}', 'Never Add Pick')`, ts, sys, ts, sys); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO asks (created_at, created_by, updated_at, updated_by, kind, tmdb_id, ref, source_ids, name, state, asked_by, asked_at)
			VALUES (?, ?, ?, ?, 'movie', '106', 'tmdb:106', '{"tmdb":"106"}', 'Turned Down Pick', 'turned_down', ?, ?)`, ts, sys, ts, sys, userID, ts)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Disabled by default.
	res, err := h.RunAutoPicks(ctx, userID, false)
	if err != nil || res.Outcome != "disabled" {
		t.Fatalf("expected disabled, got outcome=%q err=%v", res.Outcome, err)
	}

	// Enable with max_per_run=1, min_rating=7.0, min_votes=100.
	cfg := DefaultAutoPicksSettings()
	cfg.Enabled = true
	cfg.MaxPerRun = 1
	if _, err := saveAutoPicksSettings(ctx, h.Store, userID, cfg, domain.System, *now); err != nil {
		t.Fatal(err)
	}

	// First run fires on the existing Silo watch and skips 103/104/105/106, picking 101.
	res, err = h.RunAutoPicks(ctx, userID, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != "requested" || len(res.Requested) != 1 || res.Requested[0] != "Good Pick" {
		t.Fatalf("unexpected first run: %+v", res)
	}
	if res.Skipped != 4 {
		t.Fatalf("expected 4 skipped, got %d", res.Skipped)
	}

	// Advance clock past EveryHours, with NO new watch -> must skip.
	*now = now.Add(25 * time.Hour)
	res, err = h.RunAutoPicks(ctx, userID, false)
	if err != nil || res.Outcome != "skipped_no_new_watch" {
		t.Fatalf("expected skipped_no_new_watch, got %+v err=%v", res, err)
	}

	// Updating settings must NOT clobber LastWatchAt.
	cfg.MaxPerRun = 2
	if _, err := saveAutoPicksSettings(ctx, h.Store, userID, cfg, domain.System, *now); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(25 * time.Hour)
	res, err = h.RunAutoPicks(ctx, userID, false)
	if err != nil || res.Outcome != "skipped_no_new_watch" {
		t.Fatalf("settings update reset watch gate: %+v err=%v", res, err)
	}

	// Record a newer same-day watch -> must fire and request 102 (skipping already-asked 101).
	err = h.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE watch_state SET last_watched_at = '2026-05-02T11:30:00Z' WHERE account_key = 'ana-silo'`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(25 * time.Hour)
	res, err = h.RunAutoPicks(ctx, userID, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != "requested" || len(res.Requested) != 1 || res.Requested[0] != "Second Pick" {
		t.Fatalf("expected Second Pick after new watch, got %+v", res)
	}
}

func TestAutoPicksRoutes(t *testing.T) {
	h, _, _ := setupAutoPicksTest(t)
	mux := http.NewServeMux()
	h.AutoPicksRoutes(mux)

	body, _ := json.Marshal(AutoPicksSettings{Enabled: true, MaxPerRun: 99, Kinds: "bogus", MinRating: 15, EveryHours: 500})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/explore/auto-picks", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT status=%d body=%s", w.Code, w.Body.String())
	}
	var view AutoPicksView
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Settings.MaxPerRun != 10 || view.Settings.Kinds != "both" || view.Settings.MinRating != 10 || view.Settings.EveryHours != 168 {
		t.Fatalf("unexpected clamped settings: %+v", view.Settings)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/explore/auto-picks", nil)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET status=%d", w.Code)
	}

	// Unauthenticated requests return 401.
	h.UserID = func(*http.Request) int64 { return 0 }
	req = httptest.NewRequest(http.MethodGet, "/api/v1/explore/auto-picks", nil)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauth GET status=%d, want 401", w.Code)
	}
}
