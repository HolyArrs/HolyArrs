package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// fakeExporter stands in for the details source and counts every ask.
type fakeExporter struct {
	mu      sync.Mutex
	titles  map[string]metadata.ExportTitle
	seasons map[string]metadata.ExportSeason
	calls   atomic.Int64
	asked   [][]string
	// during runs inside each title read, as a slow answer would.
	during func()
}

func (f *fakeExporter) ExportTitle(_ context.Context, kind, id string, asked []string) (metadata.ExportTitle, error) {
	f.calls.Add(1)
	if f.during != nil {
		f.during()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, asked)
	x, ok := f.titles[kind+":"+id]
	if !ok {
		return x, metadata.ErrNotFound
	}
	return x, nil
}

func (f *fakeExporter) ExportSeason(_ context.Context, id string, season int, _ []string) (metadata.ExportSeason, error) {
	f.calls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	x, ok := f.seasons[fmt.Sprintf("%s:%d", id, season)]
	if !ok {
		return x, metadata.ErrNotFound
	}
	return x, nil
}

// localWorld is a temp config and Library with a fake details source and a
// fake picture host; nothing reaches a real service.
type localWorld struct {
	svc  *Service
	s    *database.Store
	ex   *fakeExporter
	pics *httptest.Server
	hits atomic.Int64
	mu   sync.Mutex
	fail map[string]bool
	// onPicture runs inside each picture download, as a slow host would.
	onPicture func(path string)
}

func newLocalWorld(t *testing.T) *localWorld {
	t.Helper()
	t.Setenv("HOLYARRS_FLAGS", startup.LocalArtworkNFO)
	w := &localWorld{s: open(t), ex: &fakeExporter{titles: map[string]metadata.ExportTitle{}, seasons: map[string]metadata.ExportSeason{}}, fail: map[string]bool{}}
	w.pics = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.hits.Add(1)
		w.mu.Lock()
		bad, hook := w.fail[r.URL.Path], w.onPicture
		w.mu.Unlock()
		if hook != nil {
			hook(r.URL.Path)
		}
		if bad {
			http.Error(rw, "down", http.StatusNotFound)
			return
		}
		ct := "image/jpeg"
		if strings.HasSuffix(r.URL.Path, ".png") {
			ct = "image/png"
		}
		rw.Header().Set("Content-Type", ct)
		_, _ = rw.Write([]byte("pic:" + r.URL.Path))
	}))
	t.Cleanup(w.pics.Close)
	w.svc = &Service{Store: w.s, Now: func() time.Time { return now }, Exporter: w.ex, Queue: jobs.New(w.s, jobs.Options{}),
		Artwork: &ArtworkCache{Dir: t.TempDir(), Allowed: []string{w.pics.URL + "/"}, HTTP: &http.Client{}},
		Banner: func(_ context.Context, kind, id string) (string, error) {
			return w.pics.URL + "/banner/" + kind + "-" + id + ".jpg", nil
		}}
	return w
}

func (w *localWorld) pic(p string) string { return w.pics.URL + p }

func (w *localWorld) failPicture(p string, on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fail[p] = on
}

func (w *localWorld) choose(t *testing.T, body string) LocalFiles {
	t.Helper()
	c, _, err := w.svc.SaveLocalChoices(context.Background(), []byte(body), domain.System)
	if err != nil {
		t.Fatalf("save %s: %v", body, err)
	}
	return c
}

func str(s string) *string { return &s }

// movieSource puts a movie in the fake source: German title and tagline
// but no German plot, artwork in German, English and without text.
func (w *localWorld) movieSource(id string) {
	de, en := "de", "en"
	w.ex.titles["movie:"+id] = metadata.ExportTitle{Kind: "movie", TMDBID: id, IDs: map[string]string{"tmdb": id, "imdb": "tt15239678"},
		OriginalTitle: "Dune: Part Two", OriginalLanguage: "en",
		Texts: map[string]metadata.TitleText{
			"en": {Name: "Dune: Part Two", Overview: "Paul unites with the Fremen.", Tagline: "Long live the fighters."},
			"de": {Name: "Dune: Teil Zwei", Tagline: "Lang leben die Kämpfer."}},
		Genres:    map[string][]string{"en": {"Science Fiction"}, "de": {"Science-Fiction"}},
		Premiered: "2024-02-27", Runtime: 166, Certification: "PG-13", Score: 8.2, Votes: 5000,
		Studios: []string{"Legendary"}, Countries: []string{"United States of America"}, Collection: "Dune Collection",
		Cast:      []metadata.ExportPerson{{Name: "Zendaya", Role: "Chani", Order: 1}, {Name: "Timothée Chalamet", Role: "Paul Atreides", Order: 0}},
		Directors: []string{"Denis Villeneuve"}, Writers: []string{"Jon Spaihts", "Denis Villeneuve"},
		Images: metadata.CardImages{
			Posters:   []metadata.CardImage{{Path: w.pic("/p/en.jpg"), Lang: &en, Vote: 9}, {Path: w.pic("/p/de.jpg"), Lang: &de, Vote: 5}, {Path: w.pic("/p/none.jpg"), Vote: 7}},
			Backdrops: []metadata.CardImage{{Path: w.pic("/b/en.jpg"), Lang: &en, Vote: 9}, {Path: w.pic("/b/none.jpg"), Vote: 1}},
			Logos:     []metadata.CardImage{{Path: w.pic("/l/en.png"), Lang: &en, Vote: 9}, {Path: w.pic("/l/de.png"), Lang: &de, Vote: 2}},
		}}
}

// movieWorld is a movie with its video in its own folder.
func movieWorld(t *testing.T) (*localWorld, mediafiles.LibraryFolder, int64, mediafiles.File) {
	t.Helper()
	w := newLocalWorld(t)
	lf := addFolder(t, w.s)
	id, err := AddMovie(context.Background(), w.s, dune, AddOptions{}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	f := putFile(t, w.s, lf, id, "Dune - Part Two (2024)/Dune - Part Two (2024).mkv", "Dune.Part.Two.2024.1080p.BluRay-HOLYARRS", "imported")
	w.movieSource("693134")
	return w, lf, id, f
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

func localExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func mtimes(t *testing.T, dir string) map[string]time.Time {
	t.Helper()
	out := map[string]time.Time{}
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			out[p] = fi.ModTime()
		}
		return nil
	})
	return out
}

// Saving is off on a new install and after an update, even when the ID
// files were asked for, and nothing is queued, fetched or written while it
// is off, nor while the held-back switch is off.
func TestLocalFilesOffOnFreshAndUpgrade(t *testing.T) {
	for _, legacy := range []string{"", IDFilesOff, IDFilesPlex, IDFilesNFO, IDFilesBoth} {
		t.Run("id_files="+legacy, func(t *testing.T) {
			w, lf, id, _ := movieWorld(t)
			ctx := context.Background()
			if legacy != "" {
				r := importer.DefaultFileRules()
				r.IDFiles = legacy
				if err := importer.SaveFileRules(ctx, w.s, r, domain.System); err != nil {
					t.Fatal(err)
				}
			}
			c, err := ReadLocalFiles(ctx, w.s.Read())
			if err != nil || c.Enabled {
				t.Fatalf("saving is on before anyone turned it on: %+v %v", c, err)
			}
			if _, err := w.svc.QueueLocalFiles(ctx, id, LocalMissing, domain.System); !errors.Is(err, ErrLocalFilesOff) {
				t.Fatalf("queued while off: %v", err)
			}
			if _, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); !errors.Is(err, ErrLocalFilesOff) {
				t.Fatalf("ran while off: %v", err)
			}
			var jobsN int
			_ = w.s.Read().QueryRow("SELECT COUNT(*) FROM jobs WHERE kind = ?", KindWriteLocalFiles).Scan(&jobsN)
			if jobsN != 0 || w.ex.calls.Load() != 0 || w.hits.Load() != 0 {
				t.Fatalf("work while off: %d jobs, %d asks, %d pictures", jobsN, w.ex.calls.Load(), w.hits.Load())
			}
			for _, n := range []string{"poster.jpg", "fanart.jpg"} {
				if localExists(filepath.Join(lf.Path, "Dune - Part Two (2024)", n)) {
					t.Fatalf("%s written while off", n)
				}
			}
		})
	}
	t.Run("switch off", func(t *testing.T) {
		w, _, id, _ := movieWorld(t)
		w.choose(t, `{"enabled": true}`)
		t.Setenv("HOLYARRS_FLAGS", "")
		if _, err := w.svc.QueueLocalFiles(context.Background(), id, LocalMissing, domain.System); !errors.Is(err, ErrLocalFilesOff) {
			t.Fatalf("queued with the switch off: %v", err)
		}
		mux := http.NewServeMux()
		(&LocalFilesHandlers{Store: w.s, Lib: w.svc}).Routes(mux)
		for _, rt := range []string{"GET /api/v1/settings/local-files", "POST /api/v1/local-files/fill"} {
			m, p, _ := strings.Cut(rt, " ")
			if _, pattern := mux.Handler(httptest.NewRequest(m, p, nil)); pattern != "" {
				t.Fatalf("%s exists with the switch off", rt)
			}
		}
	})
}

// A save writes only the choices it names, in one transaction: turning
// saving on and off keeps every other choice, a bad field saves nothing,
// and the other file rules are never touched.
func TestLocalFilesPartialSaves(t *testing.T) {
	w, lf, _, _ := movieWorld(t)
	ctx := context.Background()
	rules := importer.DefaultFileRules()
	rules.HoldingDays, rules.IDFiles, rules.DeleteAtOnce = 14, IDFilesBoth, true
	if err := importer.SaveFileRules(ctx, w.s, rules, domain.System); err != nil {
		t.Fatal(err)
	}
	w.choose(t, `{"language": "de", "fallback_language": "", "artwork": ["fanart", "poster"], "nfo": false}`)
	w.choose(t, fmt.Sprintf(`{"folders": {"%d": {"nfo": true, "artwork": ["episode_thumb"]}}}`, lf.ID))
	for _, on := range []string{`{"enabled": true}`, `{"enabled": false}`, `{"enabled": true}`} {
		c := w.choose(t, on)
		f := c.Folders[fmt.Sprint(lf.ID)]
		if c.Language != "de" || c.FallbackLanguage != "" || c.NFO || strings.Join(c.Artwork, ",") != "poster,fanart" || !f.NFO || len(f.Artwork) != 1 {
			t.Fatalf("%s changed other choices: %+v", on, c)
		}
	}
	if _, _, err := w.svc.SaveLocalChoices(ctx, []byte(`{"enabled": false, "language": "xx"}`), domain.System); err == nil {
		t.Fatal("a bad language was taken")
	}
	for _, bad := range []string{`{"artwork": ["cover"]}`, `{"folders": {"999": {"nfo": true, "artwork": []}}}`, `{"surprise": 1}`, `[]`} {
		if _, _, err := w.svc.SaveLocalChoices(ctx, []byte(bad), domain.System); err == nil {
			t.Fatalf("%s was taken", bad)
		}
	}
	c, _ := ReadLocalFiles(ctx, w.s.Read())
	if !c.Enabled {
		t.Fatal("a refused save changed a choice")
	}
	if c := w.choose(t, fmt.Sprintf(`{"folders": {"%d": null}}`, lf.ID)); len(c.Folders) != 0 || c.Language != "de" {
		t.Fatalf("a folder did not go back to the general choice: %+v", c)
	}
	got, _ := importer.ReadFileRules(ctx, w.s.Read())
	if got != rules {
		t.Fatalf("file rules changed: %+v", got)
	}
	// An older page saving the file rules leaves these choices alone.
	if err := importer.SaveFileRules(ctx, w.s, importer.DefaultFileRules(), domain.System); err != nil {
		t.Fatal(err)
	}
	if c, _ := ReadLocalFiles(ctx, w.s.Read()); !c.Enabled || c.Language != "de" {
		t.Fatalf("saving the file rules changed these choices: %+v", c)
	}
}

// A folder's own choice changes one field at a time: a save naming only its
// NFO keeps its artwork and the other way round, a new one starts from the
// general choice, and nulls, unknown fields and trailing JSON are refused
// without changing anything.
func TestLocalFilesFolderFieldsMerge(t *testing.T) {
	w, lf, _, _ := movieWorld(t)
	ctx := context.Background()
	id := fmt.Sprint(lf.ID)
	w.choose(t, `{"nfo": false, "artwork": ["poster", "banner"]}`)
	if f := w.choose(t, fmt.Sprintf(`{"folders": {"%s": {"artwork": ["fanart"]}}}`, id)).Folders[id]; f.NFO || strings.Join(f.Artwork, ",") != "fanart" {
		t.Fatalf("a new folder choice did not start from the general one: %+v", f)
	}
	if f := w.choose(t, fmt.Sprintf(`{"folders": {"%s": {"nfo": true}}}`, id)).Folders[id]; !f.NFO || strings.Join(f.Artwork, ",") != "fanart" {
		t.Fatalf("saving the NFO choice lost the artwork: %+v", f)
	}
	if f := w.choose(t, fmt.Sprintf(`{"folders": {"%s": {"artwork": ["poster", "clearlogo"]}}}`, id)).Folders[id]; !f.NFO || strings.Join(f.Artwork, ",") != "poster,clearlogo" {
		t.Fatalf("saving the artwork lost the NFO choice: %+v", f)
	}
	if f := w.choose(t, fmt.Sprintf(`{"folders": {"%s": {}}}`, id)).Folders[id]; !f.NFO || strings.Join(f.Artwork, ",") != "poster,clearlogo" {
		t.Fatalf("an empty folder save changed it: %+v", f)
	}
	// The general choice changing later leaves the folder's own as it is.
	if c := w.choose(t, `{"nfo": true, "artwork": []}`); !c.Folders[id].NFO || len(c.Folders[id].Artwork) != 2 {
		t.Fatalf("the general choice changed the folder's own: %+v", c)
	}
	before, _ := ReadLocalFiles(ctx, w.s.Read())
	for _, bad := range []string{
		`{"enabled": null}`, `{"nfo": null}`, `{"language": null}`, `{"fallback_language": null}`, `{"artwork": null}`, `{"folders": null}`,
		fmt.Sprintf(`{"folders": {"%s": {"nfo": null}}}`, id), fmt.Sprintf(`{"folders": {"%s": {"artwork": null}}}`, id),
		fmt.Sprintf(`{"folders": {"%s": {"poster": true}}}`, id), fmt.Sprintf(`{"folders": {"%s": true}}`, id), fmt.Sprintf(`{"folders": {"0%s": {}}}`, id),
		`{"enabled": true} {"enabled": false}`, `{"enabled": true} x`,
	} {
		if _, _, err := w.svc.SaveLocalChoices(ctx, []byte(bad), domain.System); err == nil {
			t.Fatalf("%s was taken", bad)
		}
	}
	if after, _ := ReadLocalFiles(ctx, w.s.Read()); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("a refused save changed choices:\n%+v\n%+v", before, after)
	}
	if c := w.choose(t, fmt.Sprintf(`{"folders": {"%s": null}}`, id)); len(c.Folders) != 0 || !c.NFO {
		t.Fatalf("null did not put the folder back on the general choice: %+v", c)
	}
}

// A movie gets its details file in the chosen language, each field falling
// back on its own, with localized lettered artwork and textless fanart. A
// second run with nothing missing fetches and writes nothing.
func TestLocalFilesMovieFillAndAgain(t *testing.T) {
	w, lf, id, _ := movieWorld(t)
	ctx := context.Background()
	w.choose(t, `{"enabled": true, "language": "de", "fallback_language": "en"}`)
	n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing)
	if err != nil || n.Saved != 5 || n.Skipped != 0 {
		t.Fatalf("run %+v %v", n, err)
	}
	dir := filepath.Join(lf.Path, "Dune - Part Two (2024)")
	nfo := read(t, filepath.Join(dir, "movie.nfo"))
	for _, want := range []string{"<!-- " + localNFOMark + " -->", "<title>Dune: Teil Zwei</title>", "<originaltitle>Dune: Part Two</originaltitle>",
		"<plot>Paul unites with the Fremen.</plot>", "<tagline>Lang leben die Kämpfer.</tagline>", "<genre>Science-Fiction</genre>",
		`<uniqueid type="tmdb" default="true">693134</uniqueid>`, `<uniqueid type="imdb">tt15239678</uniqueid>`, "<premiered>2024-03-01</premiered>",
		"<year>2024</year>", "<runtime>166</runtime>", "<director>Denis Villeneuve</director>", "<credits>Jon Spaihts</credits>",
		`<rating name="themoviedb" max="10" default="true">`, "<value>8.2</value>", "<name>Dune Collection</name>", "<mpaa>PG-13</mpaa>"} {
		if !strings.Contains(nfo, want) {
			t.Fatalf("movie.nfo lacks %q:\n%s", want, nfo)
		}
	}
	if strings.Index(nfo, "Timothée Chalamet") > strings.Index(nfo, "Zendaya") {
		t.Fatal("cast is not in billing order")
	}
	if strings.Contains(nfo, idFileMark) {
		t.Fatal("a full details file carries the ID files' mark")
	}
	for name, want := range map[string]string{"poster.jpg": "pic:/p/de.jpg", "fanart.jpg": "pic:/b/none.jpg", "clearlogo.png": "pic:/l/de.png", "banner.jpg": "pic:/banner/movie-693134.jpg"} {
		if got := read(t, filepath.Join(dir, name)); got != want {
			t.Fatalf("%s holds %q, want %q", name, got, want)
		}
	}
	before, calls, hits := mtimes(t, lf.Path), w.ex.calls.Load(), w.hits.Load()
	n, err = w.svc.SaveLocalFiles(ctx, id, LocalMissing)
	if err != nil || n.Saved != 0 || n.Kept != 5 {
		t.Fatalf("second run %+v %v", n, err)
	}
	if w.ex.calls.Load() != calls || w.hits.Load() != hits {
		t.Fatal("a run with nothing missing asked the source")
	}
	for p, m := range mtimes(t, lf.Path) {
		if !before[p].Equal(m) {
			t.Fatalf("%s was touched", p)
		}
	}
	// No fallback: the missing German plot stays empty; the title still
	// has a name, so a server can show it.
	w.choose(t, `{"fallback_language": ""}`)
	w.ex.titles["movie:693134"] = func() metadata.ExportTitle {
		x := w.ex.titles["movie:693134"]
		x.Texts = map[string]metadata.TitleText{"en": x.Texts["en"]}
		return x
	}()
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalRefresh); err != nil || n.Refreshed != 1 {
		t.Fatalf("refresh %+v %v", n, err)
	}
	nfo = read(t, filepath.Join(dir, "movie.nfo"))
	if !strings.Contains(nfo, "<plot></plot>") || !strings.Contains(nfo, "<title>Dune: Part Two</title>") {
		t.Fatalf("no fallback:\n%s", nfo)
	}
}

// Files someone else made or changed are never written over, even when
// they still carry HolyArrs' mark. Refresh writes only HolyArrs' own
// unchanged files and fills nothing that is missing.
func TestLocalFilesKeepCustomAndEdited(t *testing.T) {
	w, lf, id, _ := movieWorld(t)
	ctx := context.Background()
	dir := filepath.Join(lf.Path, "Dune - Part Two (2024)")
	writeFile(t, filepath.Join(dir, "folder.png"), "my poster")
	writeFile(t, filepath.Join(dir, "Dune - Part Two (2024)-fanart.jpg"), "my fanart")
	w.choose(t, `{"enabled": true}`)
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil || n.Saved != 3 || n.Kept != 2 {
		t.Fatalf("run %+v %v", n, err)
	}
	if localExists(filepath.Join(dir, "poster.jpg")) || localExists(filepath.Join(dir, "fanart.jpg")) {
		t.Fatal("a second poster or fanart was added beside the person's own")
	}
	edited := strings.Replace(read(t, filepath.Join(dir, "movie.nfo")), "<plot>", "<plot>My notes. ", 1)
	writeFile(t, filepath.Join(dir, "movie.nfo"), edited)
	if err := os.Remove(filepath.Join(dir, "banner.jpg")); err != nil {
		t.Fatal(err)
	}
	x := w.ex.titles["movie:693134"]
	x.Certification, x.Writers = "R", []string{"Frank Herbert"}
	w.ex.titles["movie:693134"] = x
	n, err := w.svc.SaveLocalFiles(ctx, id, LocalRefresh)
	if err != nil || n.Refreshed != 0 || n.Saved != 0 {
		t.Fatalf("refresh %+v %v", n, err)
	}
	if read(t, filepath.Join(dir, "movie.nfo")) != edited {
		t.Fatal("an edited details file was written over")
	}
	if localExists(filepath.Join(dir, "banner.jpg")) {
		t.Fatal("refresh filled a missing file")
	}
	recs, _ := localRecordsOf(ctx, w.s.Read(), id)
	for _, r := range recs {
		if r.Kind == "nfo" && r.State != "changed" {
			t.Fatalf("the edited file's row is %q", r.State)
		}
	}
	// The person deletes their edit: fill missing saves a fresh one, and
	// a refresh of an unchanged file writes the new details.
	if err := os.Remove(filepath.Join(dir, "movie.nfo")); err != nil {
		t.Fatal(err)
	}
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil || n.Saved != 2 {
		t.Fatalf("fill after delete %+v %v", n, err)
	}
	x.Writers = []string{"Frank Herbert", "Jon Spaihts"}
	w.ex.titles["movie:693134"] = x
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalRefresh); err != nil || n.Refreshed != 1 {
		t.Fatalf("refresh %+v %v", n, err)
	}
	if !strings.Contains(read(t, filepath.Join(dir, "movie.nfo")), "<credits>Jon Spaihts</credits>") {
		t.Fatal("an unchanged own file was not refreshed")
	}
	// The mark alone gives no right to write: a marked file HolyArrs has no
	// fingerprint of stays.
	recs, _ = localRecordsOf(ctx, w.s.Read(), id)
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		for _, r := range recs {
			if r.Kind == "nfo" {
				return dropLocal(ctx, tx, r.ID)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if n, _ := w.svc.SaveLocalFiles(ctx, id, LocalRefresh); n.Refreshed != 0 {
		t.Fatal("a marked file without a fingerprint was refreshed")
	}
}

// The ID files and the full details files share movie.nfo and tvshow.nfo:
// a full file replaces HolyArrs' IDs-only one, and the ID files never
// replace a full one, while their own output stays as it was.
func TestLocalFilesAndIDFiles(t *testing.T) {
	w, lf, id, _ := movieWorld(t)
	ctx := context.Background()
	dir := filepath.Join(lf.Path, "Dune - Part Two (2024)")
	if n, err := w.svc.WriteIDFiles(ctx, id, IDFilesBoth); err != nil || n != 1 {
		t.Fatalf("id files %d %v", n, err)
	}
	idsOnly := read(t, filepath.Join(dir, "movie.nfo"))
	w.choose(t, `{"enabled": true, "artwork": []}`)
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil || n.Saved != 1 {
		t.Fatalf("run %+v %v", n, err)
	}
	full := read(t, filepath.Join(dir, "movie.nfo"))
	if !strings.Contains(full, "<title>") {
		t.Fatalf("the IDs-only file stayed:\n%s", full)
	}
	for _, mode := range []string{IDFilesNFO, IDFilesBoth} {
		if n, err := w.svc.WriteIDFiles(ctx, id, mode); err != nil || n != 0 || read(t, filepath.Join(dir, "movie.nfo")) != full {
			t.Fatalf("ID files (%s) replaced the full file: %d %v", mode, n, err)
		}
	}
	removeIDFiles(dir)
	if !localExists(filepath.Join(dir, "movie.nfo")) {
		t.Fatal("ID file cleanup removed a full details file")
	}
	var m mediafiles.Title
	_ = database.Get(ctx, w.s.Read(), "titles", id, &m)
	if got := string(idFilesFor(m, IDFilesNFO)[movieNFOName]); got != idsOnly {
		t.Fatalf("the IDs-only output changed:\n%s", got)
	}
}

// One picture that cannot be had is reported and skipped; the rest are
// saved and the run does not fail. A later fill tries it again.
func TestLocalFilesSkipAndRetry(t *testing.T) {
	w, lf, id, _ := movieWorld(t)
	ctx := context.Background()
	w.choose(t, `{"enabled": true, "language": "de"}`)
	w.failPicture("/p/de.jpg", true)
	n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing)
	if err != nil || n.Saved != 4 || n.Skipped != 1 {
		t.Fatalf("run %+v %v", n, err)
	}
	skipped, _ := skippedLocal(ctx, w.s.Read(), 10)
	if len(skipped) != 1 || skipped[0].Kind != ArtPoster || skipped[0].Reason != skipPictureFail || skipped[0].Tries != 1 {
		t.Fatalf("skips %+v", skipped)
	}
	n, _ = w.svc.SaveLocalFiles(ctx, id, LocalMissing)
	if skipped, _ = skippedLocal(ctx, w.s.Read(), 10); n.Skipped != 1 || len(skipped) != 1 || skipped[0].Tries != 2 {
		t.Fatalf("second try %+v %+v", n, skipped)
	}
	w.failPicture("/p/de.jpg", false)
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil || n.Saved != 1 || n.Skipped != 0 {
		t.Fatalf("retry %+v %v", n, err)
	}
	if skipped, _ = skippedLocal(ctx, w.s.Read(), 10); len(skipped) != 0 {
		t.Fatalf("still skipped %+v", skipped)
	}
	if read(t, filepath.Join(lf.Path, "Dune - Part Two (2024)", "poster.jpg")) != "pic:/p/de.jpg" {
		t.Fatal("retry saved another poster")
	}
	// No details at all: the details file is skipped with its reason.
	delete(w.ex.titles, "movie:693134")
	_ = os.Remove(filepath.Join(lf.Path, "Dune - Part Two (2024)", "movie.nfo"))
	if n, _ := w.svc.SaveLocalFiles(ctx, id, LocalMissing); n.Skipped != 1 {
		t.Fatalf("no details %+v", n)
	}
	if skipped, _ = skippedLocal(ctx, w.s.Read(), 10); len(skipped) != 1 || skipped[0].Reason != skipNoDetails {
		t.Fatalf("skips %+v", skipped)
	}
}

// Turned off, a Job queued while it was on does nothing; so does one
// queued before hands-off mode went on. Files already saved stay.
func TestLocalFilesStaleJobsDoNothing(t *testing.T) {
	w, lf, id, _ := movieWorld(t)
	ctx := context.Background()
	w.choose(t, `{"enabled": true}`)
	if _, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(lf.Path, "Dune - Part Two (2024)")
	_ = os.Remove(filepath.Join(dir, "poster.jpg"))
	calls, hits := w.ex.calls.Load(), w.hits.Load()
	for _, turnOff := range []func(){
		func() { w.choose(t, `{"enabled": false}`) },
		func() {
			w.choose(t, `{"enabled": true}`)
			if err := parts.SetHandsOff(ctx, w.s, nil, true, domain.System); err != nil {
				t.Fatal(err)
			}
		},
		func() {
			_ = parts.SetHandsOff(ctx, w.s, nil, false, domain.System)
			t.Setenv("HOLYARRS_FLAGS", "")
		},
	} {
		if _, err := w.svc.QueueLocalFiles(ctx, id, LocalMissing, domain.System); err != nil && !errors.Is(err, ErrLocalFilesOff) {
			t.Fatal(err)
		}
		job := jobs.Job{Kind: KindWriteLocalFiles, Subject: &domain.Subject{Type: "title", ID: id}, Params: map[string]any{"mode": LocalMissing}}
		turnOff()
		r := &jobs.Run{Job: job}
		if err := w.svc.handleWriteLocalFiles(ctx, r); err != nil {
			t.Fatal(err)
		}
		if r.Result()["off"] != true {
			t.Fatalf("result %v", r.Result())
		}
	}
	if w.ex.calls.Load() != calls || w.hits.Load() != hits || localExists(filepath.Join(dir, "poster.jpg")) {
		t.Fatal("a stale Job did work")
	}
	for _, n := range []string{"movie.nfo", "fanart.jpg", "clearlogo.png"} {
		if !localExists(filepath.Join(dir, n)) {
			t.Fatalf("%s went away when saving went off", n)
		}
	}
}

// addLocalEpisode adds an episode in its season folder.
func addLocalEpisode(t *testing.T, w *showWorld, sh testShow, folder string, season, n int) mediafiles.File {
	t.Helper()
	ctx := context.Background()
	rel := path.Join(folder, fmt.Sprintf("Season %02d", season), fmt.Sprintf("Show.S%02dE%02d.1080p.WEB-GRP.mkv", season, n))
	writeFile(t, filepath.Join(w.lf.Path, filepath.FromSlash(rel)), "video:"+rel)
	var f mediafiles.File
	err := w.s.Write(ctx, func(tx *sql.Tx) error {
		s, ep, title := season, n, fmt.Sprintf("Local %d", n)
		it := mediafiles.Item{TitleID: sh.id, Kind: "episode", Numbers: mediafiles.Numbers{Season: &s, Episode: &ep}, Name: &title, SourceIDs: map[string]string{"tvdb": fmt.Sprint(9000 + season*100 + n)}}
		itemID, err := database.Insert(tx, "items", &it, domain.System)
		if err != nil {
			return err
		}
		sl := mediafiles.Slot{ItemID: itemID, VersionID: sh.version, State: mediafiles.SlotInLibrary}
		slotID, err := database.Insert(tx, "slots", &sl, domain.System)
		if err != nil {
			return err
		}
		release := filepath.Base(rel)
		f = mediafiles.File{SlotIDs: []int64{slotID}, VersionID: sh.version, RelativePath: rel, Size: 10, AddedAt: now, Languages: []string{},
			MediaInfo: map[string]any{}, ReleaseName: &release, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "present"}
		f.ID, err = database.Insert(tx, "files", &f, domain.System)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func localShowWorld(t *testing.T) (*localWorld, *showWorld, testShow, []mediafiles.File) {
	t.Helper()
	w := newLocalWorld(t)
	sw := &showWorld{svc: w.svc, s: w.s}
	lf, err := AddFolder(context.Background(), w.s, FolderInput{Path: t.TempDir(), Kind: "show", Label: "Shows"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	sw.lf = lf
	sh := sw.addShow(t, "Silo", 2023, "Silo (2023)", 0)
	files := []mediafiles.File{addLocalEpisode(t, sw, sh, "Silo (2023)", 1, 1), addLocalEpisode(t, sw, sh, "Silo (2023)", 1, 2), addLocalEpisode(t, sw, sh, "Silo (2023)", 0, 1)}
	id := fmt.Sprint(1000 + len("Silo") + 2023)
	de := "de"
	w.ex.titles["show:"+id] = metadata.ExportTitle{Kind: "show", TMDBID: id, IDs: map[string]string{"tmdb": id, "tvdb": "403245"},
		OriginalTitle: "Silo", Texts: map[string]metadata.TitleText{"en": {Name: "Silo", Overview: "A silo."}, "de": {Name: "Silo", Overview: "Ein Silo."}},
		Genres: map[string][]string{"en": {"Drama"}, "de": {"Drama"}}, Premiered: "2023-05-04", Status: "Returning Series",
		Images: metadata.CardImages{Posters: []metadata.CardImage{{Path: w.pic("/show/de.jpg"), Lang: &de}}, Backdrops: []metadata.CardImage{{Path: w.pic("/show/fan.jpg")}}}}
	w.ex.seasons[id+":1"] = metadata.ExportSeason{Number: 1, Posters: []metadata.CardImage{{Path: w.pic("/s1/de.jpg"), Lang: &de}},
		Episodes: []metadata.ExportEpisode{
			{Number: 1, TMDBID: "77", Aired: "2023-05-05", Runtime: 55, Still: w.pic("/e/1.jpg"), Directors: []string{"Morten Tyldum"}, Writers: []string{"Graham Yost"},
				Texts: map[string]metadata.TitleText{"en": {Name: "Freedom Day", Overview: "English plot one."}, "de": {Name: "Tag der Freiheit"}}},
			{Number: 2, Still: w.pic("/e/2.jpg"), Texts: map[string]metadata.TitleText{"en": {Name: "Holston's Pick", Overview: "English two."}, "de": {Name: "Holstons Wahl", Overview: "Deutsch zwei."}}}}}
	w.ex.seasons[id+":0"] = metadata.ExportSeason{Number: 0, Posters: []metadata.CardImage{{Path: w.pic("/s0/none.jpg")}},
		Episodes: []metadata.ExportEpisode{{Number: 1, Still: w.pic("/e/s1.jpg"), Texts: map[string]metadata.TitleText{"en": {Name: "Inside the Silo"}}}}}
	return w, sw, sh, files
}

// A show gets tvshow.nfo, its artwork, a poster per season including
// specials, and beside each episode its details file and thumbnail, with
// its numbers and each field in the first language that has it.
func TestLocalFilesShowAndEpisodes(t *testing.T) {
	w, sw, sh, files := localShowWorld(t)
	ctx := context.Background()
	w.choose(t, `{"enabled": true, "language": "de", "fallback_language": "en", "artwork": ["poster", "fanart", "season_poster", "episode_thumb"]}`)
	n, err := w.svc.SaveLocalFiles(ctx, sh.id, LocalMissing)
	if err != nil || n.Skipped != 0 || n.Saved != 11 {
		t.Fatalf("run %+v %v", n, err)
	}
	root := filepath.Join(sw.lf.Path, "Silo (2023)")
	for name, want := range map[string]string{"poster.jpg": "pic:/show/de.jpg", "fanart.jpg": "pic:/show/fan.jpg", "season01-poster.jpg": "pic:/s1/de.jpg",
		"season-specials-poster.jpg": "pic:/s0/none.jpg", "Season 01/Show.S01E01.1080p.WEB-GRP-thumb.jpg": "pic:/e/1.jpg"} {
		if got := read(t, filepath.Join(root, filepath.FromSlash(name))); got != want {
			t.Fatalf("%s holds %q, want %q", name, got, want)
		}
	}
	if s := read(t, filepath.Join(root, "tvshow.nfo")); !strings.Contains(s, "<tvshow>") || !strings.Contains(s, `<uniqueid type="tvdb" default="true">403245</uniqueid>`) || !strings.Contains(s, "<plot>Ein Silo.</plot>") {
		t.Fatalf("tvshow.nfo:\n%s", s)
	}
	ep := read(t, filepath.Join(root, "Season 01", "Show.S01E01.1080p.WEB-GRP.nfo"))
	for _, want := range []string{"<episodedetails>", "<title>Tag der Freiheit</title>", "<plot>English plot one.</plot>", "<season>1</season>", "<episode>1</episode>",
		"<showtitle>Silo</showtitle>", "<director>Morten Tyldum</director>", "<credits>Graham Yost</credits>", `<uniqueid type="tvdb" default="true">9101</uniqueid>`, `<uniqueid type="tmdb">77</uniqueid>`} {
		if !strings.Contains(ep, want) {
			t.Fatalf("episode file lacks %q:\n%s", want, ep)
		}
	}
	if sp := read(t, filepath.Join(root, "Season 00", "Show.S00E01.1080p.WEB-GRP.nfo")); !strings.Contains(sp, "<season>0</season>") || !strings.Contains(sp, "<title>Local 1</title>") {
		t.Fatalf("special:\n%s", sp)
	}
	// The Library's own English episode name comes first for English.
	// Renaming an episode takes its saved files along.
	from := filepath.Join(sw.lf.Path, filepath.FromSlash(files[1].RelativePath))
	to := filepath.Join(filepath.Dir(from), "Silo - S01E02 - Holstons Wahl.mkv")
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	w.svc.followLocalFiles(ctx, files[1].ID, from, to)
	for _, n := range []string{"Silo - S01E02 - Holstons Wahl.nfo", "Silo - S01E02 - Holstons Wahl-thumb.jpg"} {
		if !localExists(filepath.Join(filepath.Dir(to), n)) {
			t.Fatalf("%s did not follow its video", n)
		}
	}
	if localExists(strings.TrimSuffix(from, ".mkv") + ".nfo") {
		t.Fatal("the old details file stayed behind")
	}
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE files SET relative_path = ? WHERE id = ?", path.Join("Silo (2023)", "Season 01", filepath.Base(to)), files[1].ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	calls := w.ex.calls.Load()
	if n, err := w.svc.SaveLocalFiles(ctx, sh.id, LocalMissing); err != nil || n.Saved != 0 || w.ex.calls.Load() != calls {
		t.Fatalf("after the rename %+v %v", n, err)
	}
}

// A real rename moves an episode's saved files with it.
func TestLocalFilesFollowRename(t *testing.T) {
	w, sw, sh, files := localShowWorld(t)
	ctx := context.Background()
	w.choose(t, `{"enabled": true, "artwork": ["episode_thumb"]}`)
	if _, err := w.svc.SaveLocalFiles(ctx, sh.id, LocalMissing); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanRename(ctx, w.s.Read(), []int64{sh.id})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.ApplyRename(ctx, plan, 0, domain.System); err != nil {
		t.Fatal(err)
	}
	for _, was := range files {
		f := fileRow(t, w.s, was.ID)
		if f.RelativePath == was.RelativePath {
			t.Fatalf("the rename kept %s, so nothing was moved", was.RelativePath)
		}
		oldStem := strings.TrimSuffix(filepath.Join(sw.lf.Path, filepath.FromSlash(was.RelativePath)), ".mkv")
		stem := strings.TrimSuffix(filepath.Join(sw.lf.Path, filepath.FromSlash(f.RelativePath)), ".mkv")
		if !localExists(stem+".nfo") || !localExists(stem+"-thumb.jpg") || localExists(oldStem+".nfo") || localExists(oldStem+"-thumb.jpg") {
			t.Fatalf("saved files did not move from %s to %s", was.RelativePath, f.RelativePath)
		}
		recs, _ := localRecordsOfFile(ctx, w.s.Read(), was.ID)
		for _, r := range recs {
			fp, _, err := fingerprintFile(filepath.Join(filepath.Dir(stem), r.Name))
			if !strings.HasPrefix(r.Name, filepath.Base(stem)) || err != nil || fp != r.Fingerprint || r.State != "saved" {
				t.Fatalf("row %+v does not name the moved file (%v)", r, err)
			}
		}
		if len(recs) != 2 {
			t.Fatalf("rows %+v", recs)
		}
	}
	// Still HolyArrs' own after the move: a refresh finds them unchanged.
	if n, err := w.svc.SaveLocalFiles(ctx, sh.id, LocalRefresh); err != nil || n.Skipped != 0 {
		t.Fatalf("refresh after move %+v %v", n, err)
	}
	var changed int
	_ = w.s.Read().QueryRow("SELECT COUNT(*) FROM local_files WHERE state = 'changed'").Scan(&changed)
	if changed != 0 {
		t.Fatalf("%d moved files lost their fingerprint", changed)
	}
}

// Turned off while a picture is looked up or downloaded: nothing more is
// downloaded, and a download that fails then leaves no skip to retry.
func TestLocalFilesOffDuringDownload(t *testing.T) {
	w, lf, id, _ := movieWorld(t)
	ctx := context.Background()
	w.choose(t, `{"enabled": true, "language": "de", "nfo": false, "artwork": ["poster", "fanart"]}`)
	w.ex.during = func() { w.choose(t, `{"enabled": false}`) }
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil || n.Saved != 0 || n.Skipped != 0 {
		t.Fatalf("run %+v %v", n, err)
	}
	if w.hits.Load() != 0 {
		t.Fatalf("%d pictures downloaded after saving went off", w.hits.Load())
	}
	w.ex.during = nil
	w.choose(t, `{"enabled": true}`)
	w.failPicture("/p/de.jpg", true)
	w.failPicture("/b/none.jpg", true)
	w.mu.Lock()
	w.onPicture = func(string) { w.choose(t, `{"enabled": false}`) }
	w.mu.Unlock()
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil || n.Saved != 0 {
		t.Fatalf("run %+v %v", n, err)
	}
	if w.hits.Load() != 1 {
		t.Fatalf("%d downloads; the second should not start once off", w.hits.Load())
	}
	if skipped, _ := skippedLocal(ctx, w.s.Read(), 10); len(skipped) != 0 {
		t.Fatalf("a failure after saving went off was kept: %+v", skipped)
	}
	if ents, _ := os.ReadDir(filepath.Join(lf.Path, "Dune - Part Two (2024)")); len(ents) != 1 {
		t.Fatalf("wrote after saving went off: %v", ents)
	}
}

// A refresh that fails keeps the saved file HolyArrs' own (name, state and
// fingerprint) and lists why; Refresh tries it again and an up-to-date
// file clears the reason. A failed fill that the owner then fills with
// their own file stops being listed, and HolyArrs does not claim it.
func TestLocalFilesFailedRefreshAndOwnFile(t *testing.T) {
	w, lf, id, _ := movieWorld(t)
	ctx := context.Background()
	dir := filepath.Join(lf.Path, "Dune - Part Two (2024)")
	w.choose(t, `{"enabled": true, "language": "de", "nfo": false, "artwork": ["poster", "fanart"]}`)
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil || n.Saved != 2 {
		t.Fatalf("fill %+v %v", n, err)
	}
	poster := func() []localRecord {
		recs, _ := localRecordsOf(ctx, w.s.Read(), id)
		var out []localRecord
		for _, r := range recs {
			if r.Kind == ArtPoster {
				out = append(out, r)
			}
		}
		return out
	}
	before := poster()
	// The source now offers another German poster, whose host is down.
	setPoster := func(p string) {
		x := w.ex.titles["movie:693134"]
		de := "de"
		x.Images.Posters = []metadata.CardImage{{Path: w.pic(p), Lang: &de, Vote: 5}}
		w.ex.titles["movie:693134"] = x
	}
	setPoster("/p/de2.jpg")
	w.failPicture("/p/de2.jpg", true)
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalRefresh); err != nil || n.Skipped != 1 {
		t.Fatalf("refresh %+v %v", n, err)
	}
	skipped, _ := skippedLocal(ctx, w.s.Read(), 10)
	if len(skipped) != 1 || skipped[0].State != "saved" || skipped[0].Reason != skipPictureFail || skipped[0].Tries != 1 ||
		skipped[0].Fingerprint != before[0].Fingerprint || skipped[0].Name != "poster.jpg" {
		t.Fatalf("failed refresh %+v (was %+v)", skipped, before[0])
	}
	if read(t, filepath.Join(dir, "poster.jpg")) != "pic:/p/de.jpg" {
		t.Fatal("a failed refresh changed the file")
	}
	// Fill missing leaves it to Refresh: the file is there.
	if n, _ := w.svc.SaveLocalFiles(ctx, id, LocalMissing); n.Skipped != 0 {
		t.Fatalf("fill retried a refresh %+v", n)
	}
	if n, _ := w.svc.SaveLocalFiles(ctx, id, LocalRefresh); n.Skipped != 1 {
		t.Fatalf("second refresh %+v", n)
	}
	if skipped, _ = skippedLocal(ctx, w.s.Read(), 10); len(skipped) != 1 || skipped[0].Tries != 2 {
		t.Fatalf("second failure %+v", skipped)
	}
	// The source goes back to the poster already saved: the refresh finds
	// the file up to date, writes nothing and clears the reason.
	setPoster("/p/de.jpg")
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalRefresh); err != nil || n.Skipped != 0 || n.Refreshed != 0 {
		t.Fatalf("refresh again %+v %v", n, err)
	}
	if skipped, _ = skippedLocal(ctx, w.s.Read(), 10); len(skipped) != 0 {
		t.Fatalf("an up-to-date refresh kept the reason %+v", skipped)
	}
	after := poster()
	if after[0].State != "saved" || after[0].Tries != 0 || after[0].Reason != "" || after[0].Fingerprint != before[0].Fingerprint {
		t.Fatalf("row after refresh %+v", after[0])
	}
	// A failed refresh followed by a working one saves the new poster.
	setPoster("/p/de2.jpg")
	_, _ = w.svc.SaveLocalFiles(ctx, id, LocalRefresh)
	w.failPicture("/p/de2.jpg", false)
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalRefresh); err != nil || n.Refreshed != 1 || read(t, filepath.Join(dir, "poster.jpg")) != "pic:/p/de2.jpg" {
		t.Fatalf("refresh after the host is back %+v %v", n, err)
	}
	if skipped, _ = skippedLocal(ctx, w.s.Read(), 10); len(skipped) != 0 {
		t.Fatalf("a saved refresh kept the reason %+v", skipped)
	}
	after = poster()
	setPoster("/p/de3.jpg")

	// A fill that failed, then the owner's own poster in its place.
	_ = os.Remove(filepath.Join(dir, "poster.jpg"))
	if err := w.s.Write(ctx, func(tx *sql.Tx) error { return dropLocal(ctx, tx, after[0].ID) }); err != nil {
		t.Fatal(err)
	}
	w.failPicture("/p/de3.jpg", true)
	if n, _ := w.svc.SaveLocalFiles(ctx, id, LocalMissing); n.Skipped != 1 {
		t.Fatalf("fill %+v", n)
	}
	writeFile(t, filepath.Join(dir, "poster.png"), "mine")
	if n, _ := w.svc.SaveLocalFiles(ctx, id, LocalMissing); n.Skipped != 0 || n.Saved != 0 {
		t.Fatalf("fill over the owner's poster %+v", n)
	}
	if skipped, _ = skippedLocal(ctx, w.s.Read(), 10); len(skipped) != 0 {
		t.Fatalf("the owner's poster is still listed as skipped %+v", skipped)
	}
	recs, _ := localRecordsOf(ctx, w.s.Read(), id)
	for _, r := range recs {
		if r.Kind == ArtPoster {
			t.Fatalf("HolyArrs claimed the owner's poster %+v", r)
		}
	}
	if read(t, filepath.Join(dir, "poster.png")) != "mine" {
		t.Fatal("the owner's poster changed")
	}
	w.failPicture("/p/de3.jpg", false)
	if n, _ := w.svc.SaveLocalFiles(ctx, id, LocalRefresh); n.Saved != 0 || read(t, filepath.Join(dir, "poster.png")) != "mine" {
		t.Fatalf("refresh touched the owner's poster %+v", n)
	}
}

// A movie sharing its folder gets files named after its video, so two
// movies never claim one; look-only folders and links out of the Library
// folder get nothing.
func TestLocalFilesSharedLookOnlyAndLinks(t *testing.T) {
	w, lf, id, f := movieWorld(t)
	ctx := context.Background()
	w.choose(t, `{"enabled": true, "artwork": ["poster"]}`)
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE versions SET shared_folder = 1 WHERE title_id = ?", id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil || n.Saved != 2 {
		t.Fatalf("shared %+v %v", n, err)
	}
	stem := strings.TrimSuffix(filepath.Join(lf.Path, filepath.FromSlash(f.RelativePath)), ".mkv")
	if !localExists(stem+".nfo") || !localExists(stem+"-poster.jpg") || localExists(filepath.Join(filepath.Dir(stem), "movie.nfo")) {
		t.Fatal("a shared folder got folder-wide names")
	}
	// A link where a file would go is never written through.
	outside := filepath.Join(t.TempDir(), "outside.nfo")
	writeFile(t, outside, "theirs")
	_ = os.Remove(stem + ".nfo")
	if err := os.Symlink(outside, stem+".nfo"); err != nil {
		t.Skip("no links here")
	}
	if _, err := w.svc.SaveLocalFiles(ctx, id, LocalRefresh); err != nil {
		t.Fatal(err)
	}
	if read(t, outside) != "theirs" {
		t.Fatal("wrote through a link")
	}
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE library_folders SET look_only = 1 WHERE id = ?", lf.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(stem + "-poster.jpg")
	if n, _ := w.svc.SaveLocalFiles(ctx, id, LocalMissing); n.Saved != 0 || localExists(stem+"-poster.jpg") {
		t.Fatal("wrote in a look-only folder")
	}
}

// A per-folder choice replaces the general one for that folder only.
func TestLocalFilesFolderChoice(t *testing.T) {
	w, lf, id, _ := movieWorld(t)
	ctx := context.Background()
	w.choose(t, fmt.Sprintf(`{"enabled": true, "folders": {"%d": {"nfo": false, "artwork": ["fanart"]}}}`, lf.ID))
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil || n.Saved != 1 {
		t.Fatalf("run %+v %v", n, err)
	}
	dir := filepath.Join(lf.Path, "Dune - Part Two (2024)")
	if !localExists(filepath.Join(dir, "fanart.jpg")) || localExists(filepath.Join(dir, "movie.nfo")) || localExists(filepath.Join(dir, "poster.jpg")) {
		t.Fatal("the folder's own choice was not followed")
	}
}

// An upgrade that keeps the video's name keeps its saved files HolyArrs'
// own, so they can still be refreshed.
func TestLocalFilesSurviveUpgrade(t *testing.T) {
	w, sw, sh, files := localShowWorld(t)
	ctx := context.Background()
	w.choose(t, `{"enabled": true, "artwork": []}`)
	if _, err := w.svc.SaveLocalFiles(ctx, sh.id, LocalMissing); err != nil {
		t.Fatal(err)
	}
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		// As an import does: the old row goes to the holding folder.
		if _, err := tx.Exec("UPDATE files SET state = 'replaced', relative_path = 'holding/old.mkv' WHERE id = ?", files[0].ID); err != nil {
			return err
		}
		f := files[0]
		f.ID = 0
		_, err := database.Insert(tx, "files", &f, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	x := w.ex.seasons[w.ex.titles["show:"+fmt.Sprint(1000+len("Silo")+2023)].TMDBID+":1"]
	x.Episodes[0].Writers = []string{"Hugh Howey"}
	w.ex.seasons[fmt.Sprint(1000+len("Silo")+2023)+":1"] = x
	if n, err := w.svc.SaveLocalFiles(ctx, sh.id, LocalRefresh); err != nil || n.Refreshed == 0 {
		t.Fatalf("refresh %+v %v", n, err)
	}
	p := filepath.Join(sw.lf.Path, "Silo (2023)", "Season 01", "Show.S01E01.1080p.WEB-GRP.nfo")
	if !strings.Contains(read(t, p), "Hugh Howey") {
		t.Fatal("the upgraded episode's file was not refreshed")
	}
}

// An IDs-only file someone edited is theirs even though it keeps the mark:
// only HolyArrs' exact IDs-only file becomes a full one.
func TestLocalFilesEditedIDFileStays(t *testing.T) {
	w, lf, id, _ := movieWorld(t)
	ctx := context.Background()
	dir := filepath.Join(lf.Path, "Dune - Part Two (2024)")
	if _, err := w.svc.WriteIDFiles(ctx, id, IDFilesNFO); err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(read(t, filepath.Join(dir, "movie.nfo")), "</movie>", "  <title>My cut</title>\n</movie>", 1)
	writeFile(t, filepath.Join(dir, "movie.nfo"), edited)
	w.choose(t, `{"enabled": true, "artwork": []}`)
	if n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing); err != nil || n.Saved != 0 || n.Kept != 1 {
		t.Fatalf("run %+v %v", n, err)
	}
	if read(t, filepath.Join(dir, "movie.nfo")) != edited {
		t.Fatal("an edited IDs-only file with the mark was replaced")
	}
}

// Saving turned off, or the folder's choice changed, while the details
// were being read: nothing is written afterwards.
func TestLocalFilesOffDuringFetch(t *testing.T) {
	for _, change := range []string{`{"enabled": false}`, `{"nfo": false, "artwork": []}`} {
		t.Run(change, func(t *testing.T) {
			w, lf, id, _ := movieWorld(t)
			ctx := context.Background()
			w.choose(t, `{"enabled": true, "language": "de"}`)
			w.ex.during = func() { w.choose(t, change) }
			n, err := w.svc.SaveLocalFiles(ctx, id, LocalMissing)
			if err != nil || n.Saved != 0 {
				t.Fatalf("run %+v %v", n, err)
			}
			ents, _ := os.ReadDir(filepath.Join(lf.Path, "Dune - Part Two (2024)"))
			if len(ents) != 1 {
				t.Fatalf("wrote after saving went off: %v", ents)
			}
		})
	}
}

// An import while saving is off queues nothing; once it is on, the same
// Event queues one fill for the title.
func TestLocalFilesWatchQueuesOnlyWhenOn(t *testing.T) {
	w, _, id, _ := movieWorld(t)
	ctx := context.Background()
	w.svc.WatchLocalFiles()
	count := func() int {
		var n int
		_ = w.s.Read().QueryRow("SELECT COUNT(*) FROM jobs WHERE kind = ?", KindWriteLocalFiles).Scan(&n)
		return n
	}
	w.svc.Emit(ctx, &domain.Event{Actor: domain.System, Kind: "import_done", TitleID: &id, Summary: "Imported"})
	time.Sleep(300 * time.Millisecond)
	if count() != 0 {
		t.Fatal("queued while off")
	}
	w.choose(t, `{"enabled": true}`)
	w.svc.Emit(ctx, &domain.Event{Actor: domain.System, Kind: "import_done", TitleID: &id, Summary: "Imported"})
	deadline := time.Now().Add(5 * time.Second)
	for count() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if count() != 1 {
		t.Fatalf("%d fills queued after an import", count())
	}
}

// With saving off, or the folder no longer asking for a file, a rename
// leaves the saved files where they are; an edited file stays too.
func TestLocalFilesFollowRenameOnlyWhenOnAndUnchanged(t *testing.T) {
	cases := []struct{ name, change string }{{"off", `{"enabled": false}`}, {"not asked", `{"nfo": false, "artwork": []}`}, {"edited", ""}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, sw, sh, files := localShowWorld(t)
			ctx := context.Background()
			w.choose(t, `{"enabled": true, "artwork": ["episode_thumb"]}`)
			if _, err := w.svc.SaveLocalFiles(ctx, sh.id, LocalMissing); err != nil {
				t.Fatal(err)
			}
			from := filepath.Join(sw.lf.Path, filepath.FromSlash(files[0].RelativePath))
			oldNFO := strings.TrimSuffix(from, ".mkv") + ".nfo"
			var edited string
			if tc.change != "" {
				w.choose(t, tc.change)
			} else {
				edited = read(t, oldNFO) + "<!-- mine -->\n"
				writeFile(t, oldNFO, edited)
			}
			to := filepath.Join(filepath.Dir(from), "Silo - S01E01.mkv")
			if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
			w.svc.followLocalFiles(ctx, files[0].ID, from, to)
			if !localExists(oldNFO) || localExists(filepath.Join(filepath.Dir(to), "Silo - S01E01.nfo")) {
				t.Fatal("the details file moved")
			}
			if tc.change != "" && !localExists(strings.TrimSuffix(from, ".mkv")+"-thumb.jpg") {
				t.Fatal("the thumbnail moved while saving was off")
			}
			if tc.change == "" {
				if read(t, oldNFO) != edited {
					t.Fatal("the edited file changed")
				}
				if !localExists(filepath.Join(filepath.Dir(to), "Silo - S01E01-thumb.jpg")) {
					t.Fatal("the unchanged thumbnail did not follow")
				}
			}
		})
	}
}

// A file that changes while its new copy is written is never replaced,
// and no temporary copy is left behind.
func TestLocalFilesReplaceChecksLast(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "movie.nfo")
	writeFile(t, p, "theirs")
	if err := replaceLocalFile(p, []byte("ours"), func() bool { return false }); !errors.Is(err, errLocalChanged) {
		t.Fatalf("err %v", err)
	}
	ents, _ := os.ReadDir(dir)
	if read(t, p) != "theirs" || len(ents) != 1 {
		t.Fatalf("replaced or left a copy: %v", ents)
	}
	if err := moveNoClobber(p, filepath.Join(dir, "taken"), fingerprint([]byte("theirs"))); err != nil {
		t.Fatal(err)
	}
	writeFile(t, p, "new")
	if err := moveNoClobber(p, filepath.Join(dir, "taken"), fingerprint([]byte("new"))); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("moved onto a taken name: %v", err)
	}
}

// Moving a show to another Library folder carries its saved files along
// with the rest of the folder: episode details files and thumbnails land
// beside their videos, the rows still match them, a refresh finds them
// unchanged, and a later source change refreshes them in the new place.
func TestLocalFilesFollowMoveToAnotherFolder(t *testing.T) {
	w, sw, sh, files := localShowWorld(t)
	ctx := context.Background()
	q := jobs.New(w.s, jobs.Options{Workers: 1, PollInterval: 5 * time.Millisecond, BaseBackoff: 10 * time.Millisecond})
	w.svc.Queue = q
	w.svc.Register(q)
	if err := q.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Stop)
	w.choose(t, `{"enabled": true, "language": "de", "artwork": ["poster", "season_poster", "episode_thumb"]}`)
	if n, err := w.svc.SaveLocalFiles(ctx, sh.id, LocalMissing); err != nil || n.Saved == 0 || n.Skipped != 0 {
		t.Fatalf("fill %+v %v", n, err)
	}
	before, _ := localRecordsOf(ctx, w.s.Read(), sh.id)
	to, err := AddFolder(ctx, w.s, FolderInput{Path: t.TempDir(), Kind: "show", Label: "Other shows"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Move(ctx, sh.id, to.ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	if js := waitJobs(t, w.s, 1); js[0].State != "done" {
		t.Fatalf("move job %+v", js[0])
	}
	for _, was := range files {
		f := fileRow(t, w.s, was.ID)
		stem := strings.TrimSuffix(filepath.Join(to.Path, filepath.FromSlash(f.RelativePath)), ".mkv")
		oldStem := strings.TrimSuffix(filepath.Join(sw.lf.Path, filepath.FromSlash(was.RelativePath)), ".mkv")
		if !localExists(stem+".mkv") || !localExists(stem+".nfo") || !localExists(stem+"-thumb.jpg") {
			t.Fatalf("episode files did not move beside %s", stem)
		}
		if localExists(oldStem+".nfo") || localExists(oldStem+"-thumb.jpg") {
			t.Fatalf("episode files left behind at %s", oldStem)
		}
		recs, _ := localRecordsOfFile(ctx, w.s.Read(), was.ID)
		if len(recs) != 2 {
			t.Fatalf("rows %+v", recs)
		}
		for _, r := range recs {
			fp, _, err := fingerprintFile(filepath.Join(filepath.Dir(stem), r.Name))
			if err != nil || fp != r.Fingerprint || r.State != "saved" {
				t.Fatalf("row %+v no longer matches its moved file (%v)", r, err)
			}
		}
	}
	if !localExists(filepath.Join(to.Path, "Silo (2023)", "tvshow.nfo")) || localExists(filepath.Join(sw.lf.Path, "Silo (2023)")) {
		t.Fatal("the show's own files did not move with its folder")
	}
	// Unchanged after the move: a refresh rewrites nothing and marks nothing.
	stamps := mtimes(t, filepath.Join(to.Path, "Silo (2023)"))
	if n, err := w.svc.SaveLocalFiles(ctx, sh.id, LocalRefresh); err != nil || n.Refreshed != 0 || n.Skipped != 0 {
		t.Fatalf("refresh after move %+v %v", n, err)
	}
	if again := mtimes(t, filepath.Join(to.Path, "Silo (2023)")); fmt.Sprint(again) != fmt.Sprint(stamps) {
		t.Fatal("a refresh after the move rewrote unchanged files")
	}
	after, _ := localRecordsOf(ctx, w.s.Read(), sh.id)
	if len(after) != len(before) {
		t.Fatalf("rows %d before, %d after", len(before), len(after))
	}
	for _, r := range after {
		if r.State != "saved" {
			t.Fatalf("a moved file lost its saved state: %+v", r)
		}
	}
	// Still HolyArrs' own in the new place: a new episode picture is saved there.
	id := fmt.Sprint(1000 + len("Silo") + 2023)
	se := w.ex.seasons[id+":1"]
	se.Episodes[0].Still = w.pic("/e/1-new.jpg")
	w.ex.seasons[id+":1"] = se
	if n, err := w.svc.SaveLocalFiles(ctx, sh.id, LocalRefresh); err != nil || n.Refreshed != 1 {
		t.Fatalf("refresh after a source change %+v %v", n, err)
	}
	f := fileRow(t, w.s, files[0].ID)
	thumb := strings.TrimSuffix(filepath.Join(to.Path, filepath.FromSlash(f.RelativePath)), ".mkv") + "-thumb.jpg"
	if read(t, thumb) != "pic:/e/1-new.jpg" {
		t.Fatalf("the moved thumbnail was not refreshed: %q", read(t, thumb))
	}
}
