package importer

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/tags"
)

// planned is what a plan does with each file: the Slot it goes on, 0 for none.
func planned(files []string, at AlbumTarget) string {
	cands := make([]Candidate, len(files))
	for i, f := range files {
		cands[i] = Candidate{Path: "/d/" + f, Size: int64(1000 - i)}
	}
	out := []string{}
	for _, s := range PlanTracks(cands, at) {
		var slot int64
		if s.Method == "hardlink" {
			slot = s.TargetSlotIDs[0]
		}
		out = append(out, fmt.Sprint(slot))
	}
	return strings.Join(out, " ")
}

// albumOf numbers names from 1 on each disc; the Slot is disc*100 + number.
func albumOf(discs ...[]string) AlbumTarget {
	at := AlbumTarget{LibraryPath: "/lib", ArtistFolder: "A", Album: "B"}
	for d, names := range discs {
		for i, n := range names {
			at.Tracks = append(at.Tracks, Track{ItemID: int64(len(at.Tracks) + 1), Disc: d + 1, Number: i + 1, Name: n, SlotID: int64(100*(d+1) + i + 1), Wanted: true})
		}
	}
	return at
}

func TestPlanTracksNumberOfAnotherSong(t *testing.T) {
	four := []string{"Dawn", "Glass River", "Night Train", "Harbour"}
	for _, c := range []struct {
		name  string
		discs [][]string
		files []string
		want  string
	}{
		// The number gives way.
		{"bonus in the middle", [][]string{four}, []string{"01 - Dawn.mp3", "02 - Glass River.mp3", "03 - Hidden Tune.mp3", "04 - Night Train.mp3", "05 - Harbour.mp3"}, "101 102 0 0 104"},
		{"bonus before the last", [][]string{four}, []string{"03 - Night Train.mp3", "04 - Hidden Tune.mp3", "05 - Harbour.mp3"}, "103 0 104"},
		{"intro in front", [][]string{four}, []string{"01 - Intro.mp3", "02 - Dawn.mp3", "03 - Glass River.mp3", "04 - Night Train.mp3", "05 - Harbour.mp3"}, "0 0 0 0 104"},
		{"artist and album in the name", [][]string{four}, []string{"Lab Band - B - 03 - Hidden Tune.mp3", "Lab Band - B - 04 - Night Train.mp3"}, "0 0"},
		{"artist behind the number", [][]string{four}, []string{"03 - Lab Band - Hidden Tune.mp3", "04 - Lab Band - Night Train.mp3"}, "0 0"},
		{"feat. and remaster tails", [][]string{four}, []string{"03 Hidden Tune.mp3", "04 Night Train (feat. Guest) (2011 Remaster).mp3"}, "0 0"},
		{"non-Latin titles", [][]string{{"Рассвет", "Река", "Поезд"}}, []string{"02 - Песня.mp3", "03 - Река.mp3"}, "0 0"},
		{"disc folder", [][]string{four, {"Coda", "Encore", "Farewell"}}, []string{"CD1/02 - Glass River.mp3", "CD2/02 - Hidden Tune.mp3", "CD2/03 - Encore.mp3"}, "102 0 0"},
		{"disc in the number", [][]string{four, {"Coda", "Encore", "Farewell"}}, []string{"2-02 Hidden Tune.mp3", "2-03 Encore.mp3"}, "0 0"},

		// The number still counts.
		{"no contradiction", [][]string{four}, []string{"01 - Dawn.mp3", "02 - Glass River.mp3", "03 - Night Train.mp3", "04 - Harbour.mp3"}, "101 102 103 104"},
		{"translated titles", [][]string{four}, []string{"01 - Morgenrot.mp3", "02 - Glasfluss.mp3", "03 - Nachtzug.mp3", "04 - Hafen.mp3"}, "101 102 103 104"},
		{"other script", [][]string{four}, []string{"01 - 夜明け.mp3", "03 - Ночной поезд.mp3"}, "101 103"},
		{"no title or a generic one", [][]string{four}, []string{"01.mp3", "02 - Track 02.mp3", "03 - Unknown Track.mp3", "04 - Lab Band - Titel 4.mp3"}, "101 102 103 104"},
		{"generic title beside the real one", [][]string{four}, []string{"03 - Track 03.mp3", "04 - Night Train.mp3"}, "103 0"},
		{"cut title beside the real one", [][]string{four}, []string{"03 - Night Tr.mp3", "04 - Night Train.mp3"}, "103 0"},
		{"longer title beside the real one", [][]string{four}, []string{"03 - Night Train (Live).mp3", "04 - Night Train.mp3"}, "103 0"},
		{"misspelled and accents", [][]string{{"Café del Mar", "Señorita", "Noon"}}, []string{"01 - Cafe del Mar.mp3", "02 - Senorita.mp3", "03 - Nooon.mp3"}, "101 102 103"},
		{"bonus with no other sign", [][]string{four}, []string{"03 - Hidden Tune.mp3", "05 - Harbour.mp3"}, "103 104"},
		{"live take of the track at the end", [][]string{four}, []string{"03 - Nite Trane.mp3", "09 - Night Train (Live).mp3"}, "103 0"},
		{"two files for one track, same number", [][]string{four}, []string{"03 - Nite Trane.flac", "03 - Night Train.mp3"}, "103 0"},
		{"two files for one track, one with no number", [][]string{four}, []string{"03 - Nite Trane.flac", "Night Train.mp3"}, "103 0"},
		{"a part of the title on a later track", [][]string{{"Dawn", "Glass River", "Dawn, Part 2"}}, []string{"01 - Morgenrot.mp3", "03 - Dawn.mp3"}, "101 0"},
		{"same title on two tracks", [][]string{{"Intro", "Dawn", "Intro"}}, []string{"01 - Opening.mp3", "02 - Intro.mp3"}, "101 102"},
		{"same title on two discs", [][]string{{"Intro", "Dawn"}, {"Noon", "Intro"}}, []string{"CD1/01 - Intro.mp3", "CD2/02 - Opening.mp3"}, "101 202"},
		{"other folder", [][]string{four}, []string{"a/03 - Nite Trane.mp3", "b/04 - Night Train.mp3"}, "103 0"},
		{"covers and companion files", [][]string{four}, []string{"03 - Nite Trane.mp3", "04 - Night Train.jpg", "._04 - Night Train.mp3"}, "103 0 0"},
	} {
		if got := planned(c.files, albumOf(c.discs...)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// Its own tags still place a file whose number gave way.
func TestPlanTracksTagsSettleAnotherSong(t *testing.T) {
	at := albumOf([]string{"Dawn", "Glass River", "Night Train"})
	at.Tags = func(p string) (tags.Tags, error) {
		if strings.Contains(p, "Nite") {
			return tags.Tags{Track: 3, Title: "Night Train"}, nil
		}
		return tags.Tags{Track: 4, Title: "Night Train"}, nil
	}
	if got := planned([]string{"03 - Nite Trane.mp3", "04 - Night Train.mp3"}, at); got != "103 0" {
		t.Fatal(got)
	}
}

// The by-hand page and a Library scan look at one file at a time, and see the
// files beside it too.
func TestByHandMusicNumberOfAnotherSong(t *testing.T) {
	w := musicSetup(t)
	dir := filepath.Join("Brad Paisley", "Part II (2001)")
	third, bonus, real := partTwo[2], "03 - Hidden Tune.mp3", "04 - "+partTwo[2]+".mp3"
	mp3Fixture(t, filepath.Join(w.in, dir, bonus))
	at := filepath.ToSlash(dir) + "/"
	if g := w.scan(t, w.in)[at+bonus].Guess; g.Track != 3 {
		t.Fatalf("on its own the number counts: %+v (%s)", g, third)
	}
	mp3Fixture(t, filepath.Join(w.in, dir, real))
	if g := w.scan(t, w.in)[at+bonus].Guess; g.Reason != MusicNoTrack || g.SlotID != 0 {
		t.Fatalf("beside the real one: %+v", g)
	}
	// A track number tag with no title is no better than the number in the name.
	mp3Fixture(t, filepath.Join(w.in, dir, bonus), [2]string{"TRCK", "3"})
	if g := w.scan(t, w.in)[at+bonus].Guess; g.Track != 3 || g.Confidence >= 0.7 {
		t.Fatalf("number tag: %+v", g)
	}
}
