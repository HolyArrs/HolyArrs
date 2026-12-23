package importer

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const (
	bloodWar     = "[Knight-Subs] Bleach Thousand-Year Blood War - E42 - Son of Darkness (1080p CR WEB-DL)"
	bloodWarV2   = "[Knight-Subs] Bleach Thousand-Year Blood War - E42v2 - Son of Darkness (1080p CR WEB-DL)"
	bloodWarDash = "[SubsPlease] Bleach - Thousand-Year Blood War - 42v2 (1080p) [ABCD1234]"
)

// bleach has a season with a name of its own, and an episode whose running
// number is that season's episode number.
func bleach(release string, wanted int64, aliases ...string) ShowTarget {
	t := ShowTarget{LibraryPath: "/lib", FolderName: "Bleach", ReleaseName: release, Order: mediafiles.OrderAired,
		Show: mediafiles.TitleRef{ID: 1, Name: "Bleach", Aliases: aliases, SeasonNames: map[int]string{17: "Thousand-Year Blood War"}},
		Episodes: []Episode{
			{Ref: mediafiles.EpisodeRef{ItemID: 1, Season: 2, Episode: 22, Absolute: 42}, SlotID: 222},
			{Ref: mediafiles.EpisodeRef{ItemID: 2, Season: 3, Episode: 1, Absolute: 60}, SlotID: 301},
			{Ref: mediafiles.EpisodeRef{ItemID: 3, Season: 17, Episode: 41, Absolute: 407}, SlotID: 1741},
			{Ref: mediafiles.EpisodeRef{ItemID: 4, Season: 17, Episode: 42, Absolute: 408}, SlotID: 1742},
		}}
	for i := range t.Episodes {
		t.Episodes[i].Wanted = t.Episodes[i].SlotID == wanted
	}
	return t
}

// A file that names its season by the season's name lands on that season's
// episode, as search reads the same name, whatever the grab was called.
func TestPlanEpisodesReadsSeasonNames(t *testing.T) {
	for _, aliases := range [][]string{nil, {"Bleach Thousand-Year Blood War"}} {
		for _, file := range []string{bloodWar, bloodWarV2, bloodWarDash} {
			for _, release := range []string{file, "Bleach S17E42 1080p WEB-DL-Knight", ""} {
				tgt := bleach(release, 1742, aliases...)
				s := PlanEpisodes([]Candidate{{Path: "/dl/x/" + file + ".mkv", Size: 1}}, tgt)[0]
				if s.Method != "hardlink" || !slices.Equal(s.TargetSlotIDs, []int64{1742}) || !strings.Contains(s.TargetPath, "S17E42") {
					t.Errorf("aliases %v, release %q, file %q: %s %v %s %v", aliases, release, file, s.Method, s.TargetSlotIDs, s.TargetPath, s.Why)
				}
			}
		}
	}
}

func TestPlanEpisodesSeasonNamesStillRefuse(t *testing.T) {
	alias := "Bleach Thousand-Year Blood War"
	otherShow := bleach("Bleach S17E42 1080p WEB-DL-Knight", 1742)
	otherShow.Others = []mediafiles.TitleRef{{ID: 9, Name: alias, Kind: "show"}}
	for _, tc := range []struct {
		name, file string
		tgt        ShowTarget
	}{
		{"another show", "[Knight-Subs] Naruto Thousand-Year Blood War - E42 (1080p)", bleach("Bleach S17E42 1080p WEB-DL-Knight", 1742)},
		{"another show of the library has that name", bloodWar, otherShow},
		{"an episode not wanted", strings.Replace(bloodWar, "E42", "E41", 1), bleach("Bleach S17E42 1080p WEB-DL-Knight", 1742)},
		{"an episode not wanted, by alias", strings.Replace(bloodWar, "E42", "E41", 1), bleach("Bleach S17E42 1080p WEB-DL-Knight", 1742, alias)},
		{"the running number of the episode wanted", bloodWar, bleach("Bleach S02E22 1080p WEB-DL-Knight", 222, alias)},
	} {
		if s := PlanEpisodes([]Candidate{{Path: "/dl/x/" + tc.file + ".mkv", Size: 1}}, tc.tgt)[0]; s.Method == "hardlink" {
			t.Errorf("%s: placed on %v %v", tc.name, s.TargetSlotIDs, s.Why)
		}
	}
}

// A number the named season does not have is still a running number, and a
// season the name does give stands.
func TestPlanEpisodesAliasKeepsOtherNumbers(t *testing.T) {
	alias := "Bleach Thousand-Year Blood War"
	for file, slot := range map[string]int64{
		"[Grp] Bleach Thousand-Year Blood War - 60 (1080p)":   301,
		"Bleach.Thousand-Year.Blood.War.S02E22.1080p.WEB-GRP": 222,
		"Bleach.Thousand-Year.Blood.War.S01E42.1080p.WEB-GRP": 1742,
	} {
		s := PlanEpisodes([]Candidate{{Path: "/dl/x/" + file + ".mkv", Size: 1}}, bleach("", slot, alias))[0]
		if s.Method != "hardlink" || !slices.Equal(s.TargetSlotIDs, []int64{slot}) {
			t.Errorf("%q: %s %v %v, want slot %d", file, s.Method, s.TargetSlotIDs, s.Why, slot)
		}
	}
}

// seasonNamedRising gives the show of w's only season a name of its own.
func seasonNamedRising(t *testing.T, w showWorld) {
	t.Helper()
	n := 1
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := database.Insert(tx, "parts", &mediafiles.Part{TitleID: 1, Kind: "season", Number: &n, Name: "Rising", SourceIDs: map[string]string{},
			Pressings: []mediafiles.Pressing{}, SecondaryTypes: []string{}}, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// The real import takes the season names from the Library.
func TestImportReadsSeasonNamesFromTheLibrary(t *testing.T) {
	w := showSetup(t, []int{2}, "[Grp] Copper Valley Rising - E02v2 - Flood (1080p WEB-DL).mkv")
	seasonNamedRising(t, w)
	if _, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	if sl := w.slot(t, 2); sl.FileID == nil {
		t.Fatalf("S01E02 is %s with no file", sl.State)
	}
}

// Import by hand suggests the episode of a file that names its season.
func TestScanByHandReadsSeasonNames(t *testing.T) {
	for _, alias := range []string{"[]", `["Copper Valley Rising"]`} {
		w := showSetup(t, nil, "[Grp] Copper Valley Rising - E02 - Flood (1080p WEB-DL).mkv", "[Grp] Copper Valley Rising - E03v2 (1080p WEB-DL).mkv",
			"[Movie] Copper Valley Rising (2019) 1080p BluRay.mkv")
		seasonNamedRising(t, w)
		if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE titles SET aliases = ?", alias)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		sc, err := (&Importer{Store: w.s}).ScanByHand(context.Background(), filepath.Join(w.dl, packName))
		if err != nil || len(sc.Files) != 3 {
			t.Fatalf("%+v %v", sc, err)
		}
		if g := sc.Files[2].Guess; g.SlotID != 0 {
			t.Errorf("a movie was taken for an episode: %+v", g)
		}
		for i, f := range sc.Files[:2] {
			if f.Guess.SlotID != w.slots[i+2] {
				t.Errorf("aliases %s, %s: guessed %+v, want slot %d", alias, f.Name, f.Guess, w.slots[i+2])
			}
		}
	}
}
