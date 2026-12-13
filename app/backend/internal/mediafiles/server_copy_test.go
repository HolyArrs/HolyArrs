package mediafiles_test

import (
	"context"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestServerCopyGoodEnoughAndCurrent(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	rules, err := mediafiles.DefaultRules(context.Background(), s.Read(), "movie")
	if err != nil {
		t.Fatal(err)
	}
	copyOf := func(name, res string) mediafiles.ServerCopy {
		return mediafiles.ServerCopy{Name: name, MediaInfo: map[string]any{"resolution": res, "video_codec": "h264"}}
	}
	if copyOf("Arrival (2016)", "480p").GoodEnough(mediafiles.Title{}, rules) {
		t.Error("480p counts as good enough")
	}
	// No source in the name: 1080p gets the benefit of the doubt.
	if !copyOf("Arrival (2016)", "1080p").GoodEnough(mediafiles.Title{}, rules) {
		t.Error("an unnamed 1080p copy does not count as good enough")
	}
	if cur := copyOf("Arrival.2016.720p.HDTV", "720p").Current(mediafiles.Title{}, rules); cur == nil || cur.Step == "" {
		t.Errorf("no current: %+v", cur)
	}
}
