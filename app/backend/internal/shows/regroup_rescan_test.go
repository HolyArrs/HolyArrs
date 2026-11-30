package shows

import (
	"context"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// Choosing an episode order rescans the show's folder, so a file named by
// the order's numbers is linked at once (#1082).
func TestRegroupLinksFilesNamedByTheOrder(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	src := &fakeShows{}
	sh := trappedShow()
	src.set(sh, "tmdb:64485")
	ti := seedShow(t, s, sh, library.SeasonsAll)
	svc := showService(s, metadata.ShowSources{"tmdb": src})
	svc.EpisodeGroups = &fakeGroups{}
	var root string
	if err := s.Read().QueryRow("SELECT path FROM library_folders LIMIT 1").Scan(&root); err != nil {
		t.Fatal(err)
	}
	rel := filepath.ToSlash(filepath.Join("Lab Show", "Season 3", "Trapped.S03E03.1080p.WEB.H264-GRP.mkv"))
	writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), "the group's third episode")
	cut := trappedCut
	if _, err := svc.Edit(ctx, ti.ID, library.TitleChange{EpisodeGroupID: &cut}, false, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Regroup(ctx, ti.ID, nil, domain.System); err != nil {
		t.Fatal(err)
	}
	var slot int64
	err := s.Read().QueryRow("SELECT s.id FROM files f JOIN slots s ON s.file_id = f.id WHERE f.relative_path = ?", rel).Scan(&slot)
	if err != nil || slot != groupedRows(t, s, ti.ID)[4].Slot {
		t.Fatalf("file not linked to TMDB E4 (the order's S03E03): slot %d %v", slot, err)
	}
}
