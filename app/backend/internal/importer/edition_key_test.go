package importer

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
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
		"Theatrical Cut": "", "Remastered Edition": "", "Criterion Collection": "", "Original Theatrical Cut": "", "Remastered (2019)": "",
		"25th Anniversary Edition": "anniversary", "Extended Remastered": "extended", "Ultimate Extended Edition": "extended",
		"4K Final Cut": "finalcut", "Workprint": "workprint", "The Rogue Cut": "rogue",
	} {
		if got := CutKey(name); got != cut {
			t.Errorf("CutKey(%q) = %q, want %q", name, got, cut)
		}
	}
	for name, cut := range map[string]bool{
		"Final Cut": true, "Ultimate Extended Edition": true, "Workprint": false, "": false, "Theatrical": false, "2019 Remaster": false,
		"4K": false, "DVD": false, "Dolby Vision": false, "UHD Blu-ray": false, "DTS-HD MA": false, "10bit H.265": false,
	} {
		if releasename.NamesCut(name) != cut {
			t.Errorf("NamesCut(%q) = %v", name, !cut)
		}
	}
	if !releasename.SameEdition("25th Anniversary Edition", "Anniversary") || !releasename.SameEdition("Theatrical Cut", "Theatrical") || releasename.SameEdition("Theatrical", "Remastered") || releasename.SameEdition("Final Cut", "Extended") {
		t.Error("SameEdition")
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
// another cut before the next rescan; one whose tag names no cut, or the same
// cut, still gets better files, and the new file keeps a named cut.
func TestUpgradeReadsTheTagOfAnOldCopy(t *testing.T) {
	const plain, r = "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", ".1080p.WEB.H264-HOLYARRS"
	for _, c := range []struct {
		tag, release, file, confirmed string
		replaced                      bool
		edition                       string
	}{
		{tag: "Final Cut", release: plain},
		{tag: "Final Cut", release: "Dune.Part.Two.2024.Final.Cut" + r, replaced: true, edition: "Final Cut"},
		{tag: "4K Restoration", release: plain, replaced: true},
		{tag: "Dolby Vision", release: plain, replaced: true},
		{tag: "2019 Remaster", release: plain, replaced: true},
		{tag: "Ultimate Edition", release: "Dune.Part.Two.2024.Ultimate.Edition.Remastered" + r, replaced: true, edition: "Remastered"},
		{tag: "Final Cut", release: "Dune.Part.Two.2024.Final.Cut.Remastered" + r, replaced: true, edition: "Final Cut"},
		{tag: "Extended Remastered", release: "Dune.Part.Two.2024.Extended.Remastered" + r, replaced: true, edition: "Extended Remastered"},
		{tag: "Extended Remastered", release: "Dune.Part.Two.2024.Remastered" + r},
		// The file, or a person, says another cut than the release name.
		{tag: "Extended", release: "Dune.Part.Two.2024.Extended.and.Theatrical" + r, file: "Dune.Part.Two.2024.Theatrical" + r},
		{tag: "Extended", release: "Dune.Part.Two.2024.Extended" + r, confirmed: "Theatrical"},
	} {
		if c.file == "" {
			c.file = c.release
		}
		w, _, oldID := upgradeWorld(t, c.file, c.release, "Dune.Part.Two.2024.720p.HDTV.x264-OTHER")
		ctx := context.Background()
		if err := w.s.Write(ctx, func(tx *sql.Tx) error {
			if _, err := tx.Exec("UPDATE downloads SET confirmed_edition = ? WHERE id = ?", c.confirmed, w.dlID); err != nil {
				return err
			}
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
		files, err := database.Select[mediafiles.File](ctx, w.s.Read(), "files", "id = ? OR origin = 'imported' AND id > ?", oldID, oldID)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if f.ID == oldID && !c.replaced && f.State != "present" {
				t.Errorf("{edition-%s}: old copy is %s", c.tag, f.State)
			}
			if got, _ := f.MediaInfo["edition"].(string); f.ID != oldID && got != c.edition {
				t.Errorf("%s over {edition-%s}: new file is %q", c.release, c.tag, got)
			}
		}
	}
}
