package mediafiles

import (
	"context"
	"database/sql"
	"maps"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// The age limit of a TMDB show is never read from a Library show that only
// carries its number as a copied id.
func TestLibraryRatingSkipsCopiedShowID(t *testing.T) {
	ctx := context.Background()
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	h := &Handlers{Deps: Deps{Store: st}}
	for _, c := range []struct {
		kind, ids string
		found     bool
	}{
		{"show", `{"tmdb":"1","tvdb":"1"}`, false},
		{"show", `{"tmdb":"2","tvmaze":"2","tvdb":"9"}`, false},
		{"show", `{"tmdb":"3","tvdb":"9"}`, true},
		{"show", `{"tmdb":"4"}`, true},
		{"movie", `{"tmdb":"5","tvdb":"5"}`, true},
	} {
		if err := st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, metadata_source, source_ids, rating, why_added)
				VALUES ('2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', ?, 'x', 'x', 'tmdb', ?, 'TV-Y', 'by_hand')`, c.kind, c.ids)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if r, ok := h.LibraryRating(ctx, c.kind, c.ids[9:10]); ok != c.found || c.found && r != "TV-Y" {
			t.Errorf("%s %s: %q %v", c.kind, c.ids, r, ok)
		}
		var ti Title
		if ok, err := TitleByTMDB(ctx, st.Read(), c.kind, c.ids[9:10], &ti); ok != c.found || err != nil {
			t.Errorf("title by id, %s %s: %v %v", c.kind, c.ids, ok, err)
		}
	}
}

// A looked-up show without a rating is not let through by the rating of the
// show its copied TMDB id names; its own rating counts.
func TestKidShowsCopiedID(t *testing.T) {
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	h := &Handlers{Deps: Deps{Store: st}}
	h.KeepRating("show", "7", "TV-Y")
	got := h.KidShows(context.Background(), metadata.View{Max: "PG"}, []metadata.Show{
		{Name: "copy", IDs: map[string]string{"tmdb": "7", "tvdb": "7"}},
		{Name: "tvmaze copy", IDs: map[string]string{"tmdb": "7", "tvmaze": "7"}},
		{Name: "copy, rated", Rating: "TV-Y", IDs: map[string]string{"tmdb": "7", "tvdb": "7"}},
		{Name: "real", IDs: map[string]string{"tmdb": "7", "tvdb": "8"}},
	})
	if len(got) != 2 || got[0].Name != "copy, rated" || got[1].Name != "real" {
		t.Fatalf("%+v", got)
	}
}

// A media server's title is matched by a movie's or show's ids, but never by a
// show's copied TMDB id.
func TestTitlesBySourceIDCopied(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	var movie, tvdb, maze int64
	err = s.Write(ctx, func(tx *sql.Tx) error {
		for _, c := range []struct {
			id   *int64
			kind string
			ids  map[string]string
		}{
			{&movie, "movie", map[string]string{"tmdb": "5", "tvdb": "5"}},
			{&tvdb, "show", map[string]string{"tmdb": "7", "tvdb": "7", "imdb": "tt7"}},
			{&maze, "show", map[string]string{"tmdb": "9", "tvmaze": "9"}},
		} {
			ti := &Title{Kind: c.kind, Name: "T", SortName: "t", MetadataSource: "tmdb", SourceIDs: c.ids, GateDriver: "none",
				NewPartsPolicy: "all", ReleaseGate: "released", WhyAdded: "by_hand", Status: "released", State: "active",
				Aliases: []string{}, MusicTypes: []string{}, Artwork: []string{}}
			if _, err := database.Insert(tx, "titles", ti, domain.System); err != nil {
				return err
			}
			*c.id = ti.ID
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := TitlesBySourceID(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"movie|tmdb:5": movie, "movie|tvdb:5": movie, "show|tvdb:7": tvdb, "show|imdb:tt7": tvdb, "show|tvmaze:9": maze}
	if !maps.Equal(got, want) {
		t.Fatalf("keys %v, want %v", got, want)
	}
}
