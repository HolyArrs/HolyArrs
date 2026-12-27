package importer

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// #3007: an edition tag's own wording is the cut a release names, and another
// cut never is.
func TestEditionKeyWording(t *testing.T) {
	for _, same := range [][2]string{
		{"Extended Edition", "Extended"}, {"Extended Cut", "Extended"}, {"The Extended Version", "Extended"}, {"The Final Cut", "Final Cut"},
		{"Director’s Cut", "Directors Cut"}, {"DirectorsCut", "Director's Cut"}, {"Director´s Cut", "Directors Cut"}, {"Criterion Collection", "Criterion"}, {"IMAX Enhanced", "IMAX"},
		{"Remastered Extended", "Extended Remastered"}, {"Final.Cut", "Final Cut"}, {"Édition Spéciale", "édition spéciale"},
	} {
		if EditionKey(same[0]) != EditionKey(same[1]) {
			t.Errorf("%q is not %q: %q %q", same[0], same[1], EditionKey(same[0]), EditionKey(same[1]))
		}
	}
	for _, other := range [][2]string{
		{"Ultimate Extended Edition", "Extended"}, {"Director's Edition", "Director's Cut"}, {"Final Cut", "Director's Cut"},
		{"Special Edition", "Theatrical"}, {"The Cut", "The Edition"}, {"Workprint", ""}, {"25th Anniversary", "50th Anniversary"},
	} {
		if EditionKey(other[0]) == EditionKey(other[1]) {
			t.Errorf("%q is taken for %q", other[0], other[1])
		}
	}
	for name, cut := range map[string]string{
		"Theatrical Cut": "", "Remastered Edition": "", "4K Restoration": "", "4K": "", "2160p HDR": "", "Criterion Collection": "",
		"25th Anniversary Edition": "anniversary", "Extended Remastered": "extended", "Workprint": "workprint", "Special Extended Edition": "extended special",
		"4K Remaster": "", "Original Theatrical Release": "", "4K Dolby Vision": "", "UHD Blu-ray": "", "WEB-DL": "", "Ultra HD Atmos": "", "The Cut": "thecut", "3D": "3d",
	} {
		if got := CutKey(name); got != cut {
			t.Errorf("CutKey(%q) = %q, want %q", name, got, cut)
		}
	}
}

// #3007: a tag in any letter case is the one the writer replaces or keeps.
func TestEditionFileNameKeepsOneTag(t *testing.T) {
	for _, c := range [][3]string{
		{"Heat (1995) {Edition-Final Cut}.mkv", "Final Cut", "Heat (1995) {Edition-Final Cut}.mkv"},
		{"Heat (1995) {Edition-Theatrical}.mkv", "Final Cut", "Heat (1995) {edition-Final Cut}.mkv"},
		{"Heat (1995) {edition-A} {edition-B}.mkv", "Final Cut", "Heat (1995) {edition-Final Cut}.mkv"},
	} {
		if got := EditionFileName(c[0], c[1]); got != c[2] {
			t.Errorf("%q + %q = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// #3007: a copy added before its tag was read (stored "") is not replaced by
// another cut before the next rescan, and one whose tag names no cut or the
// same cut still gets better files.
func TestUpgradeReadsTheTagOfAnOldCopy(t *testing.T) {
	for _, c := range []struct {
		tag, release string
		replaced     bool
	}{
		{"Final Cut", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", false},
		{"Final Cut", "Dune.Part.Two.2024.Final.Cut.1080p.WEB.H264-HOLYARRS", true},
		{"4K Restoration", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", true},
		{"Extended Remastered", "Dune.Part.Two.2024.Extended.Remastered.1080p.WEB.H264-HOLYARRS", true},
		{"Extended Remastered", "Dune.Part.Two.2024.Remastered.1080p.WEB.H264-HOLYARRS", false},
		{"Collector's Edition", "Dune.Part.Two.2024.Collectors.Edition.1080p.WEB.H264-HOLYARRS", true},
		{"Collector's Edition", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", false},
		{"Dolby Vision", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", true},
	} {
		w, _, oldID := upgradeWorld(t, c.release, c.release, "Dune.Part.Two.2024.720p.HDTV.x264-OTHER")
		ctx := context.Background()
		if err := w.s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(`UPDATE files SET media_info = json_object('edition', '', 'edition_source', 'unknown'),
				relative_path = replace(relative_path, '.mkv', ' {edition-' || ? || '}.mkv') WHERE id = ?`, c.tag, oldID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		imp, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		if refused := slices.Contains(imp.Plan[0].Why, editionDiffersWhy); refused == c.replaced {
			t.Errorf("%s over {edition-%s}: %s %v", c.release, c.tag, imp.State, imp.Plan[0].Why)
		}
		var old mediafiles.File
		if err := database.Get(ctx, w.s.Read(), "files", oldID, &old); err != nil {
			t.Fatal(err)
		}
		if !c.replaced && old.State != "present" {
			t.Errorf("{edition-%s}: old copy is %s", c.tag, old.State)
		}
	}
}
