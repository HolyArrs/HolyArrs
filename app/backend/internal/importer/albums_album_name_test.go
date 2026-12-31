package importer

import (
	"fmt"
	"testing"
)

func TestPlanTracksAlbumNamedLikeATrack(t *testing.T) {
	discs := [][]string{
		{"In Your Honor", "No Way Back", "Best of You", "DOA", "Hell", "The Last Song", "Free Me", "Resolve", "The Deepest Blues Are Black", "End Over End"},
		{"Still", "What If I Do", "Miracle", "Another Round", "Friend of a Friend", "Over and Out", "On the Mend", "Virginia Moon", "Cold Day in the Sun", "Razor"},
	}
	at := AlbumTarget{LibraryPath: "/lib", ArtistFolder: "Foo Fighters", Artist: "Foo Fighters", Album: "In Your Honor"}
	var cands []Candidate
	want := map[string]int64{}
	for d, names := range discs {
		for i, name := range names {
			id := int64(100*(d+1) + i + 1)
			at.Tracks = append(at.Tracks, Track{ItemID: id, Disc: d + 1, Number: i + 1, Name: name, SlotID: id, Wanted: true})
			p := fmt.Sprintf("/dl/In Your Honor (2005)/Copy Control CD %02d/Foo Fighters - In Your Honor - %02d - %s.flac", d+1, i+1, name)
			cands = append(cands, Candidate{Path: p, Size: 10})
			want[p] = id
		}
	}
	for _, s := range PlanTracks(cands, at) {
		if s.Method != "hardlink" || s.TargetSlotIDs[0] != want[s.SourceFile] {
			t.Errorf("%s: %s %v %v", s.SourceFile, s.Method, s.TargetSlotIDs, s.Why)
		}
	}
}

func TestPlanTracksAlbumNameBeforeTheTitle(t *testing.T) {
	at := AlbumTarget{LibraryPath: "/lib", ArtistFolder: "A", Artist: "Lab Band", Album: "Harbor Lights", Tracks: []Track{
		{ItemID: 1, Disc: 1, Number: 1, Name: "Harbor Lights", SlotID: 1, Wanted: true},
		{ItemID: 2, Disc: 1, Number: 2, Name: "Love", SlotID: 2, Wanted: true},
		{ItemID: 3, Disc: 2, Number: 1, Name: "Love Song", SlotID: 3, Wanted: true},
		{ItemID: 4, Disc: 2, Number: 2, Name: "Harbor Lights (Reprise)", SlotID: 4, Wanted: true},
	}}
	for _, c := range []struct {
		file string
		slot int64 // 0: left alone
	}{
		{"Lab Band - Harbor Lights.flac", 1},
		{"01 Harbor Lights.flac", 1},
		{"Lab Band - Harbor Lights - 01 - Harbor Lights.flac", 1},
		{"Lab Band - Harbor Lights - 02 - Love.flac", 2},
		{"Lab Band - Harbor Lights - 07 - Love Song.flac", 3},
		{"Lab Band - Harbor Lights - 07 - Harbor Lights (Reprise).flac", 4},
		{"3 Lab Men - Harbor Lights - 07 - Love Song.flac", 3},
		{"Lab Band - Harbor Lights - 11 - Unlisted Demo.flac", 0},
	} {
		s := PlanTracks([]Candidate{{Path: "/dl/" + c.file, Size: 1}}, at)[0]
		var got int64
		if s.Method == "hardlink" {
			got = s.TargetSlotIDs[0]
		}
		if got != c.slot {
			t.Errorf("%s: slot %d, want %d (%v)", c.file, got, c.slot, s.Why)
		}
	}
}
