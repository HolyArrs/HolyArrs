package health

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFoldersProbeTimeoutIsolatesHungMount(t *testing.T) {
	w := newWorld(t)
	hungDir := t.TempDir()
	w.exec(t, "INSERT INTO library_folders (created_at, created_by, updated_at, updated_by, path, kind, label, health, same_disk_as) VALUES ('2026-10-01T00:00:00Z', '{}', '2026-10-01T00:00:00Z', '{}', ?, 'movie', 'Slow', 'ok', '[]')", hungDir)

	unblock := make(chan struct{})
	t.Cleanup(func() { close(unblock) })
	w.e.FolderTimeout = 80 * time.Millisecond
	w.e.statFolder = func(path string) (os.FileInfo, error) {
		if path == hungDir {
			<-unblock
		}
		return os.Stat(path)
	}

	start := time.Now()
	rs, err := w.e.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("Check took %v, expected < 500ms", elapsed)
	}

	var keys []string
	byKey := map[string]Result{}
	for _, r := range rs {
		if r.Kind == "library_folder" || r.Kind == "disk_space" {
			keys = append(keys, r.Key)
		}
		byKey[r.Key] = r
	}
	// Original lfs order (id 1 healthy, id 2 hung) with no disk_space for hung folder.
	wantOrder := "library_folder:1,disk_space:1,library_folder:2"
	if got := strings.Join(keys, ","); got != wantOrder {
		t.Fatalf("folder result keys = %s, want %s", got, wantOrder)
	}
	if got := byKey["library_folder:1"]; got.State != OK {
		t.Fatalf("healthy folder = %+v, want OK", got)
	}
	if got := byKey["disk_space:1"]; got.State != OK {
		t.Fatalf("healthy disk_space = %+v, want OK", got)
	}
	if got := byKey["library_folder:2"]; got.State != Warning || !strings.Contains(got.Message, "did not answer in time") {
		t.Fatalf("hung folder = %+v, want Warning mentioning timeout", got)
	}
}
