package library

import (
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/tags"
)

// Files tagged with another pressing's release id are offered that pressing even
// when both pressings list the same song names (#2266).
func TestPressingHintFollowsReleaseTag(t *testing.T) {
	tr := []domain.PressingTrack{{Name: "One"}, {Name: "Two"}, {Name: "Three"}}
	ps := []domain.AlbumPressing{
		{Meta: domain.Meta{ID: 1}, MBID: "aaa", Name: "A", Chosen: true, Tracks: tr, TrackCount: 3},
		{Meta: domain.Meta{ID: 2}, MBID: "bbb", Name: "B", Tracks: tr, TrackCount: 3},
	}
	var files []importer.FoundMusicFile
	for _, n := range []string{"One", "Two", "Three"} {
		files = append(files, importer.FoundMusicFile{Tags: tags.Tags{ReleaseID: "bbb", Title: n}})
	}
	h, ok := pressingHint(files, ps)
	if !ok || h.PressingID != 2 || h.Fits != 3 || h.Chosen != 0 {
		t.Fatalf("hint = %+v, %v", h, ok)
	}
}
