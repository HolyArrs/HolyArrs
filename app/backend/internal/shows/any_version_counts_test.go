package shows

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// twoVersions adds a show with a 4K Version, every episode aired and wanted
// in both.
func twoVersions(t *testing.T) (*Service, *database.Store, mediafiles.Title, int64, int64) {
	t.Helper()
	svc, s, _, _ := addShowService(t)
	ctx := context.Background()
	lf := addShowFolder(t, s)
	id, _, err := svc.AddShow(ctx, "tmdb:100", ShowAddOptions{Seasons: "all", NewSeasons: "none"}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	on := true
	uhd, err := library.AddVersion(ctx, s, id, library.VersionInput{Label: "4K", LibraryFolderID: lf.ID, KeepUpToDate: &on}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	write(t, s, "UPDATE items SET air_date = ?, keep_up_to_date = 1 WHERE title_id = ? AND kind = 'episode'", database.FormatTime(now.AddDate(0, -1, 0)), id)
	write(t, s, "UPDATE parts SET keep_up_to_date = 1 WHERE title_id = ?", id)
	write(t, s, "UPDATE titles SET keep_up_to_date = 1 WHERE id = ?", id)
	write(t, s, "UPDATE slots SET state = 'wanted' WHERE item_id IN (SELECT id FROM items WHERE title_id = ?)", id)
	var ti mediafiles.Title
	if err := mediafiles.LoadTitle(ctx, s.Read(), id, &ti); err != nil {
		t.Fatal(err)
	}
	var main int64
	if err := s.Read().QueryRow("SELECT id FROM versions WHERE title_id = ? AND is_main = 1", id).Scan(&main); err != nil {
		t.Fatal(err)
	}
	return svc, s, ti, main, uhd.ID
}

func write(t *testing.T, s *database.Store, query string, args ...any) {
	t.Helper()
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func hold(t *testing.T, s *database.Store, item, version int64) {
	t.Helper()
	write(t, s, "UPDATE slots SET state = 'in_library' WHERE item_id = ? AND version_id = ?", item, version)
	giveSlotFiles(t, s)
}

func TestSeasonsCountEpisodesInAnyVersion(t *testing.T) {
	_, s, ti, main, uhd := twoVersions(t)
	ctx := context.Background()
	ep := episodes(t, s, ti.ID)
	season1 := func() SeasonSummary {
		t.Helper()
		ss, err := Seasons(ctx, s.Read(), ti.ID, now)
		if err == nil {
			err = AddVersionCounts(ctx, s.Read(), ti, ss, now)
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range ss {
			if x.Number == 1 {
				return x
			}
		}
		t.Fatal("no season 1")
		return SeasonSummary{}
	}
	all := season1().Episodes
	check := func(step string, held, lacking int) {
		t.Helper()
		if x := season1(); x.InAnyVersion != held || x.InNoVersion != lacking {
			t.Fatalf("%s: in any %d, in none %d; want %d and %d", step, x.InAnyVersion, x.InNoVersion, held, lacking)
		}
	}
	check("nothing", 0, all)
	hold(t, s, ep["S01E01"].ItemID, main)
	hold(t, s, ep["S01E01"].ItemID, uhd)
	check("in both, counted once", 1, all-1)
	hold(t, s, ep["S01E02"].ItemID, uhd)
	check("split over two Versions", 2, all-2)
	write(t, s, "UPDATE files SET state = 'missing' WHERE id = (SELECT file_id FROM slots WHERE item_id = ? AND version_id = ?)", ep["S01E02"].ItemID, uhd)
	check("file gone from disk", 1, all-1)
	write(t, s, "UPDATE items SET air_date = ? WHERE id = ?", database.FormatTime(now.AddDate(0, 1, 0)), ep["S01E02"].ItemID)
	write(t, s, "UPDATE slots SET state = 'not_out_yet' WHERE item_id = ?", ep["S01E02"].ItemID)
	check("not out yet", 1, all-2)
	write(t, s, "DELETE FROM slots WHERE item_id = ? AND version_id = ?", ep["S01E02"].ItemID, main)
	check("not out yet, no Slot to say so", 1, all-2)
}

func TestWholeShowSearchLeavesOutEpisodesInAnyVersion(t *testing.T) {
	svc, s, ti, _, uhd := twoVersions(t)
	h := &SearchHandlers{Store: s, Queue: svc.Queue}
	search := func(everywhere bool) (jobs, narrowed int) {
		t.Helper()
		write(t, s, "DELETE FROM jobs WHERE kind = 'search_season'")
		rec := httptest.NewRecorder()
		h.Search(rec, httptest.NewRequest(http.MethodPost, "/", nil), ti, sources.TitleSearchIn{MissingEverywhere: everywhere})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status %d %s", rec.Code, rec.Body)
		}
		if err := s.Read().QueryRow("SELECT count(*), count(json_extract(params, '$.missing_everywhere')) FROM jobs WHERE kind = 'search_season'").Scan(&jobs, &narrowed); err != nil {
			t.Fatal(err)
		}
		return jobs, narrowed
	}
	ep := episodes(t, s, ti.ID)
	for _, e := range ep {
		hold(t, s, e.ItemID, uhd)
	}
	if n, _ := search(true); n != 0 {
		t.Fatalf("4K has every episode, yet %d season searches were queued", n)
	}
	if n, narrowed := search(false); n == 0 || narrowed != 0 {
		t.Fatalf("a plain search: %d jobs, %d narrowed", n, narrowed)
	}
	write(t, s, "UPDATE slots SET state = 'wanted', file_id = NULL WHERE item_id = ? AND version_id = ?", ep["S01E02"].ItemID, uhd)
	if n, narrowed := search(true); n != 2 || narrowed != 2 {
		t.Fatalf("S01E02 in no Version: %d jobs, %d narrowed; want season 1 for both", n, narrowed)
	}
}
