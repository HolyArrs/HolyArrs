package downloads

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestRunningOfAndLiveElsewhereUseExternalIDIndex(t *testing.T) {
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	assertPlan := func(name, query string, args ...any) {
		t.Helper()
		rows, err := st.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatalf("%s explain: %v", name, err)
		}
		var lines []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatalf("%s scan: %v", name, err)
			}
			lines = append(lines, detail)
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatalf("%s rows err: %v", name, err)
		}
		joined := strings.Join(lines, "\n")
		const want = "SEARCH downloads USING INDEX downloads_downloader_lower_external_id (downloader_id=? AND <expr>=?)"
		if !strings.Contains(joined, want) {
			t.Fatalf("%s expected %q, got:\n%s", name, want, joined)
		}
		if strings.Contains(joined, "SCAN downloads") {
			t.Fatalf("%s unexpectedly scanned downloads:\n%s", name, joined)
		}
	}

	hashLo := "0123456789abcdef0123456789abcdef01234567"
	hashHi := strings.ToUpper(hashLo)
	assertPlan("runningOfWhere", "SELECT id FROM downloads WHERE "+runningOfWhere, hashLo)
	assertPlan("liveElsewhereSQL", liveElsewhereSQL, hashLo, int64(1), int64(10), "[11]")

	var dr1, dr2 int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		dr1, err = database.Insert(tx, "downloaders", &domain.Downloader{
			Name: "Q1", Adapter: "qbittorrent", Protocol: "torrent",
			URL: "http://example.invalid", PathMap: []domain.PathMap{}, AfterImport: "leave", State: "ok",
		}, domain.System)
		if err != nil {
			return err
		}
		dr2, err = database.Insert(tx, "downloaders", &domain.Downloader{
			Name: "Q2", Adapter: "qbittorrent", Protocol: "torrent",
			URL: "http://example.invalid", PathMap: []domain.PathMap{}, AfterImport: "leave", State: "ok",
		}, domain.System)
		if err != nil {
			return err
		}
		srcID, err := database.Insert(tx, "sources", &domain.Source{
			Name: "S1", Format: "torznab", Protocol: "torrent",
			URL: "https://example.invalid", State: "enabled",
		}, domain.System)
		if err != nil {
			return err
		}
		relID, err := database.Insert(tx, "releases", &domain.Release{
			SourceID: srcID, Name: "Rel", Protocol: "torrent", Size: 100,
			FoundBy: "feed", InfoHash: &hashLo, State: "chosen",
		}, domain.System)
		if err != nil {
			return err
		}
		_, err = database.Insert(tx, "downloads", &domain.Download{
			DownloaderID: dr2, ReleaseID: &relID, ExternalID: hashHi,
			State: "downloading", SlotIDs: []int64{11},
		}, domain.System)
		return err
	}); err != nil {
		t.Fatalf("seed downloads: %v", err)
	}

	got, err := runningOf(ctx, st.Read(), hashLo)
	if err != nil || len(got) != 1 || got[0].DownloaderID != dr2 {
		t.Fatalf("runningOf = (%d rows, %v), want 1 row on downloader %d", len(got), err, dr2)
	}
	live, err := liveElsewhere(ctx, st.Read(), dr1, 10, []int64{11}, hashLo)
	if err != nil || !live {
		t.Fatalf("liveElsewhere = (%v, %v), want (true, nil)", live, err)
	}
	liveSame, err := liveElsewhere(ctx, st.Read(), dr2, 10, []int64{11}, hashLo)
	if err != nil || liveSame {
		t.Fatalf("liveElsewhere(same downloader) = (%v, %v), want (false, nil)", liveSame, err)
	}
}
