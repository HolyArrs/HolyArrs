package shows

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// twinShows finds another show of the same name and year first.
type twinShows struct{ metadata.ShowProvider }

func (w twinShows) SearchShows(ctx context.Context, q string) ([]metadata.Show, error) {
	shs, err := w.ShowProvider.SearchShows(ctx, q)
	twin := metadata.Show{Name: "Lab Show", Year: 2025, Source: "tmdb", IDs: map[string]string{"tmdb": "101"}}
	return append([]metadata.Show{twin}, shs...), err
}

// A second folder of a show: of two shows that fit, the one in the Library
// comes first; a show of another year is a guess and never counts as a copy.
func TestShowGuessIsNoCopy(t *testing.T) {
	svc, s, _, _ := addShowService(t)
	ctx := context.Background()
	main := addShowFolder(t, s)
	other, err := library.AddFolder(ctx, s, library.FolderInput{Path: t.TempDir(), Kind: "show", Label: "Drive 2"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(main.Path, "Lab Show (2025)", "Season 1", "Lab.Show.S01E01.mkv"), "a")
	for _, folder := range []string{"Lab Show (2025)", "Lab Show (2018)"} {
		writeFile(t, filepath.Join(other.Path, folder, "Season 1", "Lab.Show.S01E01.mkv"), "a")
	}
	if res, _ := svc.Adopt(ctx, main.ID, []library.AdoptChoice{{Folder: "Lab Show (2025)", ID: "tmdb:100"}}, domain.System); res[0].Error != "" {
		t.Fatal(res[0].Error)
	}
	twins := metadata.ShowSources{}
	for source, p := range svc.Shows {
		twins[source] = twinShows{p}
	}
	p, err := PlanShowAdoptFrom(ctx, s.Read(), twins, other.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if c := byFolder(p)["Lab Show (2025)"]; c.Status != "unsure" || c.Match == nil || c.Match.TMDB != "100" || c.TitleID != 0 {
		t.Errorf("two fit: %+v %+v", c.Status, c.Match)
	}
	p, err = PlanShowAdoptFrom(ctx, s.Read(), svc.Shows, other.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	got := byFolder(p)
	if c := got["Lab Show (2025)"]; c.Status != "version" {
		t.Errorf("sure: %+v", c.Status)
	}
	if c := got["Lab Show (2018)"]; c.Status != "unsure" || c.TitleID != 0 || c.Version != "" {
		t.Errorf("another year: %+v %+v", c.Status, c.Match)
	}
	// In the same Library folder a person says the guess is right: it is
	// remembered on the next scan.
	writeFile(t, filepath.Join(main.Path, "Lab Show (2018)", "Season 1", "Lab.Show.S01E01.mkv"), "a")
	again := func() library.AdoptCandidate {
		t.Helper()
		p, err := PlanShowAdoptFrom(ctx, s.Read(), svc.Shows, main.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		return byFolder(p)["Lab Show (2018)"]
	}
	// So is a folder with an id nobody knows.
	tagged := "Lab Show (2017) {tvdb-99999999}"
	writeFile(t, filepath.Join(main.Path, tagged, "Season 1", "Lab.Show.S01E01.mkv"), "a")
	if res, _ := svc.Adopt(ctx, main.ID, []library.AdoptChoice{{Folder: tagged, ID: "tmdb:100"}}, domain.System); !res[0].ExtraCopies {
		t.Fatalf("%+v", res)
	}
	if p, err := PlanShowAdoptFrom(ctx, s.Read(), svc.Shows, main.ID, ""); err != nil || byFolder(p)[tagged].Status != "in_library" {
		t.Errorf("tagged: %+v %v", byFolder(p)[tagged].Status, err)
	}
	if c := again(); c.Status != "unsure" {
		t.Errorf("before: %+v", c.Status)
	}
	if res, _ := svc.Adopt(ctx, main.ID, []library.AdoptChoice{{Folder: "Lab Show (2018)", ID: "tmdb:100"}}, domain.System); !res[0].ExtraCopies {
		t.Fatalf("%+v", res)
	}
	if c := again(); c.Status != "in_library" || c.TitleID == 0 {
		t.Errorf("after: %+v", c.Status)
	}
	// A folder without a video brings no copy either.
	if err := os.RemoveAll(filepath.Join(other.Path, "Lab Show (2025)", "Season 1")); err != nil {
		t.Fatal(err)
	}
	if p, err := PlanShowAdoptFrom(ctx, s.Read(), svc.Shows, other.ID, ""); err != nil || byFolder(p)["Lab Show (2025)"].Status != "in_library" {
		t.Errorf("empty: %+v %v", byFolder(p)["Lab Show (2025)"].Status, err)
	}
	if res, _ := svc.Adopt(ctx, other.ID, []library.AdoptChoice{{Folder: "Lab Show (2025)", ID: "tmdb:100"}}, domain.System); res[0].Error == "" {
		t.Errorf("empty: %+v", res[0])
	}
	// The move from Sonarr brings along a copy whose files are still missing.
	if res, _ := svc.Adopt(ctx, other.ID, []library.AdoptChoice{{Folder: "Lab Show (2025)", ID: "tmdb:100", FromMove: true}}, domain.System); res[0].Error != "" || res[0].TitleID == 0 {
		t.Errorf("move: %+v", res[0])
	}
}
