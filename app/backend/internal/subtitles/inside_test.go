package subtitles

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/container"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/sites/fakesite"
)

const (
	movieEN   = "The Lantern (2010)/The Lantern (2010) 1080p BluRay.en.srt"
	movieENHI = "The Lantern (2010)/The Lantern (2010) 1080p BluRay.en.hi.srt"
)

func saveInsideOn(t *testing.T, f *fix, on bool) {
	t.Helper()
	set := ReadSettings(context.Background(), f.st.Read())
	set.SaveBuiltIn = on
	if err := SaveSettings(context.Background(), f.st, set, domain.System); err != nil {
		t.Fatal(err)
	}
}

func besideRows(t *testing.T, f *fix) []Subtitle {
	t.Helper()
	rows, err := ListFor(context.Background(), f.st.Read(), f.movieFile)
	if err != nil {
		t.Fatal(err)
	}
	var out []Subtitle
	for _, r := range rows {
		if r.Place == "beside" && r.State == "present" {
			out = append(out, r)
		}
	}
	return out
}

// With the switch on, the wanted text track lands beside the video with its
// own lines and times, no site is asked, and a second search does nothing.
func TestInside_SavedBesideWithoutAskingASite(t *testing.T) {
	f := newFix(t)
	track := labMovie(t, f)
	site := fakesite.Lab()
	s, _ := svc(t, f, site)
	ctx := context.Background()
	wishAll(t, f, Want{Language: "en"}, Want{Language: "es", Forced: true})
	saveInsideOn(t, f, true)
	res, err := s.Search(ctx, f.movieFile, SearchOptions{}, domain.System)
	if err != nil || len(res.Outcomes) != 2 || res.Outcomes[0].Result != "saved" || res.Outcomes[0].Path != movieEN || res.Outcomes[1].Result != "saved" {
		t.Fatalf("%+v %v", res.Outcomes, err)
	}
	if site.Searches != 0 {
		t.Fatalf("asked a site %d times", site.Searches)
	}
	src, err := container.ExtractText(ctx, f.abs(movieRel), track)
	if err != nil {
		t.Fatal(err)
	}
	got := readCues(t, f.abs(movieEN))
	if len(got) != len(src) {
		t.Fatalf("%d cues, the track has %d", len(got), len(src))
	}
	for i := range got {
		if got[i] != src[i] {
			t.Errorf("cue %d: %+v, the track has %+v", i, got[i], src[i])
		}
	}
	if _, err := os.Stat(f.abs("The Lantern (2010)/The Lantern (2010) 1080p BluRay.es.forced.srt")); err != nil {
		t.Error(err)
	}
	rows := besideRows(t, f)
	if len(rows) != 2 || rows[0].Origin != "fetched" || rows[0].TrackIndex == nil || *rows[0].TrackIndex != track || rows[0].Made != nil || rows[0].Score != nil {
		t.Fatalf("rows %+v", rows)
	}
	if n := len(eventsOf(t, f.st, EventSaved)); n != 2 {
		t.Errorf("%d saved Events", n)
	}
	res, err = s.Search(ctx, f.movieFile, SearchOptions{Better: true}, domain.System)
	if err != nil || len(res.Outcomes) != 0 || site.Searches != 0 {
		t.Errorf("second search: %+v %v, %d site searches", res.Outcomes, err, site.Searches)
	}
}

// A wish for hearing-impaired subtitles takes the SDH track.
func TestInside_HearingImpairedTakesTheSDHTrack(t *testing.T) {
	f := newFix(t)
	labMovie(t, f)
	s, _ := svc(t, f, fakesite.Lab())
	wishAll(t, f, Want{Language: "en", HearingImpaired: HIOnly})
	saveInsideOn(t, f, true)
	res, err := s.Search(context.Background(), f.movieFile, SearchOptions{}, domain.System)
	if err != nil || len(res.Outcomes) != 1 || res.Outcomes[0].Path != movieENHI {
		t.Fatalf("%+v %v", res.Outcomes, err)
	}
}

// A commentary track is no stand-in for the film's own lines, so the sites are
// asked instead.
func TestInside_CommentaryIsLeftToTheSites(t *testing.T) {
	f := newFix(t)
	labMovie(t, f)
	b, err := os.ReadFile(f.abs(movieRel))
	if err != nil {
		t.Fatal(err)
	}
	named := bytes.Replace(b, []byte("English SDH"), []byte("Commentary "), 1)
	if bytes.Equal(b, named) {
		t.Fatal("the lab file has no track named English SDH")
	}
	if err := os.WriteFile(f.abs(movieRel), named, 0o644); err != nil {
		t.Fatal(err)
	}
	site := fakesite.Lab()
	s, _ := svc(t, f, site)
	wishAll(t, f, Want{Language: "en", HearingImpaired: HIOnly})
	saveInsideOn(t, f, true)
	if _, err := s.Search(context.Background(), f.movieFile, SearchOptions{}, domain.System); err != nil {
		t.Fatal(err)
	}
	if site.Searches != 1 {
		t.Fatalf("%d site searches", site.Searches)
	}
	for _, r := range besideRows(t, f) {
		if r.TrackIndex != nil {
			t.Fatalf("saved the commentary: %+v", r)
		}
	}
}

// A track that can't be read leaves the language to the sites.
func TestInside_UnreadableTrackFallsBackToTheSites(t *testing.T) {
	f := newFix(t)
	labMovie(t, f)
	site := fakesite.Lab()
	s, _ := svc(t, f, site)
	ctx := context.Background()
	wishAll(t, f, Want{Language: "en"})
	saveInsideOn(t, f, true)
	if _, err := s.Look(ctx, f.movieFile, domain.System); err != nil {
		t.Fatal(err)
	}
	// The same size and time keep the recorded tracks while the bytes are gone.
	st, err := os.Stat(f.abs(movieRel))
	if err != nil {
		t.Fatal(err)
	}
	sameSizeSameTime(t, f.abs(movieRel), bytes.Repeat([]byte{0}, int(st.Size())))
	res, err := s.Search(ctx, f.movieFile, SearchOptions{}, domain.System)
	if err != nil || site.Searches != 1 || len(res.Outcomes) != 1 || res.Outcomes[0].Result != "saved" || res.Outcomes[0].Site == "" {
		t.Fatalf("%+v %v, %d site searches", res.Outcomes, err, site.Searches)
	}
}

// Turning the saved file down keeps that track from being saved again.
func TestInside_TurnedDownIsNotSavedAgain(t *testing.T) {
	f := newFix(t)
	labMovie(t, f)
	s, _ := svc(t, f, &fakesite.Site{})
	ctx := context.Background()
	wishAll(t, f, Want{Language: "en", HearingImpaired: HIOnly})
	saveInsideOn(t, f, true)
	if _, err := s.Search(ctx, f.movieFile, SearchOptions{}, domain.System); err != nil {
		t.Fatal(err)
	}
	rows := besideRows(t, f)
	if len(rows) != 1 {
		t.Fatalf("rows %+v", rows)
	}
	if err := s.TurnDown(ctx, rows[0].ID, "", domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Search(ctx, f.movieFile, SearchOptions{}, domain.System); err != nil {
		t.Fatal(err)
	}
	if rows := besideRows(t, f); len(rows) != 0 {
		t.Fatalf("saved again: %+v", rows)
	}
}

// Someone's own subtitle beside the video meets the wish and is left alone.
func TestInside_LeavesAPersonsFileAlone(t *testing.T) {
	f := newFix(t)
	labMovie(t, f)
	s, _ := svc(t, f, fakesite.Lab())
	wishAll(t, f, Want{Language: "en"})
	saveInsideOn(t, f, true)
	own := []byte("1\n00:00:01,000 --> 00:00:02,000\nmine\n")
	if err := os.WriteFile(f.abs(movieEN), own, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := s.Search(context.Background(), f.movieFile, SearchOptions{}, domain.System)
	if err != nil || len(res.Outcomes) != 0 {
		t.Fatalf("%+v %v", res.Outcomes, err)
	}
	if b, _ := os.ReadFile(f.abs(movieEN)); !bytes.Equal(b, own) {
		t.Fatalf("overwritten: %s", b)
	}
}

// Switching it on lists Files already looked at as missing, and off takes them
// off again. In a look-only folder, where nothing is written, the track counts.
func TestInside_SwitchLooksAtFilesAgain(t *testing.T) {
	f := newFix(t)
	labMovie(t, f)
	s := &Service{Store: f.st}
	ctx := context.Background()
	wishAll(t, f, Want{Language: "en"})
	stale := func() bool {
		t.Helper()
		ids, err := s.staleFiles(ctx, 100, nil, map[int64]bool{f.ep1File: true, f.ep2File: true})
		if err != nil {
			t.Fatal(err)
		}
		return len(ids) == 1 && ids[0] == f.movieFile
	}
	missing := func() int {
		t.Helper()
		st, err := s.Look(ctx, f.movieFile, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		return len(st.Missing)
	}
	if n := missing(); n != 0 || stale() {
		t.Fatalf("off: %d missing, stale %v", n, stale())
	}
	saveInsideOn(t, f, true)
	if !stale() {
		t.Fatal("switching on did not ask for a new look")
	}
	if n := missing(); n != 1 {
		t.Fatalf("on: %d missing", n)
	}
	saveInsideOn(t, f, true)
	if stale() {
		t.Fatal("saving the same settings asked for a new look")
	}
	setLookOnly(t, f, true)
	if n := missing(); n != 0 {
		t.Fatalf("look-only: %d missing", n)
	}
	setLookOnly(t, f, false)
	saveInsideOn(t, f, false)
	if !stale() || missing() != 0 {
		t.Fatal("switching off left the language missing")
	}
}

// A picture track in the same language does not hide the text one.
func TestUnsavedInside_PictureBesideText(t *testing.T) {
	en := []Want{{Language: "en", HearingImpaired: HINormal}}
	pgs := Have{Language: "en", Place: "built_in", Codec: "S_HDMV/PGS", Picture: true}
	srt := Have{Language: "en", Place: "built_in", Codec: "S_TEXT/UTF8"}
	mp4 := Have{Language: "en", Place: "built_in", Codec: "tx3g"}
	file := Have{Language: "en", Place: "beside", Path: "a.en.srt"}
	for _, c := range []struct {
		name  string
		haves []Have
		want  int
	}{
		{"nothing", nil, 1},
		{"picture only", []Have{pgs}, 0},
		{"picture and text", []Have{pgs, srt}, 1},
		{"text in an MP4, which can't be read", []Have{mp4}, 0},
		{"text and a file beside", []Have{srt, file}, 0},
	} {
		if got := len(unsavedInside(en, c.haves)); got != c.want {
			t.Errorf("%s: %d missing, want %d", c.name, got, c.want)
		}
	}
}

func setLookOnly(t *testing.T, f *fix, on bool) {
	t.Helper()
	if err := f.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE library_folders SET look_only = ?", on)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
