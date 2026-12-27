package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const idReason = `{"reasons":[{"step":"match","rule":"source_id","effect":"pass"}]}`

// importNamed runs the whole import of a download grabbed for "Dune: Part Two"
// (2024) as rel, with the verdict its search stored. Kung Fu Panda 4 is in the
// library too.
func importNamed(t *testing.T, rel, verdict string, byHand bool, files ...string) string {
	t.Helper()
	w := setup(t)
	ctx := context.Background()
	seen := []map[string]any{}
	for i, f := range files {
		write(t, filepath.Join(w.dl, f), 2048+i)
		seen = append(seen, map[string]any{"name": f, "size": 2048 + i})
	}
	list, _ := json.Marshal(seen)
	sentByHolyArrs(t, w)
	var relID int64
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		year := 2024
		other := &mediafiles.Title{Kind: "movie", MetadataSource: "tmdb", Name: "Kung Fu Panda 4", Year: &year, SourceIDs: map[string]string{"tmdb": "1011985"}, Aliases: []string{}, Genres: []string{},
			MusicTypes: []string{}, WhyAdded: "by_hand", Artwork: []string{}, Status: "released", State: "active"}
		if _, err := database.Insert(tx, "titles", other, domain.System); err != nil {
			return err
		}
		for _, q := range []string{
			"UPDATE releases SET name = '" + rel + "', verdict = '" + verdict + "'",
			"UPDATE titles SET name = 'Dune: Part Two', year = 2024 WHERE name != 'Kung Fu Panda 4'",
			"UPDATE versions SET folder_name = 'Dune Part Two (2024)'",
			"UPDATE downloads SET files_seen = '" + string(list) + "'",
		} {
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
// who chose the release vouches for any name; a file that says it is something
// else still waits for a person (#2843).
func TestImportNameVouched(t *testing.T) {
	const (
		french = "Dune.Deuxieme.Partie.2024.FRENCH.1080p.WEB.H264-GRP"
		riff   = "RiffTrax.Dune.2.1080p.WEB-DL.x264-GRP"
		live   = "RiffTrax.Dune.Live.2016.1080p.WEB-DL.x264-GRP"
		pack   = "Dune.Integrale.2024.MULTi.1080p.WEB.H264-GRP"
	)
	for _, c := range []struct {
		why, rel, verdict string
		byHand, done      bool
		files             []string
	}{
		{"a local name, by id", french, idReason, false, true, []string{french + ".mkv"}},
		{"in its folder", french, idReason, false, true, []string{french + "/" + french + ".mkv"}},
		{"a scrambled file in its folder", french, idReason, false, true, []string{french + "/8f3a9c2b7d1e4f6a.mkv"}},
		{"no id", french, "{}", false, false, []string{french + ".mkv"}},
		{"another year", "Dune.Deuxieme.Partie.2021.FRENCH.1080p.WEB.H264-GRP", idReason, false, false, []string{"Dune.Deuxieme.Partie.2021.FRENCH.1080p.WEB.H264-GRP.mkv"}},
		{"two films in one folder", pack, idReason, false, false, []string{pack + "/Dune.Premiere.Partie.2021.MULTi.mkv", pack + "/Dune.Deuxieme.Partie.MULTi.mkv"}},
		{"a file of another year", french, idReason, false, false, []string{french + "/Dune.Deuxieme.Partie.2021.FRENCH.mkv"}},
		{"a file with another name", french, idReason, false, false, []string{french + "/Le.Grand.Voyage.FRENCH.mkv"}},
		{"a file of another movie in the library", french, idReason, false, false, []string{french + "/Kung.Fu.Panda.4.2024.FRENCH.mkv"}},
		{"another work, by id", riff, idReason, false, false, []string{riff + ".mkv"}},
		{"another work, chosen by hand", riff, idReason, true, true, []string{riff + ".mkv"}},
		{"chosen by hand, no id", riff, "{}", true, true, []string{riff + ".mkv"}},
		{"chosen by hand, another year", live, idReason, true, true, []string{live + ".mkv"}},
		{"chosen by hand, a short file name", riff, idReason, true, true, []string{riff + "/grp-rtd2.1080p.mkv"}},
		{"chosen by hand, a file of another movie in the library", riff, idReason, true, false, []string{riff + "/Kung.Fu.Panda.4.mkv"}},
	} {
		t.Run(c.why, func(t *testing.T) {
			t.Parallel()
			if got := importNamed(t, c.rel, c.verdict, c.byHand, c.files...); (got == "done") != c.done {
				t.Errorf("import %s", got)
			}
		})
	}
}
