package importer

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const idReason = `{"reasons":[{"step":"match","rule":"source_id","effect":"pass"}]}`

// importNamed runs the whole import of a download grabbed for "Dune: Part Two"
// (2024) as rel, with the verdict its search stored.
func importNamed(t *testing.T, rel, verdict string, byHand bool, more ...string) string {
	t.Helper()
	w := setup(t)
	ctx := context.Background()
	write(t, filepath.Join(w.dl, rel+".mkv"), 2048)
	sentByHolyArrs(t, w)
	var relID int64
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range append([]string{
			"UPDATE releases SET name = '" + rel + "', verdict = '" + verdict + "'",
			"UPDATE titles SET name = 'Dune: Part Two', year = 2024",
			"UPDATE versions SET folder_name = 'Dune Part Two (2024)'",
			`UPDATE downloads SET files_seen = '[{"name":"` + rel + `.mkv","size":2048}]'`,
		}, more...) {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return tx.QueryRow("SELECT release_id FROM downloads WHERE id = ?", w.dlID).Scan(&relID)
	}); err != nil {
		t.Fatal(err)
	}
	if byHand {
		if err := w.s.AddEvent(ctx, &database.Event{Kind: "release_chosen_by_hand", Data: map[string]any{"release_id": relID}}); err != nil {
			t.Fatal(err)
		}
	}
	imp, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var sl mediafiles.Slot
	if err := mediafiles.LoadSlot(ctx, w.s.Read(), w.slotID, &sl); err != nil {
		t.Fatal(err)
	}
	if (imp.State == "done") != (sl.State == mediafiles.SlotInLibrary) {
		t.Fatalf("import %s, slot %s", imp.State, sl.State)
	}
	return imp.State
}

// The Source's id vouches for a local name with the movie's year, and a person
// who chose the release vouches for any name (#2843).
func TestImportNameVouchedByID(t *testing.T) {
	const french, riff = "Dune.Deuxieme.Partie.2024.FRENCH.1080p.WEB.H264-GRP", "RiffTrax.Dune.2.1080p.WEB-DL.x264-GRP"
	for _, c := range []struct {
		why, rel, verdict string
		byHand, done      bool
	}{
		{"a local name, by id", french, idReason, false, true},
		{"a local name, no id", french, "{}", false, false},
		{"a local name of another year", "Dune.Deuxieme.Partie.2021.FRENCH.1080p.WEB.H264-GRP", idReason, false, false},
		{"another work, by id", riff, idReason, false, false},
		{"another work, by id, chosen by hand", riff, idReason, true, true},
	} {
		if got := importNamed(t, c.rel, c.verdict, c.byHand); (got == "done") != c.done {
			t.Errorf("%s: %s", c.why, got)
		}
	}
}
