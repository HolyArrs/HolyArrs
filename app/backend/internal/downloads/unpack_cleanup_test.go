package downloads

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveSaidDropsKeptUnpackDir(t *testing.T) {
	w, m, id, _ := seededDownload(t, "qbittorrent", `{}`, Job{Detail: "uploading"})
	dlDir := t.TempDir()
	w.exec(t, `UPDATE downloads SET save_path = ? WHERE id = ?`, dlDir, id)
	unpackDir := filepath.Join(dlDir, fmt.Sprintf(".holyarrs-unpack-%d", id))
	if err := os.MkdirAll(filepath.Join(unpackDir, "set0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unpackDir, "set0", "movie.mkv"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Even when the torrent is left in the client without deleting its files,
	// HolyArrs' temporary .holyarrs-unpack-<id> folder is removed.
	if _, err := m.RemoveSaid(context.Background(), id, RemoveChoice{InClient: InClientLeave}, luis, "luis"); err != nil {
		t.Fatalf("RemoveSaid: %v", err)
	}
	if _, err := os.Stat(unpackDir); !os.IsNotExist(err) {
		t.Fatalf("expected unpack dir %s to be removed on RemoveSaid, stat err: %v", unpackDir, err)
	}
}
