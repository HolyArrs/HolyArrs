package sources

import (
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// An alias is the number only another provider uses, so it names a Slot only
// when no Slot has the number itself. Otherwise one old episode would turn
// down an unrelated episode as well.
func TestMatchNamedSlotsOwnNumberBeatsAlias(t *testing.T) {
	all := []mediafiles.NumberedSlot{
		{ID: 14, Season: 4, Episode: 14, Aliases: []mediafiles.EpisodeAlias{{Season: 4, Episode: 15, TVDBID: 1}}},
		{ID: 15, Season: 4, Episode: 15},
	}
	got := matchNamedSlots("The.Office.S04E15.1080p.WEB-GRP", []EpisodeNumber{{Season: 4, Episode: 15}}, all)
	if !slices.Equal(got, []int64{15}) {
		t.Fatalf("one old episode turned down %v, want only the Slot numbered S04E15", got)
	}
}

// Several Slots can carry one alias; the old app's episode id says which it
// means, and without an id one is kept rather than all.
func TestMatchNamedSlotsAliasTieBreak(t *testing.T) {
	all := []mediafiles.NumberedSlot{
		{ID: 1, Season: 1, Episode: 1, Aliases: []mediafiles.EpisodeAlias{{Season: 5, Episode: 5, TVDBID: 100}}},
		{ID: 2, Season: 1, Episode: 2, Aliases: []mediafiles.EpisodeAlias{{Season: 5, Episode: 5, TVDBID: 200}}},
	}
	for _, c := range []struct {
		ep   EpisodeNumber
		want []int64
	}{
		{EpisodeNumber{Season: 5, Episode: 5, TVDBID: 200}, []int64{2}},
		{EpisodeNumber{Season: 5, Episode: 5, TVDBID: 100}, []int64{1}},
		{EpisodeNumber{Season: 5, Episode: 5}, []int64{1}},
		{EpisodeNumber{Season: 5, Episode: 5, TVDBID: 999}, []int64{1}},
	} {
		if got := matchNamedSlots("Show.S05E05.1080p.WEB-GRP", []EpisodeNumber{c.ep}, all); !slices.Equal(got, c.want) {
			t.Errorf("%+v: got %v, want %v", c.ep, got, c.want)
		}
	}
}

// A show in a chosen episode order is numbered by release names in that
// order. The old app's exact (1,3) is the Slot named S01E03, not the one
// whose stored TMDB number happens to be the same.
func TestMatchNamedSlotsNamedNumbersBeforeStored(t *testing.T) {
	all := []mediafiles.NumberedSlot{
		{ID: 3, Season: 1, Episode: 3},
		{ID: 4, Season: 1, Episode: 4, NamedSeason: 1, NamedEpisode: 3},
	}
	got := matchNamedSlots("Show.S01E03.1080p.WEB-GRP", []EpisodeNumber{{Season: 1, Episode: 3}}, all)
	if !slices.Equal(got, []int64{4}) {
		t.Fatalf("turned down %v, want the Slot named S01E03", got)
	}
	// With no Slot named that way, the stored number still counts.
	got = matchNamedSlots("Show.S01E03.1080p.WEB-GRP", []EpisodeNumber{{Season: 1, Episode: 3}}, all[:1])
	if !slices.Equal(got, []int64{3}) {
		t.Fatalf("turned down %v, want the stored S01E03", got)
	}
}

// Two old episodes that name one Slot turn it down once.
func TestMatchNamedSlotsEachSlotOnce(t *testing.T) {
	all := []mediafiles.NumberedSlot{{ID: 14, Season: 4, Episode: 14, Aliases: []mediafiles.EpisodeAlias{{Season: 4, Episode: 15}}}}
	got := matchNamedSlots("The.Office.S04E14E15.1080p.WEB-GRP", []EpisodeNumber{{Season: 4, Episode: 14}, {Season: 4, Episode: 15}}, all)
	if !slices.Equal(got, []int64{14}) {
		t.Fatalf("got %v, want [14] once", got)
	}
}
