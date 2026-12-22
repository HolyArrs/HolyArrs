package importer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// One track of a long album is under a tenth of the Release's size. It is
// imported when a plugin confirmed it queued that track only, and refused as a likely
// fake otherwise. The album's other tracks stay as they are.
func TestOneTrackAgainstTheReleaseSize(t *testing.T) {
	for _, c := range []struct {
		name, adapter              string
		whole, confirmed, tooSmall bool
		want                       bool
	}{
		{name: "a plugin confirmed one track", adapter: "plugin", confirmed: true, want: true},
		{name: "a confirmed track below the minimum", adapter: "plugin", confirmed: true, tooSmall: true},
		{name: "a plugin ignored the hint", adapter: "plugin"},
		{name: "a plugin asked for the whole album", adapter: "plugin", whole: true},
		{name: "another Downloader", adapter: "qbittorrent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := albumSetup(t, 1, "01 - Dawn.flac")
			setFake(t, w.s, "import_size_floors", "true")
			if c.tooSmall {
				setFake(t, w.s, "import_min_track_kb", "100000")
			}
			const size = mediafiles.MinTrack + 1
			write(t, filepath.Join(w.dl, albumRel, "01 - Dawn.flac"), size)
			exec := func(q string, args ...any) {
				t.Helper()
				if err := execSQL(w.s, q, args...); err != nil {
					t.Fatal(err)
				}
			}
			exec("UPDATE downloads SET files_seen = json_set(files_seen, '$[0].size', ?)", size)
			exec("UPDATE releases SET size = ?", size*20)
			exec("UPDATE downloaders SET adapter = ?", c.adapter)
			if c.confirmed {
				exec("UPDATE downloads SET partial_tracks = 1")
			}
			if !c.whole {
				exec("UPDATE downloads SET slot_ids = json_array(?)", w.slots[0])
				exec("UPDATE slots SET state = 'in_library', active_download_id = NULL WHERE id != ?", w.slots[0])
			}
			imp, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
			if err != nil {
				t.Fatal(err)
			}
			_, err = os.Stat(filepath.Join(w.lib, "Lab Band", "First Light (2020)", "01 - Dawn.flac"))
			if (err == nil) != c.want {
				t.Fatalf("placed %v, want %v: %+v", err == nil, c.want, imp.Plan)
			}
			if !c.want && !strings.Contains(strings.Join(imp.Plan[0].Why, " "), "likely a fake") {
				t.Fatalf("refused for %v", imp.Plan[0].Why)
			}
			if !c.whole {
				for _, i := range []int{1, 2} {
					if st := w.state(t, i); st != mediafiles.SlotInLibrary {
						t.Fatalf("track %d became %s", i+1, st)
					}
				}
			}
		})
	}
}
