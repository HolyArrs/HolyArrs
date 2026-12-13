package shows

import (
	"context"
	"database/sql"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// #1990: each episode says how many its season lists and how many of them
// have a file, whatever days are in view.
func TestCalendarSeasonCounts(t *testing.T) {
	svc, s, _, _ := addShowService(t)
	ctx := context.Background()
	addShowFolder(t, s)
	id, _, err := svc.AddShow(ctx, "tmdb:100", ShowAddOptions{}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var total int
	if err := s.Read().QueryRowContext(ctx, `SELECT count(*) FROM items WHERE title_id = ? AND kind = 'episode' AND dropped_at IS NULL AND json_extract(numbers, '$.season') = 2`, id).Scan(&total); err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	counts := func(wantHave int) {
		t.Helper()
		es, err := library.Calendar(ctx, s.Read(), from, from.AddDate(0, 0, 1), library.CalendarShows)
		if err != nil || len(es) != 1 {
			t.Fatalf("%+v %v", es, err)
		}
		if es[0].SeasonTotal != total || es[0].SeasonHave != wantHave || total < 2 {
			t.Fatalf("season total %d have %d, want %d and %d", es[0].SeasonTotal, es[0].SeasonHave, total, wantHave)
		}
	}
	counts(0)
	err = s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, size, added_at, quality, languages, media_info, origin, placed_by, role, state, slot_ids)
			SELECT '2026-01-01T00:00:00Z', '{"kind":"system"}', '2026-01-01T00:00:00Z', '{"kind":"system"}', id, 'a.mkv', 1, '2026-01-01T00:00:00Z', '{}', '[]', '{}', 'imported', 'move', 'main', 'present', '[]'
			FROM versions WHERE title_id = ? AND is_main = 1`, id)
		if err != nil {
			return err
		}
		file, err := res.LastInsertId()
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE slots SET file_id = ? WHERE item_id = (SELECT id FROM items WHERE title_id = ? AND json_extract(numbers, '$.season') = 2 ORDER BY id DESC LIMIT 1)`, file, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	counts(1)
}
