package sources

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A held pack is offered beside the files it would replace; episodes it waits
// for without a file count for nothing.
func TestHeldBetter_PackBesideTheFilesItReplaces(t *testing.T) {
	var feed string
	f, _ := heldPackShow(t, &feed)
	h := &Handlers{Store: f.s, Catalog: rigCatalog{}}
	var title mediafiles.Title
	if err := database.Get(t.Context(), f.s.Read(), "titles", f.titleID, &title); err != nil {
		t.Fatal(err)
	}

	got, err := h.heldBetter(t.Context(), title)
	if err != nil || len(got) != 0 {
		t.Fatalf("with no file: %+v %v", got, err)
	}

	exec(t, f.fixture, `INSERT INTO files (slot_ids, version_id, relative_path, size, added_at, quality, languages, media_info, origin, placed_by, role, state, created_at, updated_at, created_by, updated_by)
		VALUES ('[]', ?, 'S02/Copper.Valley.S02E01.720p.HDTV.x264-OXBOW.mkv', 700, '2020-01-01T00:00:00Z', '{}', '[]', '{}', 'imported', 'move', 'main', 'present', '2020-01-01T00:00:00Z', '2020-01-01T00:00:00Z', ?, ?)`, f.verID, actorText(domain.System), actorText(domain.System))
	exec(t, f.fixture, `UPDATE slots SET file_id = (SELECT max(id) FROM files) WHERE id = ?`, f.slots[heldPackEps[0]])

	got, err = h.heldBetter(t.Context(), title)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v %v", got, err)
	}
	row := got[0]
	if row.Release.Name != heldPack || row.SlotID != nil {
		t.Errorf("release %q, slot %v: want the pack, chosen for every episode", row.Release.Name, row.SlotID)
	}
	if len(row.Files) != 1 || row.Files[0].Size != 700 || row.Files[0].Read.Resolution != 720 || row.Files[0].Step == "" {
		t.Errorf("files %+v", row.Files)
	}
}
