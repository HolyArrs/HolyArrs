package subtitles

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// #2679: a video replaced in place is looked at again once a rescan has read
// it, also when that rescan ran before the update to this version, and one
// look settles it.
func TestStaleFiles_VideoReplacedInPlace(t *testing.T) {
	f := newFix(t)
	ctx := context.Background()
	s := &Service{Store: f.st}
	video := filepath.Join(f.lib, "The Lantern (2010)", "The Lantern (2010) 1080p BluRay.mkv")
	exec := func(q string, args ...any) {
		t.Helper()
		if err := f.st.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	// rescanned stores what a rescan at that time reads from the video.
	rescanned := func(at time.Time) {
		t.Helper()
		st, err := os.Stat(video)
		if err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE files SET size = ?, media_info = json_object('inspection_size', ?, 'inspection_modified', ?), updated_at = ? WHERE id = ?`,
			st.Size(), st.Size(), strconv.FormatInt(st.ModTime().UnixNano(), 10), database.FormatTime(at), f.movieFile)
	}
	stale := func(when string, want bool) {
		t.Helper()
		ids, err := s.staleFiles(ctx, 100, nil, map[int64]bool{})
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(ids, f.movieFile) != want {
			t.Fatalf("%s: stale files %v, want the movie listed: %v", when, ids, want)
		}
	}
	look := func() {
		t.Helper()
		if _, err := s.Look(ctx, f.movieFile, domain.System); err != nil {
			t.Fatal(err)
		}
	}

	stale("never looked at, nothing wanted", false)
	look()
	rescanned(now().Add(time.Hour))
	stale("the same video read again", false)

	exec(`INSERT INTO subtitles (created_at, created_by, updated_at, updated_by, file_id, language, place, track_index, codec, origin, state)
		SELECT updated_at, created_by, updated_at, updated_by, id, 'fr', 'built_in', 2, 'S_TEXT/UTF8', 'found', 'present' FROM files WHERE id = ?`, f.movieFile)
	if err := os.WriteFile(video, []byte("another video, without the French track"), 0o644); err != nil {
		t.Fatal(err)
	}
	stale("replaced, not rescanned yet", false)
	rescanned(now())
	stale("replaced and rescanned", true)
	// Nothing shows the old track while the look waits, or while Subtitles is off.
	var file mediafiles.File
	if err := database.Get(ctx, f.st.Read(), "files", f.movieFile, &file); err != nil {
		t.Fatal(err)
	}
	if err := AddPresent(ctx, f.st.Read(), &file); err != nil {
		t.Fatal(err)
	}
	if got := file.MediaInfo["subtitle_languages"]; got != nil {
		t.Fatalf("still shows %v", got)
	}
	look()
	stale("looked at again", false)
	var n int
	if err := f.st.Read().QueryRow("SELECT count(*) FROM subtitles WHERE file_id = ? AND place = 'built_in'", f.movieFile).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d tracks of the old video still listed (%v)", n, err)
	}

	// The same size with another modified time is another video too.
	later := time.Now().Add(-time.Hour)
	if err := os.Chtimes(video, later, later); err != nil {
		t.Fatal(err)
	}
	rescanned(now())
	stale("same size, other time", true)
	look()

	// A video that changes again after the rescan is not looked at over and over.
	if err := os.WriteFile(video, []byte("a third video"), 0o644); err != nil {
		t.Fatal(err)
	}
	look()
	stale("changed since the rescan", false)
}

// In a look-only folder a search saves nothing, but it still lists what is
// there, so the Job is done and the file is not picked again.
func TestHandleSearch_LookOnlyLooks(t *testing.T) {
	f := newFix(t)
	ctx := context.Background()
	s := &Service{Store: f.st}
	if err := f.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE library_folders SET look_only = 1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r := &jobs.Run{Job: jobs.Job{Subject: &domain.Subject{Type: "file", ID: f.movieFile}}}
	if err := s.handleSearch(ctx, r); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := f.st.Read().QueryRow("SELECT count(*) FROM subtitle_looks WHERE file_id = ?", f.movieFile).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d looks (%v), want 1", n, err)
	}
}

// A rescan of the Library asks for a look, so videos replaced in place are
// listed right after it.
func TestOnEvent_RescanQueuesLook(t *testing.T) {
	var kinds []string
	s := &Service{Enqueue: func(_ context.Context, kind string, _ *domain.Subject, _ map[string]any, _ string) error {
		kinds = append(kinds, kind)
		return nil
	}}
	s.OnEvent(domain.Event{Kind: domain.EventLibraryRescanned})
	if !slices.Equal(kinds, []string{KindLook}) {
		t.Fatalf("queued %v, want one look", kinds)
	}
}

// upgraded is the movie after a better copy replaced it, with the subtitles
// the app saved for the old video held aside as the subtitles module does it.
type upgraded struct {
	*fix
	t          *testing.T
	s          *Service
	dir        string // the movie's folder
	oldV, newV string // where each video was placed
	newID      int64
}

const oldMovie = "The Lantern (2010)/The Lantern (2010) 1080p BluRay.mkv"

func (u *upgraded) write(rel, text string) {
	u.t.Helper()
	if err := os.MkdirAll(filepath.Dir(u.abs(rel)), 0o755); err != nil {
		u.t.Fatal(err)
	}
	if err := os.WriteFile(u.abs(rel), []byte(text), 0o644); err != nil {
		u.t.Fatal(err)
	}
}

func (u *upgraded) exec(q string, args ...any) int64 {
	u.t.Helper()
	var id int64
	if err := u.st.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(q, args...)
		if err == nil {
			id, err = res.LastInsertId()
		}
		return err
	}); err != nil {
		u.t.Fatal(err)
	}
	return id
}

// saved puts a subtitle the app saved beside the video rel of file.
func (u *upgraded) saved(file int64, rel, lang, origin, text string) string {
	u.t.Helper()
	sub := SubtitleName(rel, lang, false, false, "hi", "srt")
	u.savedAs(file, sub, lang, origin, text)
	return sub
}

func (u *upgraded) savedAs(file int64, sub, lang, origin, text string) {
	u.t.Helper()
	u.write(sub, text)
	ts := database.FormatTime(now())
	u.exec(`INSERT INTO subtitles (created_at, created_by, updated_at, updated_by, file_id, language, place, relative_path, origin, state)
		VALUES (?, ?, ?, ?, ?, ?, 'beside', ?, ?, 'present')`, ts, sysActor, ts, sysActor, file, lang, sub, origin)
}

func newUpgraded(t *testing.T, newVideo string, langs ...string) *upgraded {
	t.Helper()
	u := newMovie(t)
	for _, l := range langs {
		u.saved(u.movieFile, u.oldV, l, "fetched", "old "+l)
	}
	u.replace(newVideo)
	return u
}

// newMovie is the movie before any upgrade.
func newMovie(t *testing.T) *upgraded {
	t.Helper()
	f := newFix(t)
	s := &Service{Store: f.st, Enqueue: func(context.Context, string, *domain.Subject, map[string]any, string) error { return nil }}
	u := &upgraded{fix: f, t: t, s: s, dir: "The Lantern (2010)", oldV: oldMovie}
	u.write(u.oldV, "old video")
	f.st.OnEvent(s.OnEvent)
	return u
}

// replace puts the video newVideo in the place of the old one.
func (u *upgraded) replace(newVideo string) {
	t, f, ctx := u.t, u.fix, context.Background()
	t.Helper()
	u.newV = u.dir + "/" + newVideo
	held, err := importer.HoldPath(f.lib, u.oldV, now())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(held), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(u.abs(u.oldV), held); err != nil {
		t.Fatal(err)
	}
	moved := libRel(f.lib, held)
	u.exec("UPDATE files SET state = 'replaced', relative_path = ? WHERE id = ?", moved, f.movieFile)
	u.write(u.newV, "new video")
	ts := database.FormatTime(now())
	u.newID = u.exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, slot_ids, version_id, relative_path, added_at, release_name, origin, placed_by)
		SELECT created_at, created_by, ?, updated_by, slot_ids, version_id, ?, added_at, 'x', origin, placed_by FROM files WHERE id = ?`, ts, u.newV, f.movieFile)
	u.exec("UPDATE slots SET file_id = ? WHERE file_id = ?", u.newID, f.movieFile)
	if err := f.st.AddEvent(ctx, &domain.Event{Kind: "file_replaced", TitleID: &f.movie,
		Data: map[string]any{"old_file_id": f.movieFile, "new_file_id": u.newID, "from": u.oldV, "moved_to": moved}}); err != nil {
		t.Fatal(err)
	}
}

func (u *upgraded) restore(id int64, how, want string) {
	u.t.Helper()
	res, _, err := (&library.Service{Store: u.st}).RestoreHeld(context.Background(), []int64{id}, how, domain.System)
	if err != nil || len(res) != 1 || res[0].Result != want {
		u.t.Fatalf("restore %+v %v, want %q", res, err, want)
	}
}

// beside checks the text at rel and that file has a present subtitle there.
func (u *upgraded) beside(file int64, rel, text string) {
	u.t.Helper()
	if b, err := os.ReadFile(u.abs(rel)); string(b) != text {
		u.t.Fatalf("%s: read %q (%v), want %q", rel, b, err, text)
	}
	u.states(file, rel, "present")
}

func (u *upgraded) states(file int64, rel, want string) {
	u.t.Helper()
	var got string
	if err := u.st.Read().QueryRow("SELECT COALESCE(group_concat(state), '') FROM subtitles WHERE file_id = ? AND relative_path = ?", file, rel).Scan(&got); err != nil || got != want {
		u.t.Fatalf("rows of %s: %q (%v), want %q", rel, got, err, want)
	}
}

func (u *upgraded) gone(rel string) {
	u.t.Helper()
	if _, err := os.Lstat(u.abs(rel)); !os.IsNotExist(err) {
		u.t.Fatalf("%s is there (%v)", rel, err)
	}
}

func (u *upgraded) heldSubs() []string {
	m, _ := filepath.Glob(filepath.Join(u.lib, importer.HoldingDir, "*", u.dir, "*.srt*"))
	return m
}

// A restore of the replaced video brings every subtitle held with it back, an
// uploaded one too.
func TestRestore_BringsSubtitlesBack(t *testing.T) {
	u := newUpgraded(t, "The Lantern (2010) 2160p WEB.mkv", "en", "fr")
	u.exec("UPDATE subtitles SET origin = 'by_hand' WHERE language = 'fr'")
	en := SubtitleName(u.oldV, "en", false, false, "hi", "srt")
	fr := SubtitleName(u.oldV, "fr", false, false, "hi", "srt")
	u.gone(en)
	u.restore(u.movieFile, library.RestoreSwap, "restored")
	u.beside(u.movieFile, en, "old en")
	u.beside(u.movieFile, fr, "old fr")
}

// In a swap back the newer copy's subtitle is held first, even under the same
// name, and comes back when the swap is undone. So on every round.
func TestRestore_SwapKeepsBothCopiesSubtitles(t *testing.T) {
	u := newUpgraded(t, "The Lantern (2010) 1080p BluRay.mp4", "en")
	sub := SubtitleName(u.oldV, "en", false, false, "hi", "srt")
	u.gone(sub)
	newSub := u.saved(u.newID, u.newV, "en", "fetched", "new en")
	if newSub != sub {
		t.Fatalf("setup: %s and %s differ", newSub, sub)
	}
	var early, queued int
	u.s.Enqueue = func(_ context.Context, _ string, subj *domain.Subject, _ map[string]any, _ string) error {
		queued++
		if _, err := os.Stat(u.abs(sub)); err != nil {
			early++
		}
		return nil
	}
	for round := range 3 {
		u.restore(u.movieFile, library.RestoreSwap, "restored")
		u.beside(u.movieFile, sub, "old en")
		u.states(u.newID, sub, "replaced")
		u.restore(u.newID, library.RestoreSwap, "restored")
		u.beside(u.newID, sub, "new en")
		u.states(u.movieFile, sub, "replaced")
		if held := u.heldSubs(); len(held) != 1 {
			t.Fatal(fmt.Sprint("round ", round, ": held ", held))
		}
	}
	if queued != 6 || early != 0 {
		t.Fatalf("%d searches queued, %d before the subtitle was back", queued, early)
	}
}

// A video restored under a free name takes its subtitle's name along.
func TestRestore_KeepBothRenamesTheSubtitle(t *testing.T) {
	u := newUpgraded(t, "The Lantern (2010) 1080p BluRay.mkv", "en")
	newSub := u.saved(u.newID, u.newV, "en", "fetched", "new en")
	u.restore(u.movieFile, library.RestoreBoth, "restored")
	u.beside(u.movieFile, "The Lantern (2010)/The Lantern (2010) 1080p BluRay (2).en.srt", "old en")
	u.beside(u.newID, newSub, "new en")
}

// A file already at the name stays, and the held subtitle keeps waiting.
func TestRestore_NeverOverwritesASubtitle(t *testing.T) {
	u := newUpgraded(t, "The Lantern (2010) 2160p WEB.mkv", "en", "fr")
	en := SubtitleName(u.oldV, "en", false, false, "hi", "srt")
	fr := SubtitleName(u.oldV, "fr", false, false, "hi", "srt")
	u.write(en, "someone's own")
	u.restore(u.movieFile, library.RestoreBoth, "restored")
	if b, _ := os.ReadFile(u.abs(en)); string(b) != "someone's own" {
		t.Fatalf("overwritten: %q", b)
	}
	u.states(u.movieFile, en, "replaced")
	u.beside(u.movieFile, fr, "old fr")
	if held := u.heldSubs(); len(held) != 1 {
		t.Fatal("held ", held)
	}
}

// A held subtitle that was emptied leaves its row alone; the others come back.
func TestRestore_HeldSubtitleGone(t *testing.T) {
	u := newUpgraded(t, "The Lantern (2010) 2160p WEB.mkv", "en", "fr")
	for _, p := range u.heldSubs() {
		if filepath.Base(p) == filepath.Base(SubtitleName(u.oldV, "en", false, false, "hi", "srt")) {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
	}
	u.restore(u.movieFile, library.RestoreBoth, "restored")
	u.states(u.movieFile, SubtitleName(u.oldV, "en", false, false, "hi", "srt"), "replaced")
	u.beside(u.movieFile, SubtitleName(u.oldV, "fr", false, false, "hi", "srt"), "old fr")
}

// A subtitle turned down after the video came back stays away when the video
// is replaced and restored again, though its old Event names where it now is.
func TestRestore_TurnedDownStaysAway(t *testing.T) {
	u := newUpgraded(t, "The Lantern (2010) 2160p WEB.mkv", "en", "fr")
	en := SubtitleName(u.oldV, "en", false, false, "hi", "srt")
	fr := SubtitleName(u.oldV, "fr", false, false, "hi", "srt")
	u.restore(u.movieFile, library.RestoreBoth, "restored")
	u.beside(u.movieFile, en, "old en")
	held, err := importer.HoldPath(u.lib, en, now())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(u.abs(en), held); err != nil {
		t.Fatal(err)
	}
	u.exec("UPDATE subtitles SET state = 'replaced' WHERE relative_path = ?", en)
	u.replace("The Lantern (2010) 2160p Remux.mkv")
	u.restore(u.movieFile, library.RestoreBoth, "restored")
	u.beside(u.movieFile, fr, "old fr")
	u.gone(en)
	u.states(u.movieFile, en, "replaced")
}

// Forced and hearing-impaired names come back as they were, also when the
// holding folder added a number to them, with or without a row named.
func TestRestore_ForcedHearingImpairedAndNumberedNames(t *testing.T) {
	for _, older := range []bool{false, true} {
		u := newMovie(t)
		base := strings.TrimSuffix(u.oldV, ".mkv")
		forced, hi := base+".en.forced.srt", base+".en.hi.srt"
		u.savedAs(u.movieFile, forced, "en", "fetched", "forced")
		u.savedAs(u.movieFile, hi, "en", "fetched", "hearing")
		taken := importer.HoldingDir + "/" + now().UTC().Format("2006-01-02") + "/" + forced
		u.write(taken, "held before")
		u.replace("The Lantern (2010) 2160p WEB.mkv")
		u.gone(forced)
		if _, err := os.Stat(u.abs(taken + ".1")); err != nil {
			t.Fatal("setup: not held under a numbered name: ", err)
		}
		if older {
			if err := u.st.WriteEvents(context.Background(), func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE events SET data = json_remove(data, '$.subtitle_id') WHERE kind = ?", EventHeldWithVideo)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		u.restore(u.movieFile, library.RestoreBoth, "restored")
		u.beside(u.movieFile, forced, "forced")
		u.beside(u.movieFile, hi, "hearing")
	}
}

// A subtitle whose file was missing at the upgrade names no held place, so
// another file at that place later is not taken for it.
func TestRestore_MissingAtUpgradeHasNoEvent(t *testing.T) {
	u := newMovie(t)
	sub := u.saved(u.movieFile, u.oldV, "en", "fetched", "old en")
	fr := u.saved(u.movieFile, u.oldV, "fr", "fetched", "old fr")
	if err := os.Remove(u.abs(sub)); err != nil {
		t.Fatal(err)
	}
	u.replace("The Lantern (2010) 2160p WEB.mkv")
	u.write(importer.HoldingDir+"/"+now().UTC().Format("2006-01-02")+"/"+sub, "another copy's")
	u.restore(u.movieFile, library.RestoreBoth, "restored")
	u.beside(u.movieFile, fr, "old fr")
	u.gone(sub)
	u.states(u.movieFile, sub, "replaced")
}

// Events written by an older version name no row and are matched by place.
func TestRestore_OlderHeldEvent(t *testing.T) {
	u := newUpgraded(t, "The Lantern (2010) 2160p WEB.mkv", "en")
	if err := u.st.WriteEvents(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE events SET data = json_remove(data, '$.subtitle_id') WHERE kind = ?", EventHeldWithVideo)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	u.restore(u.movieFile, library.RestoreBoth, "restored")
	u.beside(u.movieFile, SubtitleName(u.oldV, "en", false, false, "hi", "srt"), "old en")
}

func TestUnheld(t *testing.T) {
	for in, want := range map[string]string{
		".holyarrs-replaced/2026-01-02/A/b.en.srt":   "A/b.en.srt",
		".holyarrs-replaced/2026-01-02/A/b.en.srt.1": "A/b.en.srt",
		".holyarrs-replaced/2026-01-02/b.mkv.12":     "b.mkv",
	} {
		if got := unheld(in); got != want {
			t.Errorf("unheld(%q) = %q, want %q", in, got, want)
		}
	}
}
