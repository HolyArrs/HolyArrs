package importer

import (
	"strconv"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const otherName = "Other.Programme.S01E01.1080p.WEB.H264-GRP"

// A release left out as another title that a person picked for an episode is
// imported for that episode: the files go by the words of the grabbed release.
func TestImportPickedLeftOutEpisode(t *testing.T) {
	w := showSetup(t, []int{1}, otherName+".mkv")
	alsoExec(t, w, "UPDATE releases SET name = ?, parsed = json_object('left_out', json('true')) WHERE id = "+strconv.FormatInt(w.relID, 10), otherName)
	runImport(t, w)
	if f := importedFile(t, w, 1); !strings.Contains(f.RelativePath, "S01E01") {
		t.Fatalf("placed as %s", f.RelativePath)
	}
}

// A file named after another show of the library is still refused.
func TestPlanPickedLeftOutOfAnotherShow(t *testing.T) {
	ns := mediafiles.NamingDefaults()
	tg := ShowTarget{LibraryPath: "/lib", FolderName: "Copper Valley", Naming: &ns, Order: mediafiles.OrderAired,
		Show:        mediafiles.TitleRef{ID: 1, Name: "Copper Valley", Kind: "show"},
		Others:      []mediafiles.TitleRef{{ID: 2, Name: "Third Series", Kind: "show"}},
		Episodes:    []Episode{{Ref: mediafiles.EpisodeRef{ItemID: 1, Season: 1, Episode: 1}, SlotID: 11, Wanted: true}},
		ReleaseName: "Third.Series.S01E01.1080p.WEB.H264-GRP"}
	s := PlanEpisodes([]Candidate{{Path: "/dl/x/Third.Series.S01E01.1080p.WEB.H264-GRP.mkv", Size: 1}}, tg)
	if s[0].Method != "refuse" {
		t.Fatalf("another show's file: %+v", s[0])
	}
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
