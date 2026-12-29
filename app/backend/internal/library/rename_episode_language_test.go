package library

import (
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A rename names an episode file by where the show's details come from.
func TestEpisodeFactsCarryDetailsSource(t *testing.T) {
	eps := []importer.Episode{{Ref: mediafiles.EpisodeRef{Season: 6, Episode: 6, AirDay: "2009-10-15"}, Name: "Mafia"}}
	got := episodeFacts(mediafiles.Title{Name: "Office", MetadataSource: "tvdb"}, mediafiles.File{RelativePath: "a.mkv"}, eps)
	if got.DetailsSource != "tvdb" || !slices.Equal(got.AirDays, []string{"2009-10-15"}) {
		t.Fatalf("facts %q %v", got.DetailsSource, got.AirDays)
	}
}
