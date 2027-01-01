package subtitles

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/sites/fakesite"
)

const theirs = "1\n00:00:01,000 --> 00:00:02,000\nFrom another app\n\n"

// foundFix is a movie with an English subtitle another app left beside it.
type foundFix struct {
	*fix
	s   *Service
	q   *[]queued
	rel string
}

func newFound(t *testing.T, format, text string) *foundFix {
	t.Helper()
	f := newFix(t)
	s, q := svc(t, f, fakesite.Lab())
	fc, err := s.load(context.Background(), f.movieFile)
	if err != nil {
		t.Fatal(err)
	}
	ff := &foundFix{fix: f, s: s, q: q, rel: SubtitleName(fc.file.RelativePath, "en", false, false, "hi", format)}
	wishAll(t, f, Want{Language: "en"})
	ff.write(t, ff.rel, text)
	return ff
}

func (f *foundFix) write(t *testing.T, rel, text string) {
	t.Helper()
	if err := os.WriteFile(f.abs(rel), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

func (f *foundFix) allow(t *testing.T, on bool) {
	t.Helper()
	set := ReadSettings(context.Background(), f.st.Read())
	set.TurnDownFound = on
	if err := SaveSettings(context.Background(), f.st, set, domain.System); err != nil {
		t.Fatal(err)
	}
}

// look reads the folder and returns the row of the file at f.rel.
func (f *foundFix) look(t *testing.T) Subtitle {
	t.Helper()
	ctx := context.Background()
	if _, err := f.s.Look(ctx, f.movieFile, domain.System); err != nil {
		t.Fatal(err)
	}
	rows, err := database.Select[Subtitle](ctx, f.st.Read(), "subtitles", "place = 'beside' AND state = 'present' AND relative_path = ?", f.rel)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%v %+v", err, rows)
	}
	*f.q = nil
	return rows[0]
}

// left fails unless the file, its row and History are as before and no search
// was queued.
func (f *foundFix) left(t *testing.T, id int64, text string) {
	t.Helper()
	b, err := os.ReadFile(f.abs(f.rel))
	if err != nil || string(b) != text {
		t.Fatalf("the file: %v %q", err, b)
	}
	var row Subtitle
	if err := database.Get(context.Background(), f.st.Read(), "subtitles", id, &row); err != nil || row.State != "present" {
		t.Fatalf("the row: %v %+v", err, row)
	}
	if len(*f.q) != 0 || len(eventsOf(t, f.st, EventTurnedDown)) != 0 {
		t.Fatalf("queued %+v", *f.q)
	}
}

// Off, which is how it starts, another app's subtitle is refused with the words
// it always was. On, it goes to the holding folder and a new one is fetched.
func TestTurnDownFound(t *testing.T) {
	f := newFound(t, "srt", theirs)
	ctx := context.Background()
	row := f.look(t)
	if row.Origin != "found" || ReadSettings(ctx, f.st.Read()).TurnDownFound {
		t.Fatalf("%+v", row)
	}
	for range 2 {
		if err := f.s.TurnDown(ctx, row.ID, "", domain.System); err == nil || err.Error() != "only a subtitle HolyArrs fetched from a site can be turned down" {
			t.Fatalf("off: %v", err)
		}
		f.left(t, row.ID, theirs)
		f.allow(t, true)
		f.allow(t, false)
	}

	f.allow(t, true)
	if err := f.s.TurnDown(ctx, row.ID, "wrong film", domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.abs(f.rel)); !os.IsNotExist(err) {
		t.Fatal("still there")
	}
	if heldWith(t, f.fix, "From another app") != 1 || len(*f.q) != 1 || (*f.q)[0].id != f.movieFile {
		t.Fatalf("held or queued: %+v", *f.q)
	}
	es := eventsOf(t, f.st, EventTurnedDown)
	if len(es) != 1 || !relInLib(es[0].Data["moved_to"]) || es[0].Data["reason"] != "wrong film" || !strings.HasSuffix(es[0].Summary, ", which another app saved") {
		t.Fatalf("%+v", es)
	}
	var n int
	if err := f.st.Read().QueryRow("SELECT count(*) FROM subtitle_turned_down").Scan(&n); err != nil || n != 0 {
		t.Fatalf("blocked %d %v", n, err)
	}
	res, err := f.s.Search(ctx, f.movieFile, SearchOptions{}, domain.System)
	if err != nil || len(res.Outcomes) != 1 || res.Outcomes[0].Result != "saved" {
		t.Fatalf("%v %+v", err, res.Outcomes)
	}
	if now := f.look(t); now.Origin != "fetched" {
		t.Fatalf("%+v", now)
	}
	if err := f.s.TurnDown(ctx, row.ID, "", domain.System); err != ErrNotBeside {
		t.Fatalf("the old row again: %v", err)
	}
}

// Nothing is taken away when no other subtitle would be looked for.
func TestTurnDownFoundOnlyWhenSearched(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		wants  []Want
		beside string // another subtitle there, by its ending
		inside bool   // an English track inside the video
		off    bool   // the search is off for movies
		sites  string // what the one site's row is changed to
		err    error
	}{
		"wanted":                    {wants: []Want{{Language: "en"}}},
		"wanted beside other ones":  {wants: []Want{{Language: "fr"}, {Language: "en"}}, beside: "fr.srt"},
		"no language":               {err: ErrNotSearched},
		"another language":          {wants: []Want{{Language: "fr"}}, err: ErrNotSearched},
		"only forced lines wanted":  {wants: []Want{{Language: "en", Forced: true}}, err: ErrNotSearched},
		"search off":                {wants: []Want{{Language: "en"}}, off: true, err: ErrNotSearched},
		"another one beside it":     {wants: []Want{{Language: "en"}}, beside: "en.ass", err: ErrNotSearched},
		"a track inside covers it":  {wants: []Want{{Language: "en"}}, inside: true, err: ErrNotSearched},
		"site off":                  {wants: []Want{{Language: "en"}}, sites: "state = 'disabled'", err: ErrNotSearched},
		"site waits for an account": {wants: []Want{{Language: "en"}}, sites: "state = 'paused', paused_until = NULL", err: ErrNotSearched},
		"site at its daily limit":   {wants: []Want{{Language: "en"}}, sites: "state = 'paused', paused_until = '2999-01-01T00:00:00.000Z'"},
		"plugin site":               {wants: []Want{{Language: "en"}}, sites: "kind = 'plugin', machine_made = 1"},
		"plugin site not let in":    {wants: []Want{{Language: "en"}}, sites: "kind = 'plugin', machine_made = 0", err: ErrNotSearched},
		"no site":                   {wants: []Want{{Language: "en"}}, sites: "delete", err: ErrNotSearched},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFound(t, "srt", theirs)
			set := ReadSettings(ctx, f.st.Read())
			set.Languages, set.SearchMovies, set.TurnDownFound = c.wants, !c.off, true
			if c.wants == nil {
				set.Languages = []Want{}
			}
			if err := SaveSettings(ctx, f.st, set, domain.System); err != nil {
				t.Fatal(err)
			}
			if c.beside != "" {
				f.write(t, strings.TrimSuffix(f.rel, "en.srt")+c.beside, theirs)
			}
			row := f.look(t)
			if c.inside {
				if err := f.st.Write(ctx, func(tx *sql.Tx) error {
					_, err := tx.ExecContext(ctx, `INSERT INTO subtitles (created_at, created_by, updated_at, updated_by, file_id, language, forced, hearing_impaired, place, track_index, codec, origin, state)
						VALUES (?, ?, ?, ?, ?, 'en', 0, 0, 'built_in', 2, 'S_TEXT/UTF8', 'found', 'present')`,
						database.FormatTime(now()), sysActor, database.FormatTime(now()), sysActor, f.movieFile)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			if c.sites != "" {
				q := "UPDATE subtitle_sites SET " + c.sites
				if c.sites == "delete" {
					q = "DELETE FROM subtitle_sites"
				}
				if err := f.st.Write(ctx, func(tx *sql.Tx) error { _, err := tx.ExecContext(ctx, q); return err }); err != nil {
					t.Fatal(err)
				}
			}
			err := f.s.TurnDown(ctx, row.ID, "", domain.System)
			if !errors.Is(err, c.err) || (c.err == nil) != (err == nil) {
				t.Fatalf("%v", err)
			}
			if c.err != nil {
				f.left(t, row.ID, theirs)
			}
		})
	}
}

// A picture .sub has an .idx next to it, so it is refused. A text .sub is not.
// An .idx or a .sup on its own is no subtitle to HolyArrs, so it has no row.
func TestTurnDownFoundPictures(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		text string
		err  error
	}{
		"pictures": {"\x00\x00\x01\xba\x44\x00\x04", ErrPictureFound},
		"text":     {"{24}{48}Hello\n", nil},
		"empty":    {"", nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFound(t, "sub", c.text)
			for _, ext := range []string{"idx", "sup"} {
				f.write(t, strings.TrimSuffix(f.rel, "sub")+ext, "x")
			}
			f.allow(t, true)
			row := f.look(t)
			var n int
			if err := f.st.Read().QueryRow("SELECT count(*) FROM subtitles WHERE place = 'beside'").Scan(&n); err != nil || n != 1 {
				t.Fatalf("%d rows %v", n, err)
			}
			if err := f.s.TurnDown(ctx, row.ID, "", domain.System); !errors.Is(err, c.err) || (c.err == nil) != (err == nil) {
				t.Fatalf("%v", err)
			}
			if c.err != nil {
				f.left(t, row.ID, c.text)
			}
		})
	}
	// One that can't be read may hold pictures if it is a .sub.
	for name, want := range map[string]bool{"a.sub": true, "a.SUB": true, "a.srt": false} {
		if got := pictureFile(filepath.Join(t.TempDir(), name)); got != want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

// The search asked for can be lost: the queue drops it beside one that is
// running, which may have read the folder already, or refuses it. The next
// scheduled run then takes the File and finds another subtitle.
func TestTurnDownFoundSearchLost(t *testing.T) {
	for name, lost := range map[string]error{"beside a running search": nil, "queue fails": errors.New("no room")} {
		t.Run(name, func(t *testing.T) {
			f := newFound(t, "srt", theirs)
			ctx := context.Background()
			f.allow(t, true)
			row := f.look(t)
			due := func() []int64 {
				t.Helper()
				ids, err := f.s.dueFiles(ctx, 10)
				if err != nil {
					t.Fatal(err)
				}
				return slices.DeleteFunc(ids, func(id int64) bool { return id != f.movieFile })
			}
			if ids := due(); len(ids) != 0 {
				t.Fatalf("due before: %v", ids)
			}
			asked := 0
			f.s.Enqueue = func(_ context.Context, kind string, _ *domain.Subject, _ map[string]any, key string) error {
				if kind != KindSearch || key != KindSearch+":"+itoa(f.movieFile) {
					t.Errorf("queued %s %s", kind, key)
				}
				asked++
				return lost
			}
			if err := f.s.TurnDown(ctx, row.ID, "", domain.System); err != nil || asked != 1 {
				t.Fatalf("%v, asked %d times", err, asked)
			}
			if ids := due(); len(ids) != 1 {
				t.Fatalf("due after: %v", ids)
			}
			res, err := f.s.Search(ctx, f.movieFile, SearchOptions{}, domain.System)
			if err != nil || len(res.Outcomes) != 1 || res.Outcomes[0].Result != "saved" {
				t.Fatalf("%v %+v", err, res.Outcomes)
			}
			if ids := due(); len(ids) != 0 {
				t.Fatalf("due at the end: %v", ids)
			}
		})
	}
}

// What is inside the video is judged as the next look will see it, not as the
// last one recorded it.
func TestTurnDownFoundInsideChanged(t *testing.T) {
	ctx := context.Background()
	video, err := os.ReadFile(filepath.Join("container", "testdata", "lab-built-in.mkv")) // has an English track
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		before, after bool // whether subtitles inside the video count, at the look and at Turn down
		replaced      bool // the video is replaced by one without tracks in between
		err           error
	}{
		"counted since":     {before: false, after: true, err: ErrNotSearched},
		"no longer counted": {before: true, after: false},
		"still counted":     {before: true, after: true, err: ErrNotSearched},
		"video replaced":    {before: true, after: true, replaced: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFound(t, "srt", theirs)
			f.write(t, movieRel, string(video))
			count := func(on bool) {
				t.Helper()
				set := ReadSettings(ctx, f.st.Read())
				set.UseBuiltIn, set.TurnDownFound = on, true
				if err := SaveSettings(ctx, f.st, set, domain.System); err != nil {
					t.Fatal(err)
				}
			}
			count(c.before)
			row := f.look(t)
			count(c.after)
			if c.replaced {
				f.write(t, movieRel, "another video")
			}
			if err := f.s.TurnDown(ctx, row.ID, "", domain.System); !errors.Is(err, c.err) || (c.err == nil) != (err == nil) {
				t.Fatalf("%v", err)
			}
			if c.err != nil {
				f.left(t, row.ID, theirs)
				return
			}
			if st, err := f.s.Look(ctx, f.movieFile, domain.System); err != nil || len(st.Missing) != 1 {
				t.Fatalf("nothing is looked for: %v %+v", err, st.Missing)
			}
		})
	}
}

// Another file can take the name in the holding folder at the last moment, such
// as the original of a Clean. It stays, and so does the subtitle.
func TestTurnDownFoundNameTaken(t *testing.T) {
	f := newFound(t, "srt", theirs)
	ctx := context.Background()
	f.allow(t, true)
	row := f.look(t)
	at := now()
	to, err := importer.HoldPath(f.lib, f.rel, at)
	if err != nil {
		t.Fatal(err)
	}
	// The folder is made after the name is chosen, and the time asked once more
	// before the file moves.
	taken := false
	now = func() time.Time {
		if _, err := os.Stat(filepath.Dir(to)); err == nil && !taken {
			taken = os.WriteFile(to, []byte("the original"), 0o666) == nil
		}
		return at
	}
	t.Cleanup(func() { now = func() time.Time { return time.Now().UTC() } })
	if err := f.s.TurnDown(ctx, row.ID, "", domain.System); !errors.Is(err, os.ErrExist) || !taken {
		t.Fatalf("%v, taken %t", err, taken)
	}
	if b, err := os.ReadFile(to); err != nil || string(b) != "the original" {
		t.Fatalf("what was held is gone: %v %q", err, b)
	}
	f.left(t, row.ID, theirs)
	if err := f.s.TurnDown(ctx, row.ID, "", domain.System); err != nil {
		t.Fatalf("again: %v", err)
	}
}

// A file that is gone or in a folder that is only looked at is left alone. One
// the other app puts back is a new row, and can be turned down again.
func TestTurnDownFoundGoneAndBack(t *testing.T) {
	f := newFound(t, "srt", theirs)
	ctx := context.Background()
	f.allow(t, true)
	row := f.look(t)
	look := func(only bool) {
		t.Helper()
		if err := f.st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "UPDATE library_folders SET look_only = ?", only)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	look(true)
	if err := f.s.TurnDown(ctx, row.ID, "", domain.System); err != mediafiles.ErrLookOnly {
		t.Fatalf("look only: %v", err)
	}
	f.left(t, row.ID, theirs)
	look(false)
	if err := os.Remove(f.abs(f.rel)); err != nil {
		t.Fatal(err)
	}
	if err := f.s.TurnDown(ctx, row.ID, "", domain.System); err != ErrNotBeside || len(eventsOf(t, f.st, EventTurnedDown)) != 0 {
		t.Fatalf("gone: %v", err)
	}
	for i := range 2 {
		f.write(t, f.rel, theirs)
		back := f.look(t)
		if back.Origin != "found" {
			t.Fatalf("%+v", back)
		}
		if err := f.s.TurnDown(ctx, back.ID, "", domain.System); err != nil {
			t.Fatal(err)
		}
		if n := heldWith(t, f.fix, "From another app"); n != i+1 {
			t.Fatalf("%d held, want %d", n, i+1)
		}
	}
}

// Of several calls at once one moves the file. The others leave alone what came
// in its place.
func TestTurnDownFoundAtOnce(t *testing.T) {
	f := newFound(t, "srt", theirs)
	ctx := context.Background()
	f.allow(t, true)
	row := f.look(t)
	stale, fc, err := f.s.besideRow(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() { errs[i] = f.s.turnDownFound(ctx, stale, fc, "", domain.System) })
	}
	wg.Wait()
	done := 0
	for _, err := range errs {
		if err == nil {
			done++
		} else if !errors.Is(err, ErrNotBeside) {
			t.Fatal(err)
		}
	}
	if done != 1 || len(eventsOf(t, f.st, EventTurnedDown)) != 1 {
		t.Fatalf("%d done", done)
	}
	const newer = "1\n00:00:01,000 --> 00:00:02,000\nThe new one\n\n"
	f.write(t, f.rel, newer)
	if err := f.s.turnDownFound(ctx, stale, fc, "", domain.System); !errors.Is(err, ErrNotBeside) {
		t.Fatalf("a late call: %v", err)
	}
	if b, err := os.ReadFile(f.abs(f.rel)); err != nil || string(b) != newer {
		t.Fatalf("the new one was taken: %v %q", err, b)
	}
}

// A move that fails leaves the row as it was, so it can be tried again.
func TestTurnDownFoundMoveFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write anywhere")
	}
	f := newFound(t, "srt", theirs)
	ctx := context.Background()
	f.allow(t, true)
	row := f.look(t)
	dir := filepath.Dir(f.abs(f.rel))
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := f.s.TurnDown(ctx, row.ID, "", domain.System); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("%v", err)
	}
	f.left(t, row.ID, theirs)
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.s.TurnDown(ctx, row.ID, "", domain.System); err != nil {
		t.Fatal(err)
	}
}
