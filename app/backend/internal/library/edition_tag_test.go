package library

import (
	"context"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// #3007: folder names and cut names read the tag, too.
func TestEditionTagFolderAndCutNames(t *testing.T) {
	for _, n := range []string{"Blade Runner {edition-Final Cut} (1982)", "Blade Runner (1982) {edition-Final Cut}", "Blade.Runner.(1982).{edition-Final.Cut}", "Blade Runner 1982 {edition-Final Cut}"} {
		if title, year := FolderName(n); title != "Blade Runner" || year != 1982 {
			t.Errorf("FolderName(%q) = %q %d", n, title, year)
		}
	}
	for in, want := range map[string]string{
		"Movie (1994) - {edition-Final Cut}":            "Final Cut",
		"Movie (1994) - Black and White {edition-Noir}": "Black and White",
		"Movie (1994) {edition-" + longEdition + "}":    "Other cut",
	} {
		if got := CutName(in); got != want {
			t.Errorf("CutName(%q) = %q, want %q", in, got, want)
		}
	}
}

const longEdition = "Extended Director's Cut Remastered in Black and White"

// #3007: an adopted copy gets the edition of its tag, and a rename keeps it.
func TestEditionTagAdoptedCopyKeepsItsName(t *testing.T) {
	for _, edition := range []string{"Final Cut", "Director's Cut", longEdition} {
		svc, s, lf, id := renameWorld(t)
		ctx := context.Background()
		v := versionsOf(t, s, id)[0]
		rel := v.FolderName + "/Dune - Part Two (2024) {edition-" + edition + "}.mkv"
		writeFile(t, filepath.Join(lf.Path, filepath.FromSlash(rel)), "video")
		f, err := svc.AdoptMovieCopy(ctx, id, v.ID, CopyAdoption{RelativePath: rel}, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.MediaInfo["edition"]; got != edition {
			t.Fatalf("edition %v, want %q", got, edition)
		}
		if err := mediafiles.PutNamingSettings(ctx, s, mediafiles.NamingSettings{FilePattern: "{title} ({year})", FolderPattern: mediafiles.DefaultFolderPattern,
			Colon: mediafiles.ColonSpaceDashSpace, Illegal: mediafiles.IllegalReplace, RenameOnImport: true}, domain.System); err != nil {
			t.Fatal(err)
		}
		steps, err := PlanRename(ctx, s.Read(), []int64{id})
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range steps {
			if st.Skip == "" && st.To != rel {
				t.Errorf("rename would change %q to %q", st.From, st.To)
			}
		}
	}
}
