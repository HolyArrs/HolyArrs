package importer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const swappedRel = "Robby.Muller.Living.The.Light.2018.1080p.WEBRip.x264.AAC5.1-[YTS.MX]"

// swappedStep plans one file of a download grabbed as rel for a movie of 2018.
func swappedStep(name, rel, file string, others ...mediafiles.TitleRef) mediafiles.PlanStep {
	return Plan([]Candidate{{Path: filepath.Join("/dl", file), Size: 1000}}, Target{TitleID: 1, TitleName: name, Year: 2018, ReleaseName: rel,
		SlotIDs: []int64{1}, LibraryPath: "/lib", FolderName: "x", Others: others})[0]
}

func TestPlanGrabbedMovieNameSwapped(t *testing.T) {
	const movie = "Living the Light: Robby Müller"
	for _, c := range []struct{ why, name, rel, file string }{
		{"the reported file", movie, swappedRel, swappedRel + ".mp4"},
		{"a dash", "Living the Light - Robby Müller", swappedRel, swappedRel + ".mp4"},
		{"no mark between the parts", "Living the Light Robby Müller", swappedRel, swappedRel + ".mp4"},
		{"ü as ue", movie, "Robby.Mueller.Living.The.Light.2018.1080p-X", "Robby.Mueller.Living.The.Light.2018.1080p-X.mkv"},
		{"an article first", "The Light: Robby Müller", "Robby.Muller.The.Light.2018.1080p-X", "Robby.Muller.The.Light.2018.1080p-X.mkv"},
		{"an & and three parts", "Aa & Bb: Cc: Dd", "Dd.Aa.and.Bb.Cc.2018.1080p-X", "Dd.Aa.and.Bb.Cc.2018.1080p-X.mkv"},
		{"the file gives no year", movie, swappedRel, "Robby.Muller.Living.The.Light.1080p.mp4"},
		{"a scrambled file in its folder", movie, swappedRel, swappedRel + "/8f3a9c2b7d1e4f6a.mkv"},
		{"the file has the usual name", movie, swappedRel, "Living.The.Light.Robby.Muller.2018.1080p.mkv"},
	} {
		if s := swappedStep(c.name, c.rel, c.file); s.Method != "hardlink" {
			t.Errorf("%s: %s %v", c.why, s.Method, s.Why)
		}
	}
}

func TestPlanGrabbedMovieNameSwappedRefused(t *testing.T) {
	const movie = "Living the Light: Robby Müller"
	for _, c := range []struct {
		why, name, rel, file string
		others               []mediafiles.TitleRef
	}{
		{"not a grab", movie, "", swappedRel + ".mp4", nil},
		{"a release of another year", movie, "Robby.Muller.Living.The.Light.2012.1080p-X", "Robby.Muller.Living.The.Light.2012.1080p-X.mkv", nil},
		{"a file of another year", movie, swappedRel, "Robby.Muller.Living.The.Light.2012.1080p.mkv", nil},
		{"a release with no year", movie, "Robby.Muller.Living.The.Light.1080p-X", "Robby.Muller.Living.The.Light.1080p-X.mkv", nil},
		{"another movie has that name", movie, swappedRel, swappedRel + ".mp4", []mediafiles.TitleRef{{ID: 2, Name: "Robby Müller Living the Light", Year: 2018}}},
		{"another word", movie, "Robby.Muller.Living.The.Dark.2018.1080p-X", "Robby.Muller.Living.The.Dark.2018.1080p-X.mkv", nil},
		{"a word more", movie, "RiffTrax.Robby.Muller.Living.The.Light.2018.1080p-X", "RiffTrax.Robby.Muller.Living.The.Light.2018.1080p-X.mkv", nil},
		{"a word less", movie, "Muller.Living.The.Light.2018.1080p-X", "Muller.Living.The.Light.2018.1080p-X.mkv", nil},
		{"the numbers trade places", "Movie 1: Part 2", "Movie.2.Part.1.2018.1080p-X", "Movie.2.Part.1.2018.1080p-X.mkv", nil},
	} {
		if s := swappedStep(c.name, c.rel, c.file, c.others...); s.Method == "hardlink" {
			t.Errorf("%s: imported: %v", c.why, s.Why)
		}
	}
}

// The whole import of #2969: the file lands in the movie's folder under the
// movie's own name, and the Slot has it.
func TestImportGrabbedMovieNameSwapped(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	write(t, filepath.Join(w.dl, swappedRel+".mp4"), 2048)
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		src := &domain.Source{Name: "lab", Kind: "torznab", URL: "http://lab", Protocol: "torrent", Categories: []int{}, Capabilities: map[string]any{}, UseFor: domain.UseFor{}, State: "ok", ManagedBy: "you"}
		if _, err := database.Insert(tx, "sources", src, domain.System); err != nil {
			return err
		}
		rel := &domain.Release{SourceID: src.ID, Name: swappedRel, LinkRef: "http://lab/r", Protocol: "torrent", Flags: []string{}, Parsed: map[string]any{},
			MatchedSlotIDs: []int64{w.slotID}, Verdict: map[string]any{}, FoundBy: "auto_search", State: "chosen"}
		if _, err := database.Insert(tx, "releases", rel, domain.System); err != nil {
			return err
		}
		for _, q := range []string{
			"UPDATE titles SET name = 'Living the Light: Robby Müller', year = 2018",
			"UPDATE versions SET folder_name = 'Living the Light - Robby Müller (2018)'",
			`UPDATE downloads SET files_seen = '[{"name":"` + swappedRel + `.mp4","size":2048}]'`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		_, err := tx.Exec("UPDATE downloads SET release_id = ?", rel.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	imp, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var sl mediafiles.Slot
	if err := mediafiles.LoadSlot(ctx, w.s.Read(), w.slotID, &sl); err != nil {
		t.Fatal(err)
	}
	if imp.State != "done" || sl.State != mediafiles.SlotInLibrary {
		t.Fatalf("import %s, slot %s, plan %+v", imp.State, sl.State, imp.Plan)
	}
	if got := imp.Plan[0].TargetPath; !strings.Contains(got, "Living the Light") {
		t.Fatalf("landed at %s", got)
	} else if _, err := os.Stat(got); err != nil {
		t.Fatal(err)
	}
}
