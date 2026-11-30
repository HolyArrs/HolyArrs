package downloads

import (
	"context"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A Downloader that stopped answering is read once, then left alone until its
// rest is over: one failure, not one per tick (#807).
func TestSyncLeavesARestingDownloaderAlone(t *testing.T) {
	w, m := setup(t)
	ctx := context.Background()
	id := w.addDownloader(t, &domain.Downloader{Name: "Down", Adapter: "qbittorrent", Protocol: "torrent", URL: "http://127.0.0.1:1", Priority: 5, AllowLocal: true})
	w.oldRow(t, id, "abc", "downloading")
	for i := 0; i < 4; i++ {
		n, _ := m.SyncOnce(ctx)
		if n == 0 {
			t.Fatalf("tick %d: the row stopped counting as active", i)
		}
		if d := w.downloader(t, id); d.FailCount != 1 {
			t.Fatalf("tick %d: fail count %d, want 1", i, d.FailCount)
		}
	}
	w.advance(2 * 60e9)
	_, _ = m.SyncOnce(ctx)
	if d := w.downloader(t, id); d.FailCount != 2 {
		t.Fatalf("after the rest: fail count %d, want 2", d.FailCount)
	}
}
