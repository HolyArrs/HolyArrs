package mediafiles

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func TestTitleKindsOf(t *testing.T) {
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	if got, err := TitleKindsOf(ctx, st.Read(), nil); err != nil || len(got) != 0 {
		t.Fatalf("TitleKindsOf(nil) = (%v, %v), want empty", got, err)
	}

	var movieID, showID, removedID int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		mk := func(kind, name, state string) (int64, error) {
			return database.Insert(tx, "titles", &Title{
				Kind: kind, Name: name, SortName: name, Aliases: []string{}, SourceIDs: map[string]string{},
				MetadataSource: "local", NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none",
				WhyAdded: "by_hand", Artwork: []string{}, State: state, Status: "released", MusicTypes: []string{},
			}, database.System)
		}
		var err error
		if movieID, err = mk("movie", "M", "active"); err != nil {
			return err
		}
		if showID, err = mk("show", "S", "active"); err != nil {
			return err
		}
		removedID, err = mk("movie", "R", "removed")
		return err
	}); err != nil {
		t.Fatalf("seed titles: %v", err)
	}

	got, err := TitleKindsOf(ctx, st.Read(), []int64{movieID, removedID})
	if err != nil {
		t.Fatalf("TitleKindsOf: %v", err)
	}
	if len(got) != 1 || got[movieID] != "movie" {
		t.Fatalf("TitleKindsOf = %v, want map[%d:movie]", got, movieID)
	}
	if _, ok := got[showID]; ok {
		t.Fatalf("unexpected showID %d in %v", showID, got)
	}
}
