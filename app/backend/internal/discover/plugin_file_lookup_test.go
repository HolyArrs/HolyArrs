package discover

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A folder whose share is away: the answer comes without its files, a
// cancelled request returns at once, only a few looks stay behind however
// often it is asked for, and another folder is not held up.
func TestLookFilesShareAway(t *testing.T) {
	old := lookStall
	lookStall = 100 * time.Millisecond
	release := make(chan struct{})
	t.Cleanup(func() { close(release); lookStall = old })
	away, other := t.TempDir(), t.TempDir()
	var hung atomic.Int32
	hang := func(_, _ string) (string, string, bool) {
		hung.Add(1)
		<-release
		return "", "", false
	}
	files := []mediafiles.File{{ID: 1, RelativePath: "."}, {ID: 2, RelativePath: "."}}

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	for range 3 * lookersPerFolder {
		if res := lookFiles(context.Background(), away, "p", files, hang); len(res) != 0 {
			t.Fatalf("got %+v from a folder that is away", res)
		}
	}
	lookFiles(gone, away, "p", files, hang)
	if d := time.Since(start); d > 30*time.Second {
		t.Fatalf("took %s", d)
	}
	if n := hung.Load(); n > lookersPerFolder {
		t.Fatalf("%d looks left hanging; want at most %d", n, lookersPerFolder)
	}

	lookStall = 30 * time.Second
	ok := func(_, _ string) (string, string, bool) { return "TV", "a", true }
	if res := lookFiles(context.Background(), other, "p", files, ok); len(res) != 2 || res[0].pf == nil {
		t.Fatalf("other folder: %+v", res)
	}
	// Cancelled while waiting on the folder that is away.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start = time.Now()
	lookFiles(ctx, away, "p", files, hang)
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("a cancelled request waited %s", d)
	}
}

// A slow folder that keeps answering loses no file, also when the whole
// look takes longer than lookStall.
func TestLookFilesSlowKeepsAll(t *testing.T) {
	old := lookStall
	lookStall = time.Second
	t.Cleanup(func() { lookStall = old })
	root := t.TempDir()
	var files []mediafiles.File
	for i := range 8 {
		files = append(files, mediafiles.File{ID: int64(i), RelativePath: "."})
	}
	slow := func(_, _ string) (string, string, bool) { time.Sleep(200 * time.Millisecond); return "TV", "a", true }
	if res := lookFiles(context.Background(), root, "p", files, slow); len(res) != len(files) {
		t.Fatalf("%d of %d files", len(res), len(files))
	}
}
