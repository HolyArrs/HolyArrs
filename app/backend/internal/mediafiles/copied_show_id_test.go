package mediafiles

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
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
				VALUES ('now', 'test', 'now', 'test', ?, 'x', 'x', 'tmdb', ?, 'TV-Y', 'by_hand')`, c.kind, c.ids)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if r, ok := h.LibraryRating(ctx, c.kind, c.ids[9:10]); ok != c.found || c.found && r != "TV-Y" {
			t.Errorf("%s %s: %q %v", c.kind, c.ids, r, ok)
		}
	}
}
