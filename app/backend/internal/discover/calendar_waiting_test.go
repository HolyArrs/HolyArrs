package discover

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

type fakeShows struct{ calls int }

func (f *fakeShows) SearchShows(context.Context, string) ([]metadata.Show, error) { return nil, nil }
func (f *fakeShows) Show(_ context.Context, id string) (metadata.Show, error) {
	f.calls++
	in := time.Date(2031, 1, 10, 0, 0, 0, 0, time.UTC)
	return metadata.Show{Name: "Lantern", Year: 2030, Network: "Net", Episodes: []metadata.Episode{
		{Season: 1, Number: 1, Name: "Pilot", AirDay: "2031-01-10", AirDate: &in},
		{Season: 1, Number: 2, Name: "Later", AirDay: "2031-06-10"},
	}}, nil
}

// A show followed before it is in the Library still lists its episodes in
// the range on the viewer's calendar, and the source is asked once.
func TestCalendarListsFollowedShowNotInLibrary(t *testing.T) {
	t.Parallel()
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := database.Insert(tx, "users", &domain.User{Name: "luis", Role: "owner", State: "active"}, domain.System); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO tmdb_follows (user_id, kind, tmdb_id, created_at) VALUES (1, 'show', '777', '2026-01-01T00:00:00Z')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f := &fakeShows{}
	h := &Handlers{Deps: Deps{Store: st, ShowSource: func(string) (metadata.ShowProvider, error) { return f, nil }}}
	from, to := time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2031, 2, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		got := h.waitingEpisodes(context.Background(), from, to)
		if len(got) != 1 || got[0].Name != "Lantern" || got[0].TMDB != "777" || !got[0].Following || *got[0].Episode != 1 || got[0].AirDay != "2031-01-10" {
			t.Fatalf("round %d: %+v", i, got)
		}
	}
	if f.calls != 1 {
		t.Fatalf("source asked %d times", f.calls)
	}
}
