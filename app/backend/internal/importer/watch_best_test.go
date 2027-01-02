package importer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// dropped writes files into a watched folder, all there for an hour but those
// in fresh.
func dropped(t *testing.T, dir string, sizes map[string]int, fresh ...string) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	for name, size := range sizes {
		p := filepath.Join(dir, name)
		write(t, p, size)
		if !slices.Contains(fresh, name) {
			_ = os.Chtimes(p, old, old)
		}
	}
}

// left lists the files of dir still there.
func left(t *testing.T, dir string) []string {
	t.Helper()
	out := []string{}
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

// judgedBy gives every Version the rules.
func judgedBy(t *testing.T, s *database.Store, rules mediafiles.PickRulesBody) {
	t.Helper()
	raw, err := json.Marshal(rules)
	if err != nil {
		t.Fatal(err)
	}
	execAll(t, s, []any{"UPDATE pick_rules SET body = ?", string(raw)})
}

func watchOnce(t *testing.T, s *database.Store, dirs ...string) {
	t.Helper()
	if _, err := SaveWatchFolders(context.Background(), s, dirs, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := (&Importer{Store: s}).WatchPass(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Of two files for one episode the better one by the Quality Rules goes in,
// whatever their names' order.
func TestWatchPassTakesTheBetterCopy(t *testing.T) {
	const sd, hd, uhd = "Copper.Valley.S01E01.720p.WEB.H264-AAA.mkv", "Copper.Valley.S01E01.1080p.WEB.H264-ZZZ.mkv", "Copper.Valley.S01E01.2160p.WEB.H265-BBB.mkv"
	const proper = "Copper.Valley.S01E01.PROPER.1080p.WEB.H264-ZZZ.mkv"
	for _, c := range []struct {
		name  string
		files map[string]int
		in    string
	}{
		{"one on the never list", map[string]int{hd: 2048, "Copper.Valley.S01E01.3D.1080p.BluRay.x264-AAA.mkv": 4096}, hd},
		{"hardcoded subtitles", map[string]int{hd: 2048, "Copper.Valley.S01E01.1080p.WEB.HC.H264-AAA.mkv": 4096}, hd},
		{"a file with two episodes", map[string]int{hd: 2048, "Copper.Valley.S01E01E02.1080p.WEB.H264-AAA.mkv": 4096}, hd},
		{"higher step", map[string]int{sd: 4096, hd: 2048}, hd},
		{"a step the rules leave out", map[string]int{uhd: 4096, hd: 2048}, hd},
		{"a fixed copy", map[string]int{hd: 4096, proper: 2048}, proper},
		{"the larger one", map[string]int{hd: 2048, "Copper.Valley.S01E01.1080p.WEB.H264-ZZZ.mp4": 4096}, "Copper.Valley.S01E01.1080p.WEB.H264-ZZZ.mp4"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, drop := showSetup(t, nil), t.TempDir()
			judgedBy(t, w.s, mediafiles.GoodEveryday())
			dropped(t, drop, c.files)
			watchOnce(t, w.s, drop)
			if got := left(t, drop); len(got) != len(c.files)-1 || slices.Contains(got, c.in) {
				t.Fatalf("still in the watched folder: %v, want all but %s", got, c.in)
			}
			if f := w.file(t, *w.slot(t, 1).FileID); f.ReleaseName == nil || *f.ReleaseName != releaseStem(c.in) {
				t.Fatalf("imported %+v", f.ReleaseName)
			}
		})
	}
}

// Rules that put points first choose by points.
func TestWatchPassFollowsPointsFirst(t *testing.T) {
	const sd, hd = "Copper.Valley.S01E01.720p.WEB.H265-AAA.mkv", "Copper.Valley.S01E01.1080p.WEB.H264-ZZZ.mkv"
	for order, want := range map[string]string{"points_then_quality": hd, "quality_then_points": sd} {
		w, drop := showSetup(t, nil), t.TempDir()
		rules := mediafiles.GoodEveryday()
		rules.Order, rules.Traits = order, []mediafiles.TraitPoints{{Trait: "hevc", Points: 100}}
		judgedBy(t, w.s, rules)
		dropped(t, drop, map[string]int{sd: 2048, hd: 2048})
		watchOnce(t, w.s, drop)
		if got := left(t, drop); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: left %v, want %s", order, got, want)
		}
	}
}

// A file whose folder alone names its quality is judged by that.
func TestWatchPassReadsTheFolderQuality(t *testing.T) {
	const sd = "Copper.Valley.S01E01.720p.WEB.H264-AAA.mkv"
	w, drop := showSetup(t, nil), t.TempDir()
	judgedBy(t, w.s, mediafiles.GoodEveryday())
	pack := filepath.Join(drop, "Copper.Valley.S01.1080p.WEB-DL.H264-ZZZ")
	dropped(t, drop, map[string]int{sd: 4096})
	dropped(t, pack, map[string]int{"Copper.Valley.S01E01.mkv": 2048})
	watchOnce(t, w.s, drop)
	if !slices.Contains(left(t, drop), sd) || len(left(t, pack)) != 0 {
		t.Fatalf("left %v and %v, want only %s", left(t, drop), left(t, pack), sd)
	}
}

// The better copy is chosen across watched folders too, one inside the other
// included.
func TestWatchPassTakesTheBetterCopyAcrossFolders(t *testing.T) {
	const sd, hd = "Copper.Valley.S01E01.720p.WEB.H264-AAA.mkv", "Copper.Valley.S01E01.1080p.WEB.H264-ZZZ.mkv"
	w, a := showSetup(t, nil), t.TempDir()
	b := filepath.Join(a, "more")
	dropped(t, a, map[string]int{sd: 2048})
	dropped(t, b, map[string]int{hd: 2048})
	watchOnce(t, w.s, a, b)
	if len(left(t, b)) != 0 || !slices.Contains(left(t, a), sd) {
		t.Fatalf("left %v and %v, want only %s", left(t, a), left(t, b), sd)
	}
}

// A copy waits while another one for the same episode is still being copied in;
// other episodes do not.
func TestWatchPassWaitsForACopyStillArriving(t *testing.T) {
	const sd, hd = "Copper.Valley.S01E01.720p.WEB.H264-AAA.mkv", "Copper.Valley.S01E01.1080p.WEB.H264-ZZZ.mkv"
	w, drop := showSetup(t, nil), t.TempDir()
	dropped(t, drop, map[string]int{sd: 2048, hd: 2048, ep(2): 2048}, hd)
	watchOnce(t, w.s, drop)
	if got := left(t, drop); !slices.Equal(got, []string{hd, sd}) {
		t.Fatalf("left %v while the better copy is being copied", got)
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(filepath.Join(drop, hd), old, old)
	watchOnce(t, w.s, drop)
	if got := left(t, drop); !slices.Equal(got, []string{sd}) {
		t.Fatalf("left %v once it was there", got)
	}
}

// A file dated in the future is not being copied, so nothing waits for it.
func TestWatchPassDoesNotWaitForAFutureDate(t *testing.T) {
	const sd, hd = "Copper.Valley.S01E01.720p.WEB.H264-AAA.mkv", "Copper.Valley.S01E01.1080p.WEB.H264-ZZZ.mkv"
	w, drop := showSetup(t, nil), t.TempDir()
	dropped(t, drop, map[string]int{sd: 2048, hd: 2048})
	later := time.Now().Add(24 * time.Hour)
	_ = os.Chtimes(filepath.Join(drop, hd), later, later)
	watchOnce(t, w.s, drop)
	if got := left(t, drop); !slices.Equal(got, []string{hd}) {
		t.Fatalf("left %v", got)
	}
}

// The copy left behind is still taken while the episode has no file, as when the
// better one could not be placed.
func TestWatchPassTriesTheOtherCopyLater(t *testing.T) {
	const sd, hd = "Copper.Valley.S01E01.720p.WEB.H264-AAA.mkv", "Copper.Valley.S01E01.1080p.WEB.H264-ZZZ.mkv"
	w, drop := showSetup(t, nil), t.TempDir()
	dropped(t, drop, map[string]int{sd: 2048, hd: 2048})
	watchOnce(t, w.s, drop)
	execAll(t, w.s, []any{"UPDATE slots SET file_id = NULL, state = 'wanted' WHERE id = ?", w.slots[1]})
	watchOnce(t, w.s, drop)
	if got := left(t, drop); len(got) != 0 {
		t.Fatalf("left %v", got)
	}
}

// A track's format is read from the file, as its name carries none.
func TestCopyRankOfTracks(t *testing.T) {
	dir := t.TempDir()
	dropped(t, dir, map[string]int{"01 Song.mp3": 4096, "01 Song.flac": 2048})
	rank := func(name string) []int64 {
		f := watchFound{item: ByHandItem{Path: filepath.Join(dir, name)}, sure: 1}
		return copyRank(f, "track", mediafiles.Version{}, mediafiles.Title{}, mediafiles.AnyMusic())
	}
	if mp3, flac := rank("01 Song.mp3"), rank("01 Song.flac"); slices.Compare(flac, mp3) <= 0 {
		t.Fatalf("flac %v, mp3 %v", flac, mp3)
	}
}
