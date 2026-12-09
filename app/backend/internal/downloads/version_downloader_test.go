package downloads

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func setVersionDownloader(t *testing.T, w *world, downloaderID int64) {
	t.Helper()
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE versions SET downloader_id = ?
			WHERE id = (SELECT version_id FROM slots WHERE id = ?)`, downloaderID, w.slotID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGrabGoesToTheVersionsOwnDownloader(t *testing.T) {
	w, m := setup(t)
	lab := w.downloader(t, 1)
	pinned := w.addDownloader(t, &domain.Downloader{Name: "Version qBittorrent", Adapter: "qbittorrent", Protocol: "torrent", URL: lab.URL,
		Priority: 40, AllowLocal: true, Category: "holyarrs", CategoryMovies: "movies-4k"})
	setVersionDownloader(t, w, pinned)

	id, err := m.Grab(context.Background(), w.slotID, w.relID, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.download(t, id).DownloaderID; got != pinned {
		t.Fatalf("sent to Downloader %d, want Version's Downloader %d", got, pinned)
	}
	if len(w.fake.added) != 1 || w.fake.added[0]["category"] != "movies-4k" {
		t.Fatalf("sent with category %v, want the selected Downloader's movie category movies-4k", w.fake.added)
	}
}

func TestGrabDoesNotFallBackWhenTheVersionsDownloaderIsResting(t *testing.T) {
	w, m := setup(t)
	lab := w.downloader(t, 1)
	pinned := w.addDownloader(t, &domain.Downloader{Name: "Version qBittorrent", Adapter: "qbittorrent", Protocol: "torrent", URL: lab.URL, Priority: 40, AllowLocal: true})
	setVersionDownloader(t, w, pinned)
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE downloaders SET backoff_until = ? WHERE id = ?", database.FormatTime(time.Now().Add(time.Hour)), pinned)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Grab(context.Background(), w.slotID, w.relID, domain.System); err == nil {
		t.Fatal("Grab fell back while the Version's Downloader was resting")
	}
	if len(w.fake.added) != 0 {
		t.Fatalf("sent to another Downloader: %+v", w.fake.added)
	}
}

func TestVersionsDownloaderTakesPrecedenceOverSourcesDownloader(t *testing.T) {
	w, m := setup(t)
	lab := w.downloader(t, 1)
	sourcePinned := w.addDownloader(t, &domain.Downloader{Name: "Source qBittorrent", Adapter: "qbittorrent", Protocol: "torrent", URL: lab.URL, Priority: 40, AllowLocal: true})
	versionPinned := w.addDownloader(t, &domain.Downloader{Name: "Version qBittorrent", Adapter: "qbittorrent", Protocol: "torrent", URL: lab.URL, Priority: 45, AllowLocal: true})
	sendSourceTo(t, w, sourcePinned)
	setVersionDownloader(t, w, versionPinned)

	id, err := m.Grab(context.Background(), w.slotID, w.relID, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.download(t, id).DownloaderID; got != versionPinned {
		t.Fatalf("sent to Downloader %d, want Version's Downloader %d", got, versionPinned)
	}
}
