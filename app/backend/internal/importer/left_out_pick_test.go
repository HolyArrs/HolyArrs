package importer

import (
	"context"
	"strconv"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const otherName = "Other.Programme.S01E01.1080p.WEB.H264-GRP"

// pickedLeftOutWorld is a download of a release left out as another title,
// picked for the first episode when confirmed.
func pickedLeftOutWorld(t *testing.T, confirmed bool) showWorld {
	t.Helper()
	w := showSetup(t, []int{1}, otherName+".mkv")
	alsoExec(t, w, "UPDATE releases SET name = ?, parsed = json_object('left_out', json('true')) WHERE id = "+strconv.FormatInt(w.relID, 10), otherName)
	if confirmed {
		slotID := w.slots[1]
		if err := w.s.AddEvent(context.Background(), &domain.Event{Actor: domain.System, Kind: "release_chosen_by_hand", SlotID: &slotID,
			Summary: "Chosen by hand", Data: map[string]any{"release_id": w.relID}}); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// A release left out as another title that a person picked for an episode is
// imported for that episode.
func TestImportPickedLeftOutEpisode(t *testing.T) {
	w := pickedLeftOutWorld(t, true)
	runImport(t, w)
	if f := importedFile(t, w, 1); !strings.Contains(f.RelativePath, "S01E01") {
		t.Fatalf("placed as %s", f.RelativePath)
	}
}

// Without a person's pick it is refused as before.
func TestImportUnpickedLeftOutEpisode(t *testing.T) {
	w := pickedLeftOutWorld(t, false)
	_, _ = (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
	if sl := w.slot(t, 1); sl.FileID != nil {
		t.Fatalf("placed: %+v", sl)
	}
}

// The pick places one video of that episode's number, and nothing else.
func TestPlanPickedLeftOutIsThatEpisodeOnly(t *testing.T) {
	target := func() ShowTarget {
		ns := mediafiles.NamingDefaults()
		return ShowTarget{LibraryPath: "/lib", FolderName: "Copper Valley", Naming: &ns, Order: mediafiles.OrderAired,
			Show:   mediafiles.TitleRef{ID: 1, Name: "Copper Valley", Kind: "show"},
			Others: []mediafiles.TitleRef{{ID: 2, Name: "Third Series", Kind: "show"}},
			Episodes: []Episode{
				{Ref: mediafiles.EpisodeRef{ItemID: 1, Season: 1, Episode: 1}, SlotID: 11, Wanted: true},
				{Ref: mediafiles.EpisodeRef{ItemID: 2, Season: 1, Episode: 2}, SlotID: 12},
			},
			ReleaseName: otherName, picked: 11}
	}
	plan := func(tg ShowTarget, files ...string) []mediafiles.PlanStep {
		var cands []Candidate
		for _, f := range files {
			cands = append(cands, Candidate{Path: "/dl/x/" + f, Size: 1})
		}
		return PlanEpisodes(cands, tg)
	}
	if s := plan(target(), otherName+".mkv"); s[0].Method != "hardlink" || len(s[0].TargetSlotIDs) != 1 || s[0].TargetSlotIDs[0] != 11 {
		t.Fatalf("the picked file: %+v", s[0])
	}
	none := func(name string, tg ShowTarget, files ...string) {
		for _, s := range plan(tg, files...) {
			if s.Method == "hardlink" {
				t.Errorf("%s placed: %+v", name, s)
			}
		}
	}
	none("another episode", target(), "Other.Programme.S01E02.1080p.mkv")
	none("a double", target(), "Other.Programme.S01E01E02.1080p.mkv")
	none("a pack", target(), otherName+".mkv", "Other.Programme.S01E02.1080p.mkv")
	none("another name", target(), "Something.Else.S01E01.1080p.mkv")
	none("another show of the library", target(), "Third.Series.S01E01.1080p.mkv")
	twins := target()
	twins.Others = []mediafiles.TitleRef{{ID: 2, Name: "Third Series", Year: 2005, Kind: "show"}, {ID: 3, Name: "Third Series", Year: 2023, Kind: "show"}}
	twins.ReleaseName = "Third.Series.S01E01.1080p.WEB.H264-GRP"
	none("a name two other shows of the library share", twins, "Third.Series.S01E01.1080p.WEB.H264-GRP.mkv")
	wrong := target()
	wrong.ReleaseName = "Other.Programme.S01E02.1080p.WEB.H264-GRP"
	none("a release of another episode", wrong, "Other.Programme.S01E02.1080p.mkv")
	unpicked := target()
	unpicked.picked = 0
	none("no pick", unpicked, otherName+".mkv")
}

// An album's files are placed by track, whatever artist the release names, so a
// left-out release picked for an album imports already.
func TestPlanTracksTakesAnotherArtistsNames(t *testing.T) {
	at := AlbumTarget{LibraryPath: "/lib", ArtistFolder: "Velvet Cartography", Album: "Low Tide Atlas",
		Tracks: []Track{{ItemID: 1, Disc: 1, Number: 1, Name: "Harbour", SlotID: 5, Wanted: true}}}
	s := PlanTracks([]Candidate{{Path: "/dl/Other Band - Other Record/01 - Harbour.flac", Size: 1}}, at)
	if s[0].Method != "hardlink" {
		t.Fatalf("%+v", s[0])
	}
}
