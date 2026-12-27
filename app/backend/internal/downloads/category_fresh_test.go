package downloads

import (
	"context"
	"database/sql"
	"errors"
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
	if f.torrents[theirHash] == nil || len(f.removed) != 2 {
		t.Fatalf("removed %v", f.removed)
	}
	// The same torrent back in the client, its Download failed or waiting for
	// its removal: after a restart the old name is in no Version and the
	// database has dropped it, but the torrent is still ours.
	f.torrents[oldHash] = fakeDelugeTorrent("Downloading", 25)
	f.torrents[oldHash]["label"] = "movies-4k"
	f.mu.Unlock()
	for _, state := range []string{"state = 'failed'", "state = 'cleaned', removal_pending = 1"} {
		exec("UPDATE downloads SET " + state)
		m.Forget(id)
		if err := remove(oldHash); err != nil {
			t.Fatalf("after a restart, %s: %v", state, err)
		}
		f.mu.Lock()
		f.torrents[oldHash] = fakeDelugeTorrent("Downloading", 25)
		f.torrents[oldHash]["label"] = "movies-4k"
		f.mu.Unlock()
	}
	// Gone for good: nothing of ours is left there.
	exec("UPDATE downloads SET state = 'cleaned', removal_pending = NULL")
	m.Forget(id)
	if err := remove(oldHash); err == nil {
		t.Fatal("removed a torrent in a category nothing of ours uses any more")
	}
	// Another app's name typed by mistake and put right at once: never sent to,
	// so the next new name leaves it out.
	exec("UPDATE versions SET category = 'another-app'")
	if err := remove(newHash); err != nil && !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	// Put back to the name it had, which adds nothing new.
	exec("UPDATE versions SET category = 'movies-uhd'")
	if err := remove(theirHash); err == nil {
		t.Fatal("removed another app's torrent after its name was typed by mistake")
	}
	// A removal still waiting keeps its old name through a new one, too.
	exec("UPDATE downloads SET state = 'cleaned', removal_pending = 0")
	exec("UPDATE versions SET category = 'movies-final'")
	if err := remove(oldHash); err != nil {
		t.Fatalf("removal waiting while the category changed: %v", err)
	}
}
