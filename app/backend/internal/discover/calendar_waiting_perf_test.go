package discover

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func TestWaitingEpisodesQueryPlanUsesTitlesTMDB(t *testing.T) {
	ctx := context.Background()
	st, err := database.Open(filepath.Join(t.TempDir(), "test.db"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	rows, err := st.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+waitingEpisodesSQL, int64(1))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(detail)
		plan.WriteByte('\n')
	}
	if !strings.Contains(plan.String(), "USING INDEX titles_tmdb") {
		t.Fatalf("expected titles_tmdb index in waitingEpisodesSQL plan, got:\n%s", plan.String())
	}
}

func TestWaitingEpisodesQueryParityWithUnaryPlus(t *testing.T) {
	ctx := context.Background()
	st, err := database.Open(filepath.Join(t.TempDir(), "test.db"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var uid int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO users (created_at, created_by, updated_at, updated_by, name, role, state, password_hash) VALUES ('2026-01-01T00:00:00Z','sys','2026-01-01T00:00:00Z','sys','Alice','owner','active','x')`)
		if err != nil {
			return err
		}
		uid, _ = res.LastInsertId()
		// One show already in library (trusted TMDB 100), one removed (200), one copied TMDB (300).
		for _, ti := range []*mediafiles.Title{
			{Kind: "show", GateDriver: "none", Name: "In Library", SortName: "in library", State: "active", Aliases: []string{}, Tags: []string{}, SourceIDs: map[string]string{"tmdb": "100"}, MetadataSource: "local", NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{}, WhyAdded: "by_hand", Artwork: []string{}, Status: "running"},
			{Kind: "show", GateDriver: "none", Name: "Removed Show", SortName: "removed show", State: "removed", Aliases: []string{}, Tags: []string{}, SourceIDs: map[string]string{"tmdb": "200"}, MetadataSource: "local", NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{}, WhyAdded: "by_hand", Artwork: []string{}, Status: "running"},
			{Kind: "show", GateDriver: "none", Name: "Copied TMDB", SortName: "copied tmdb", State: "active", Aliases: []string{}, Tags: []string{}, SourceIDs: map[string]string{"tmdb": "300", "tvdb": "300"}, MetadataSource: "local", NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{}, WhyAdded: "by_hand", Artwork: []string{}, Status: "running"},
		} {
			if _, err := database.Insert(tx, "titles", ti, domain.System); err != nil {
				return err
			}
		}
		for _, id := range []string{"100", "200", "300", "400"} {
			if _, err := tx.Exec(`INSERT INTO tmdb_follows (user_id, kind, tmdb_id, created_at) VALUES (?,'show',?,'2026-01-01T00:00:00Z')`, uid, id); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	rows, err := st.Read().QueryContext(ctx, waitingEpisodesSQL, uid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var tmdb, name string
		var id int64
		var etag sql.NullString
		if err := rows.Scan(&tmdb, &id, &name, &etag); err != nil {
			t.Fatal(err)
		}
		got = append(got, tmdb)
	}
	// 100 is active with trusted TMDB -> excluded. 200 (removed), 300 (copied TMDB), 400 (not in library) -> included.
	want := []string{"200", "300", "400"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func BenchmarkLibraryShelfQueryLoop(b *testing.B) {
	ctx := context.Background()
	st, err := database.Open(filepath.Join(b.TempDir(), "bench.db"), database.Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		for i := range 2000 {
			m := &mediafiles.Title{
				Kind:           "movie",
				GateDriver:     "none",
				Name:           fmt.Sprintf("Movie %d", i),
				SortName:       fmt.Sprintf("movie %d", i),
				State:          "active",
				Aliases:        []string{},
				Tags:           []string{},
				SourceIDs:      map[string]string{"tmdb": fmt.Sprintf("%d", i+1), "imdb": fmt.Sprintf("tt%07d", i+1)},
				MetadataSource: "local",
				NewPartsPolicy: "all",
				ReleaseGate:    "released",
				MusicTypes:     []string{},
				WhyAdded:       "by_hand",
				Artwork:        []string{},
				Status:         "released",
			}
			if _, err := database.Insert(tx, "titles", m, domain.System); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	h := &Handlers{Store: st}
	b.ReportAllocs()
	for b.Loop() {
		_, err := h.libraryShelf(ctx, metadata.View{}, nil, nil)
		if err != nil {
			b.Fatal(err)
		}
	}
}
