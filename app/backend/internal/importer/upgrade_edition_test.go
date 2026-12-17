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

const editionDiffersWhy = "the new edition differs from the copy in place; choose another Version"

// upgradeOverEdition imports a plain 1080p file over a 720p copy whose name gave it an edition, into a Version that asks for no edition.
func upgradeOverEdition(t *testing.T, oldEdition string) (*mediafiles.Import, mediafiles.File) {
	t.Helper()
	w, _, oldID := upgradeWorld(t, "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS",
		"Dune.Part.Two.2024.720p.HDTV.x264-OTHER")
	ctx := context.Background()
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE files SET media_info = json_object('edition', ?, 'edition_source', 'name') WHERE id = ?`, oldEdition, oldID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	imp, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var old mediafiles.File
	if err := database.Get(ctx, w.s.Read(), "files", oldID, &old); err != nil {
		t.Fatal(err)
	}
	return imp, old
}

// A remaster is the same cut, so an upgrade without the word replaces it without asking.
func TestUpgradeReplacesARemasterOfTheSameCut(t *testing.T) {
	imp, old := upgradeOverEdition(t, "Remastered")
	if imp.State != "done" || old.State != "replaced" {
		t.Fatalf("import %s, old copy %s, why %v", imp.State, old.State, imp.Plan[0].Why)
	}
}

// A named cut still keeps a file that does not say it is the same cut.
func TestUpgradeKeepsAnotherCut(t *testing.T) {
	for _, edition := range []string{"Directors Cut", "Extended", "IMAX"} {
		imp, old := upgradeOverEdition(t, edition)
		if imp.State == "done" || old.State != "present" || !slices.Contains(imp.Plan[0].Why, editionDiffersWhy) {
			t.Fatalf("%s: import %s, old copy %s, why %v", edition, imp.State, old.State, imp.Plan[0].Why)
		}
	}
}
