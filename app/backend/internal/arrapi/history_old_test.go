package arrapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A download, an episode and a title are found in History however many newer
// Events there are, such as the renames of one bulk rename (#3839).
func TestHistoryFindsOldRowsPastTheCap(t *testing.T) {
	r := newPhoneRig(t)
	ctx := context.Background()
	title, items := r.show("Old Show", "1", true, 2, func(int) string { return "" })
	busy, _ := r.show("Busy Show", "2", true, 1, func(int) string { return "" })
	film := r.movie("Old Movie", "3", 1)
	s1 := r.slotOf(items[0])
	secret := r.exec(`INSERT INTO secrets (created_at, created_by, updated_at, updated_by, kind, value) VALUES (?, '{}', ?, '{}', 'downloader', 'x')`, pinStamp, pinStamp)
	dl := r.exec(`INSERT INTO downloaders (created_at, created_by, updated_at, updated_by, name, adapter, protocol, url, category_shows, secret_ref)
		VALUES (?, '{}', ?, '{}', 'InfiniDysk', 'sabnzbd', 'usenet', 'http://infinidysk:8080/sab/', 'tv', ?)`, pinStamp, pinStamp, secret)
	down := r.exec(`INSERT INTO downloads (created_at, created_by, updated_at, updated_by, downloader_id, slot_ids, external_id, progress, state, started_by)
		VALUES (?, '{}', ?, '{}', ?, ?, 'SABnzbd_nzo_old', 1, 'cleaned', '{}')`, pinStamp, pinStamp, dl, fmt.Sprintf("[%d]", s1))
	start := time.Now().UTC().Add(-48 * time.Hour)
	for i, kind := range []string{"download_sent", "import_done"} {
		e := &domain.Event{At: start.Add(time.Duration(i) * time.Minute), Kind: kind, TitleID: &title, SlotID: &s1, DownloadID: &down, Summary: kind, Data: map[string]any{}}
		if err := r.st.AddEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.st.AddEvent(ctx, &domain.Event{At: start, Kind: "download_sent", TitleID: &film, Summary: "Sent", Data: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.WriteEvents(ctx, func(tx *sql.Tx) error {
		for i := range historyMax {
			e := &domain.Event{At: start.Add(time.Hour + time.Duration(i)*time.Second), Kind: "download_sent", TitleID: &busy, Summary: "Sent", Data: map[string]any{}}
			if _, err := database.Insert(tx, "events", e, domain.System); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	type row struct {
		EpisodeID, SeriesID, MovieID int64
	}
	page := func(side, call string) []row {
		t.Helper()
		code, b := r.call(side, "GET", call, "")
		var p struct{ Records []row }
		if err := json.Unmarshal(b, &p); code != 200 || err != nil {
			t.Fatalf("%s: %d %s", call, code, b)
		}
		return p.Records
	}
	for _, c := range []struct {
		call string
		want int
	}{
		{"history?downloadId=sabnzbd_nzo_old&eventType=1", 1},
		{"history?downloadId=SABNZBD_NZO_OLD", 2},
		{fmt.Sprintf("history?episodeId=%d", items[0]), 2},
		{fmt.Sprintf("history?episodeId=%d", items[1]), 0},
		{fmt.Sprintf("history?downloadId=sabnzbd_nzo_old&episodeId=%d", items[1]), 0},
		{"history?downloadId=sabnzbd_nzo_none", 0},
		{"history?episodeId=999999", 0},
	} {
		got := page("sonarr", c.call)
		if len(got) != c.want {
			t.Errorf("%s: %d rows, want %d: %v", c.call, len(got), c.want, got)
		}
		for _, x := range got {
			if x.SeriesID != title || x.EpisodeID != items[0] {
				t.Errorf("%s: a row of another episode: %+v", c.call, x)
			}
		}
	}
	if got := page("sonarr", "history?pageSize=10"); len(got) != 10 || got[0].SeriesID != busy {
		t.Errorf("the unfiltered History: %v, want the 10 newest rows", got)
	}
	code, b := r.call("sonarr", "GET", fmt.Sprintf("history/series?seriesId=%d", title), "")
	var all []row
	if err := json.Unmarshal(b, &all); code != 200 || err != nil || len(all) != 2 {
		t.Errorf("history/series: %d, %d rows, want 2: %s", code, len(all), b)
	}
	if got := page("radarr", fmt.Sprintf("history?movieIds=%d", film)); len(got) != 1 || got[0].MovieID != film {
		t.Errorf("history of a movie: %v, want its one row", got)
	}
	code, b = r.call("radarr", "GET", fmt.Sprintf("history/movie?movieId=%d", film), "")
	all = nil
	if err := json.Unmarshal(b, &all); code != 200 || err != nil || len(all) != 1 {
		t.Errorf("history/movie: %d, %d rows, want 1: %s", code, len(all), b)
	}
}
