package library

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// Deleting a season of a chosen episode order, with files on disk and a
// running download: the preview names and counts that season's episodes, and
// only their files go.
func TestDeleteOrderSeasonWithFiles(t *testing.T) {
	ctx := context.Background()
	w, sh := seasonWorld(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if err := w.s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE titles SET episode_group_id = 'g1' WHERE id = ?", sh.id)
	exec(`UPDATE items SET numbers = json_set(numbers, '$.alt_season', 1, '$.alt_episode', 1) WHERE title_id = ? AND json_extract(numbers, '$.episode') = 1`, sh.id)
	exec(`UPDATE items SET numbers = json_set(numbers, '$.alt_season', 17, '$.alt_episode', 4 - json_extract(numbers, '$.episode')) WHERE title_id = ? AND json_extract(numbers, '$.episode') > 1`, sh.id)
	exec("INSERT INTO downloaders (id, created_at, created_by, updated_at, updated_by, name, adapter, protocol, url) VALUES (7, 'a', '{}', 'a', '{}', 'qb', 'qbittorrent', 'torrent', 'http://x')")
	exec("INSERT INTO downloads (id, created_at, created_by, updated_at, updated_by, downloader_id, external_id, progress, state, started_by, slot_ids) VALUES (900, 'a', '{}', 'a', '{}', 7, 'x', 0.5, 'downloading', '{}', json_array(?))",
		sh.files[1].SlotIDs[0])

	season := 17
	choice := RemoveChoice{DeleteFiles: true}
	p, err := w.svc.RemoveEpisodes(ctx, sh.id, RemoveScope{Season: &season}, choice, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Episodes, []string{"S17E01", "S17E02"}) || p.ActiveDownloads != 1 || len(p.Held) != 2 {
		t.Fatalf("preview: episodes %v, downloads %d, held %+v", p.Episodes, p.ActiveDownloads, p.Held)
	}
	for _, h := range p.Held {
		if len(h.Episodes) != 1 || !slices.Contains(p.Episodes, h.Episodes[0]) {
			t.Fatalf("a file named by TMDB's numbers: %+v", h)
		}
	}
	one := 1
	if other, err := w.svc.RemoveEpisodes(ctx, sh.id, RemoveScope{Season: &one}, choice, false, domain.System); err != nil || other.ActiveDownloads != 0 || !slices.Equal(other.Episodes, []string{"S01E01"}) {
		t.Fatalf("preview of order season 1: %+v %v", other, err)
	}

	if _, err := w.svc.RemoveEpisodes(ctx, sh.id, RemoveScope{Season: &season}, choice, true, domain.System); err != nil {
		t.Fatal(err)
	}
	w.checkEnded(t, sh.files[1])
	w.checkEnded(t, sh.files[2])
	if keep, filled, _ := w.episodeState(t, sh.files[0]); !keep || !filled || !w.exists(sh.files[0].RelativePath) || !w.seasonKept(t, sh.id) {
		t.Fatal("order season 1 was touched")
	}
}
