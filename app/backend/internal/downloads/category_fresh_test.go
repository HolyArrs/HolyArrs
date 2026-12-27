package downloads

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A Version's new category counts right away: the client kept in memory is made
// again, so Remove takes our torrents in the new and the old category and still
// no other app's (#3057).
func TestNewVersionCategoryCountsWithoutRestart(t *testing.T) {
	const oldHash, newHash, theirHash = delugeHash, "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"
	ctx := context.Background()
	w, m := setup(t)
	f := &fakeDeluge{connected: true, torrents: map[string]map[string]any{}}
	for hash, label := range map[string]string{oldHash: "movies-4k", newHash: "movies-uhd", theirHash: "another-app"} {
		f.torrents[hash] = fakeDelugeTorrent("Downloading", 25)
		f.torrents[hash]["label"] = label
	}
	u := startDeluge(t, f)
	secret := int64(1)
	m.FromVault = func(context.Context, int64) (string, error) { return f.password, nil }
	id := w.addDownloader(t, &domain.Downloader{Name: "Deluge", Adapter: "deluge", Protocol: "torrent", URL: u,
		SecretRef: &secret, AllowLocal: true, Writable: true, Category: "holyarrs"})
	exec := func(q string, args ...any) {
		t.Helper()
		if err := w.s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(hash string) error {
		t.Helper()
		var d domain.Downloader
		if err := database.Get(ctx, w.s.Read(), "downloaders", id, &d); err != nil {
			t.Fatal(err)
		}
		return m.ControlEngine(ctx, d, func(e Engine) error { return e.Remove(ctx, hash, false) })
	}

	exec("UPDATE versions SET category = 'movies-4k'")
	// Makes the client while the old name is the Version's.
	if err := remove(theirHash); err == nil {
		t.Fatal("removed another app's torrent")
	}
	// Our Download sent with the old name holds it on the Downloader.
	exec(`INSERT INTO downloads (downloader_id, release_id, external_id, state, category, started_by, created_at, updated_at, created_by, updated_by)
		VALUES (?, ?, ?, 'finished', 'movies-4k', '{}', datetime('now'), datetime('now'), '{}', '{}')`, id, w.relID, oldHash)
	exec("UPDATE versions SET category = 'movies-uhd'")

	for _, hash := range []string{newHash, oldHash} {
		if err := remove(hash); err != nil {
			t.Fatalf("our torrent %s: %v", hash, err)
		}
	}
	if err := remove(theirHash); err == nil {
		t.Fatal("removed another app's torrent")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.torrents[theirHash] == nil || len(f.removed) != 2 {
		t.Fatalf("removed %v", f.removed)
	}
}
