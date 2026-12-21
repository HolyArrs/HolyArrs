package importer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestScanByHandSkipCallback(t *testing.T) {
	w := showSetup(t, []int{2})
	ctx := context.Background()
	drop := t.TempDir()
	skipFile := filepath.Join(drop, "skip-"+ep(1))
	keepFile := filepath.Join(drop, "keep-"+ep(2))
	write(t, skipFile, 2048)
	write(t, keepFile, 2048)
	if _, err := SaveWatchFolders(ctx, w.s, []string{drop}, domain.System); err != nil {
		t.Fatal(err)
	}
	im := &Importer{Store: w.s}
	var seen []string
	scan, err := im.scanByHand(ctx, drop, func(p string, _ os.FileInfo) bool {
		seen = append(seen, p)
		return p == skipFile
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 {
		t.Fatalf("expected skip callback to see 2 files, saw %d", len(seen))
	}
	if len(scan.Files) != 1 || scan.Files[0].Path != keepFile {
		t.Fatalf("expected only %s, got %+v", keepFile, scan.Files)
	}
}
