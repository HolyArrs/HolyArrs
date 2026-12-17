package library

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
)

// fakeMP3 is a small MPEG 1 Layer III file: an optional ID3 tag, then
// frames of 128 kbit/s at 44.1 kHz. mark makes two fakes differ.
func fakeMP3(frames int, tag bool, mark byte) []byte {
	var b bytes.Buffer
	if tag {
		b.Write([]byte{'I', 'D', '3', 3, 0, 0, 0, 0, 0, 10})
		b.Write(make([]byte, 10))
	}
	for i := 0; i < frames; i++ {
		f := make([]byte, 417)
		copy(f, []byte{0xff, 0xfb, 0x90, 0x00})
		f[4] = mark
		b.Write(f)
	}
	return b.Bytes()
}

// themeTrack is one track the fake TelevisionTunes lists.
type themeTrack struct {
	Hub, Title, Version, Slug string
	Audio                     []byte
}

// themeFake stands in for ThemerrDB and TelevisionTunes and counts what
// each was asked.
type themeFake struct {
	themerr, tunes *httptest.Server
	records        map[string]string // ThemerrDB path to JSON
	tracks         []themeTrack
	themerrDown    bool
	tunesDown      bool
	themerrHits    atomic.Int64
	tunesHits      atomic.Int64
	// onTunes runs before each TelevisionTunes answer, with its path.
	onTunes func(path string)
	mu      sync.Mutex
	paths   []string
	times   []time.Time
}

// askedAt answers when the first request whose address starts with prefix came.
func (f *themeFake) askedAt(prefix string) (time.Time, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, p := range f.paths {
		if strings.HasPrefix(p, prefix) {
			return f.times[i], true
		}
	}
	return time.Time{}, false
}

func (f *themeFake) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

func newThemeFake(t *testing.T) *themeFake {
	t.Helper()
	f := &themeFake{records: map[string]string{}}
	f.themerr = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.themerrHits.Add(1)
		if f.themerrDown {
			http.Error(w, "<html>down</html>", http.StatusServiceUnavailable)
			return
		}
		body, ok := f.records[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	f.tunes = httptest.NewServer(http.HandlerFunc(f.serveTunes))
	t.Cleanup(f.themerr.Close)
	t.Cleanup(f.tunes.Close)
	return f
}

func (f *themeFake) item(tr themeTrack) string {
	return fmt.Sprintf(`<div class="song-item-wrap" data-show="%s"><div class="song-item"><a class="song-info" href="/%s.html"><div class="song-title">%s</div><div class="song-version">%s</div><div class="song-plays">1 plays</div></a></div></div>`,
		tr.Hub, tr.Slug, tr.Title, tr.Version)
}

func (f *themeFake) serveTunes(w http.ResponseWriter, r *http.Request) {
	f.tunesHits.Add(1)
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.RequestURI())
	f.times = append(f.times, time.Now())
	f.mu.Unlock()
	if f.onTunes != nil {
		f.onTunes(r.URL.Path)
	}
	if f.tunesDown {
		http.Error(w, "<html>down</html>", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "text/html")
	p := r.URL.Path
	switch {
	case p == "/search":
		q := normTheme(r.URL.Query().Get("q"))
		var b strings.Builder
		b.WriteString(`<html><main><div class="song-grid">`)
		hubs := map[string]bool{}
		for _, tr := range f.tracks {
			if tr.Hub != "" && strings.Contains(normTheme(tr.Hub), q) && !hubs[tr.Hub] {
				hubs[tr.Hub] = true
				fmt.Fprintf(&b, `<div class="song-item-wrap"><a class="song-item" style="x" href="/show/%s"><div class="song-info"><div class="song-title">%s</div></div></a></div>`,
					strings.ReplaceAll(tr.Hub, " ", "%20"), tr.Hub)
			}
		}
		for _, tr := range f.tracks {
			if strings.Contains(normTheme(tr.Title), q) {
				b.WriteString(f.item(tr))
			}
		}
		b.WriteString(`</div></main></html>`)
		_, _ = w.Write([]byte(b.String()))
	case strings.HasPrefix(p, "/show/"):
		hub := strings.TrimPrefix(p, "/show/")
		var b strings.Builder
		for _, tr := range f.tracks {
			if tr.Hub == hub {
				b.WriteString(f.item(tr))
			}
		}
		_, _ = w.Write([]byte("<html>" + b.String() + "</html>"))
	case p == "/download.php":
		http.Redirect(w, r, "/uploads/audio/"+r.URL.Query().Get("f")+".mp3?download=1", http.StatusFound)
	case strings.HasPrefix(p, "/uploads/audio/"):
		slug := strings.TrimSuffix(strings.TrimPrefix(p, "/uploads/audio/"), ".mp3")
		for _, tr := range f.tracks {
			if tr.Slug == slug {
				w.Header().Set("Content-Type", "audio/mpeg")
				_, _ = w.Write(tr.Audio)
				return
			}
		}
		http.NotFound(w, r)
	case strings.HasSuffix(p, ".html"):
		slug := strings.TrimSuffix(strings.TrimPrefix(p, "/"), ".html")
		for _, tr := range f.tracks {
			if tr.Slug == slug {
				fmt.Fprintf(w, `<html><h1 class="song-page-title">%s</h1><a class="btn" href="/download.php?f=%s" rel="nofollow">Download MP3</a></html>`, tr.Title, tr.Slug)
				return
			}
		}
		http.NotFound(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (f *themeFake) finder() *ThemeFinder {
	fd := NewThemeFinder(f.themerr.URL, f.tunes.URL, &http.Client{Timeout: 5 * time.Second, Transport: http.DefaultTransport})
	fd.fetch.Gap = 0
	return fd
}

// themeWorld is a fresh config and Library: a movie and a show, each in a
// folder of its own, the theme_songs switch on and both settings off.
type themeWorld struct {
	s             *database.Store
	themes        *ThemeSongs
	fake          *themeFake
	movieRoot     string
	showRoot      string
	movie, show   int64
	movieDir      string
	showDir       string
	movieFolderID int64
	showFolderID  int64
}

func newThemeWorld(t *testing.T) *themeWorld {
	t.Helper()
	t.Setenv("HOLYARRS_FLAGS", "theme_songs")
	outbound.Reset()
	w := &themeWorld{s: open(t), fake: newThemeFake(t), movieRoot: t.TempDir(), showRoot: t.TempDir()}
	w.movieFolderID = insertThemeFolder(t, w.s, "movie", w.movieRoot, false)
	w.showFolderID = insertThemeFolder(t, w.s, "show", w.showRoot, false)
	w.movie = insertThemeTitle(t, w.s, "movie", "Sample Movie", 2001, `{"tmdb":"100001","imdb":"tt0100001"}`)
	w.show = insertThemeTitle(t, w.s, "show", "Sample Show", 2010, `{"tmdb":"200002"}`)
	w.movieDir = insertThemeVersion(t, w.s, w.movie, w.movieFolderID, w.movieRoot, "Sample Movie (2001)", false)
	w.showDir = insertThemeVersion(t, w.s, w.show, w.showFolderID, w.showRoot, "Sample Show (2010)", false)
	w.themes = &ThemeSongs{Store: w.s, Finder: w.fake.finder()}
	return w
}

func insertThemeFolder(t *testing.T, s *database.Store, kind, root string, lookOnly bool) int64 {
	t.Helper()
	var id int64
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		now := database.FormatTime(time.Now().UTC())
		r, err := tx.Exec(`INSERT INTO library_folders (kind, label, path, look_only, created_at, created_by, updated_at, updated_by)
			VALUES (?, ?, ?, ?, ?, '{"kind":"system"}', ?, '{"kind":"system"}')`, kind, kind+" folder", root, lookOnly, now, now)
		if err != nil {
			return err
		}
		id, err = r.LastInsertId()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func insertThemeTitle(t *testing.T, s *database.Store, kind, name string, year int, ids string) int64 {
	t.Helper()
	var id int64
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		now := database.FormatTime(time.Now().UTC())
		r, err := tx.Exec(`INSERT INTO titles (kind, name, sort_name, year, state, metadata_source, why_added, new_parts_policy, pack_window, status, source_ids, aliases, genres, people, created_at, created_by, updated_at, updated_by)
			VALUES (?, ?, ?, ?, 'active', 'tmdb', 'by_hand', 'all', 0, 'running', ?, '[]', '[]', '[]', ?, '{"kind":"system"}', ?, '{"kind":"system"}')`,
			kind, name, strings.ToLower(name), year, ids, now, now)
		if err != nil {
			return err
		}
		id, err = r.LastInsertId()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// insertThemeVersion gives a title a main version in folder under root,
// made on disk, and answers the folder.
func insertThemeVersion(t *testing.T, s *database.Store, titleID, folderID int64, root, folder string, shared bool) string {
	t.Helper()
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		now := database.FormatTime(time.Now().UTC())
		var pick int64
		if err := tx.QueryRow(`SELECT id FROM pick_rules LIMIT 1`).Scan(&pick); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO versions (title_id, label, is_main, four_k, pick_rules_id, library_folder_id, folder_name, shared_folder, created_at, created_by, updated_at, updated_by)
			VALUES (?, 'Main', 1, 0, ?, ?, ?, ?, ?, '{"kind":"system"}', ?, '{"kind":"system"}')`, titleID, pick, folderID, folder, shared, now, now)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func (w *themeWorld) setKinds(t *testing.T, movies, shows bool) {
	t.Helper()
	if _, err := SaveThemeSongSettings(context.Background(), w.s, ThemeSongChange{Movies: &movies, Shows: &shows}, domain.System); err != nil {
		t.Fatal(err)
	}
}

func (w *themeWorld) row(t *testing.T, id int64) themeRow {
	t.Helper()
	r, _, err := readThemeRow(context.Background(), w.s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (w *themeWorld) record(path string, v map[string]any) {
	b, _ := json.Marshal(v)
	w.fake.records[path] = string(b)
}

func readTheme(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, themeFileName))
	if err != nil {
		t.Fatalf("no theme.mp3: %v", err)
	}
	return b
}

func noTheme(t *testing.T, dir string) {
	t.Helper()
	if p := themeIn(dir); p != "" {
		t.Fatalf("a theme was written: %s", p)
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".theme-") {
			t.Fatalf("a part file was left behind: %s", e.Name())
		}
	}
}

// A fresh install and an upgraded one both start with theme songs off for
// movies and shows, and a restart keeps whatever was chosen.
func TestThemeSongSettingsStartOff(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := database.Open(dir, database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ReadThemeSongSettings(ctx, s.Read()); err != nil || got.Movies || got.Shows {
		t.Fatalf("fresh install: %+v %v", got, err)
	}
	// An upgraded install already has settings of its own.
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		now := time.Now().UTC()
		if err := database.PutSetting(tx, "where_files_go", "id_files", "nfo", domain.System, now); err != nil {
			return err
		}
		return database.PutSetting(tx, "this_app", "trailers_movies", "on", domain.System, now)
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s, err = database.Open(dir, database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadThemeSongSettings(ctx, s.Read()); got.Movies || got.Shows {
		t.Fatalf("upgraded install: %+v", got)
	}
	if v, ok, _ := database.SettingFound(ctx, s.Read(), themeGroup, themeMoviesKey); ok {
		t.Fatalf("a start wrote the setting: %q", v)
	}
	on := true
	if _, err := SaveThemeSongSettings(ctx, s, ThemeSongChange{Shows: &on}, domain.System); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s, err = database.Open(dir, database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, _ := ReadThemeSongSettings(ctx, s.Read()); got.Movies || !got.Shows {
		t.Fatalf("after a restart: %+v", got)
	}
	for k, want := range map[[2]string]string{{"where_files_go", "id_files"}: "nfo", {"this_app", "trailers_movies"}: "on"} {
		if v, _ := database.Setting(ctx, s.Read(), k[0], k[1]); v != want {
			t.Fatalf("%v changed to %q", k, v)
		}
	}
}

// Each save changes only the values it names, both ways and again, and
// never another setting.
func TestThemeSongSettingsPartialSaves(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		return database.PutSetting(tx, "where_files_go", "id_files", "both", domain.System, time.Now().UTC())
	}); err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	steps := []struct {
		change ThemeSongChange
		want   ThemeSongSettings
	}{
		{ThemeSongChange{Movies: &yes}, ThemeSongSettings{Movies: true}},
		{ThemeSongChange{Shows: &yes}, ThemeSongSettings{Movies: true, Shows: true}},
		{ThemeSongChange{Movies: &no}, ThemeSongSettings{Shows: true}},
		{ThemeSongChange{}, ThemeSongSettings{Shows: true}},
		{ThemeSongChange{Movies: &yes}, ThemeSongSettings{Movies: true, Shows: true}},
		{ThemeSongChange{Shows: &no}, ThemeSongSettings{Movies: true}},
		{ThemeSongChange{Shows: &no}, ThemeSongSettings{Movies: true}},
		{ThemeSongChange{Movies: &no, Shows: &no}, ThemeSongSettings{}},
	}
	for i, st := range steps {
		got, err := SaveThemeSongSettings(ctx, s, st.change, domain.System)
		if err != nil || got != st.want {
			t.Fatalf("step %d: %+v %v, want %+v", i, got, err, st.want)
		}
		if again, _ := ReadThemeSongSettings(ctx, s.Read()); again != st.want {
			t.Fatalf("step %d read back %+v", i, again)
		}
	}
	if v, _ := database.Setting(ctx, s.Read(), "where_files_go", "id_files"); v != "both" {
		t.Fatalf("an unrelated setting changed to %q", v)
	}
}

// The settings route takes a part of the settings, as an older page or a
// script sends it, and keeps the rest.
func TestThemeSongSettingsRoute(t *testing.T) {
	w := newThemeWorld(t)
	mux := http.NewServeMux()
	(&ThemeSongHandlers{Themes: w.themes}).Routes(mux)
	put := func(body string) ThemeSongSettings {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/settings/theme-songs", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
		var s ThemeSongSettings
		_ = json.Unmarshal(rec.Body.Bytes(), &s)
		return s
	}
	if got := put(`{"shows": true}`); got != (ThemeSongSettings{Shows: true}) {
		t.Fatalf("shows on: %+v", got)
	}
	if got := put(`{"movies": true}`); got != (ThemeSongSettings{Movies: true, Shows: true}) {
		t.Fatalf("movies on: %+v", got)
	}
	if got := put(`{}`); got != (ThemeSongSettings{Movies: true, Shows: true}) {
		t.Fatalf("an empty save changed %+v", got)
	}
	if got := put(`{"shows": false}`); got != (ThemeSongSettings{Movies: true}) {
		t.Fatalf("shows off: %+v", got)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/settings/theme-songs", nil))
	if !strings.Contains(rec.Body.String(), `"movies":true`) || !strings.Contains(rec.Body.String(), `"shows":false`) {
		t.Fatalf("read %s", rec.Body)
	}
}

// ThemerrDB's record names a YouTube page, which stays a link: with no
// permitted audio for it, TelevisionTunes gives the movie's main theme.
func TestThemeMovieFallsBackToTelevisionTunes(t *testing.T) {
	w := newThemeWorld(t)
	w.setKinds(t, true, false)
	w.record("/ThemerrDB/movies/themoviedb/100001.json", map[string]any{"id": 100001, "imdb_id": "tt0100001", "youtube_theme_url": "https://www.youtube.com/watch?v=sample0001"})
	audio := fakeMP3(8, true, 1)
	w.fake.tracks = []themeTrack{{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: audio}}
	state, err := w.themes.find(context.Background(), w.movie)
	if err != nil || state != "saved" {
		t.Fatalf("state %q: %v", state, err)
	}
	if !bytes.Equal(readTheme(t, w.movieDir), audio) {
		t.Fatal("the theme is not the provider's audio")
	}
	r := w.row(t, w.movie)
	if r.Provider != "televisiontunes" || len(r.Links) == 0 || r.Links[0].URL != "https://www.youtube.com/watch?v=sample0001" {
		t.Fatalf("row %+v", r)
	}
}

// A successful ThemerrDB lookup with permitted audio saves it and never
// asks TelevisionTunes.
func TestThemePrimarySkipsFallback(t *testing.T) {
	w := newThemeWorld(t)
	w.setKinds(t, false, true)
	w.record("/ThemerrDB/tv_shows/themoviedb/200002.json", map[string]any{"id": 200002, "youtube_theme_url": "https://www.youtube.com/watch?v=sample0002"})
	// A movie record with the same id must never be read for the show.
	w.record("/ThemerrDB/movies/themoviedb/200002.json", map[string]any{"id": 200002, "youtube_theme_url": "https://www.youtube.com/watch?v=wrongkind"})
	audio := fakeMP3(6, false, 2)
	var asked string
	w.themes.Finder.PrimaryAudio = func(_ context.Context, kind, page string) ([]byte, error) {
		asked = kind + " " + page
		return audio, nil
	}
	state, err := w.themes.find(context.Background(), w.show)
	if err != nil || state != "saved" {
		t.Fatalf("state %q: %v", state, err)
	}
	if asked != "show https://www.youtube.com/watch?v=sample0002" {
		t.Fatalf("primary audio asked for %q", asked)
	}
	if n := w.fake.tunesHits.Load(); n != 0 {
		t.Fatalf("TelevisionTunes was asked %d times", n)
	}
	if !bytes.Equal(readTheme(t, w.showDir), audio) {
		t.Fatal("wrong audio")
	}
	if r := w.row(t, w.show); r.Provider != "themerrdb" || r.Source != "https://www.youtube.com/watch?v=sample0002" {
		t.Fatalf("row %+v", r)
	}
}

// Primary audio that is not MP3 (an HTML page) falls back as well.
func TestThemePrimaryInvalidAudioFallsBack(t *testing.T) {
	w := newThemeWorld(t)
	w.setKinds(t, true, false)
	w.record("/ThemerrDB/movies/themoviedb/100001.json", map[string]any{"id": 100001, "youtube_theme_url": "https://youtu.be/sample0003"})
	w.themes.Finder.PrimaryAudio = func(context.Context, string, string) ([]byte, error) {
		return []byte("<!doctype html><html>" + strings.Repeat("x", 9000) + "</html>"), nil
	}
	audio := fakeMP3(6, false, 3)
	w.fake.tracks = []themeTrack{{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: audio}}
	if state, err := w.themes.find(context.Background(), w.movie); err != nil || state != "saved" {
		t.Fatalf("state %q: %v", state, err)
	}
	if !bytes.Equal(readTheme(t, w.movieDir), audio) {
		t.Fatal("wrong audio")
	}
}

// A record for other ids, a missing record and a provider that is down
// all leave TelevisionTunes to answer.
func TestThemeMissingOrUnavailablePrimary(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(w *themeWorld)
	}{
		{"missing record", func(*themeWorld) {}},
		{"other ids", func(w *themeWorld) {
			w.record("/ThemerrDB/movies/themoviedb/100001.json", map[string]any{"id": 999, "youtube_theme_url": "https://www.youtube.com/watch?v=x"})
		}},
		{"down", func(w *themeWorld) { w.fake.themerrDown = true }},
		{"html", func(w *themeWorld) { w.fake.records["/ThemerrDB/movies/themoviedb/100001.json"] = "<html>oops</html>" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newThemeWorld(t)
			w.setKinds(t, true, false)
			c.set(w)
			w.fake.tracks = []themeTrack{{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: fakeMP3(6, false, 4)}}
			if state, err := w.themes.find(context.Background(), w.movie); err != nil || state != "saved" {
				t.Fatalf("state %q: %v", state, err)
			}
			if r := w.row(t, w.movie); c.name == "other ids" && len(r.Links) != 1 {
				t.Fatalf("another title's link was kept: %+v", r.Links)
			}
		})
	}
}

// Neither provider answering, no theme anywhere, and audio that turns out
// to be an HTML page all leave the folder untouched.
func TestThemeNothingUsable(t *testing.T) {
	ctx := context.Background()
	t.Run("both down", func(t *testing.T) {
		w := newThemeWorld(t)
		w.setKinds(t, true, false)
		w.fake.themerrDown, w.fake.tunesDown = true, true
		if state, err := w.themes.find(ctx, w.movie); state != "failed" || err == nil {
			t.Fatalf("state %q: %v", state, err)
		}
		noTheme(t, w.movieDir)
	})
	t.Run("none", func(t *testing.T) {
		w := newThemeWorld(t)
		w.setKinds(t, true, false)
		w.fake.tracks = []themeTrack{{Title: "Different Movie", Version: "Main Theme", Slug: "Different_Movie", Audio: fakeMP3(6, false, 5)}}
		if state, err := w.themes.find(ctx, w.movie); state != "none" || err != nil {
			t.Fatalf("state %q: %v", state, err)
		}
		noTheme(t, w.movieDir)
		if r := w.row(t, w.movie); len(r.Links) != 1 || !strings.Contains(r.Links[0].URL, "/search?q=") {
			t.Fatalf("no search link to review: %+v", r.Links)
		}
	})
	t.Run("html audio", func(t *testing.T) {
		w := newThemeWorld(t)
		w.setKinds(t, true, false)
		w.fake.tracks = []themeTrack{{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: []byte("<html><body>Not found</body></html>" + strings.Repeat(" ", 5000))}}
		state, err := w.themes.find(ctx, w.movie)
		if state != "choose" || err == nil {
			t.Fatalf("state %q: %v", state, err)
		}
		noTheme(t, w.movieDir)
	})
}

// Two titles of the same name are offered to choose from; the person's
// pick is saved.
func TestThemeAmbiguousAsksAndChoiceSaves(t *testing.T) {
	w := newThemeWorld(t)
	w.setKinds(t, true, false)
	pick := fakeMP3(6, false, 7)
	w.fake.tracks = []themeTrack{
		{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: fakeMP3(6, false, 6)},
		{Title: "Sample Movie (2001)", Version: "Main Theme", Slug: "Sample_Movie_2001", Audio: pick},
		{Title: "Sample Movie (1960)", Version: "Main Theme", Slug: "Sample_Movie_1960", Audio: fakeMP3(6, false, 8)},
	}
	ctx := context.Background()
	if state, err := w.themes.find(ctx, w.movie); state != "choose" || err != nil {
		t.Fatalf("state %q: %v", state, err)
	}
	noTheme(t, w.movieDir)
	r := w.row(t, w.movie)
	if len(r.Candidates) != 2 {
		t.Fatalf("candidates %+v (the 1960 one has another year)", r.Candidates)
	}
	var id string
	for _, c := range r.Candidates {
		if c.Year == 2001 {
			id = c.ID
		}
	}
	if _, err := w.themes.saveChosen(ctx, w.movie, "c99"); !errors.Is(err, ErrNoCandidate) {
		t.Fatalf("an unknown candidate: %v", err)
	}
	if state, err := w.themes.saveChosen(ctx, w.movie, id); state != "saved" || err != nil {
		t.Fatalf("state %q: %v", state, err)
	}
	if !bytes.Equal(readTheme(t, w.movieDir), pick) {
		t.Fatal("not the chosen audio")
	}
}

// A movie whose name is also a TV show's is never matched on its own: its
// TV adaptation may be the one found.
func TestThemeMovieNeverTakesTVAdaptation(t *testing.T) {
	w := newThemeWorld(t)
	w.setKinds(t, true, false)
	w.fake.tracks = []themeTrack{
		{Hub: "Sample Movie", Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie_TV", Audio: fakeMP3(6, false, 9)},
		{Title: "Sample Movie", Version: "TV Series Opening", Slug: "Sample_Movie_Series", Audio: fakeMP3(6, false, 10)},
	}
	if state, err := w.themes.find(context.Background(), w.movie); state != "choose" || err != nil {
		t.Fatalf("state %q: %v", state, err)
	}
	noTheme(t, w.movieDir)
	if r := w.row(t, w.movie); len(r.Candidates) != 1 || r.Candidates[0].Track != "Main Theme" {
		t.Fatalf("candidates %+v", r.Candidates)
	}
}

// A show's hub lists several tracks; the main theme wins over openings,
// endings and extended versions, and a movie of the show is left out.
func TestThemeShowPrefersMainTheme(t *testing.T) {
	w := newThemeWorld(t)
	w.setKinds(t, false, true)
	main := fakeMP3(6, false, 11)
	w.fake.tracks = []themeTrack{
		{Hub: "Sample Show", Title: "Sample Show", Version: "Ending", Slug: "Sample_Show_-_Ending", Audio: fakeMP3(6, false, 12)},
		{Hub: "Sample Show", Title: "Sample Show", Version: "Extended Version", Slug: "Sample_Show_-_Extended", Audio: fakeMP3(6, false, 13)},
		{Hub: "Sample Show", Title: "Sample Show", Version: "Main Theme", Slug: "Sample_Show", Audio: main},
		{Hub: "Sample Show", Title: "Sample Show", Version: "Season 2 Opening", Slug: "Sample_Show_-_Season_2", Audio: fakeMP3(6, false, 14)},
		{Title: "Sample Show", Version: "The Movie", Slug: "Sample_Show_-_The_Movie", Audio: fakeMP3(6, false, 15)},
	}
	if state, err := w.themes.find(context.Background(), w.show); state != "saved" || err != nil {
		t.Fatalf("state %q: %v", state, err)
	}
	if !bytes.Equal(readTheme(t, w.showDir), main) {
		t.Fatal("not the main theme")
	}
	for _, c := range w.row(t, w.show).Candidates {
		if c.Track == "The Movie" {
			t.Fatal("a movie of the show was offered")
		}
	}
}

// A theme already in the folder, by any case of its name, is never
// replaced: not by a lookup, a choice or a file given by hand.
func TestThemeKeepsExistingFile(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"theme.mp3", "Theme.MP3"} {
		t.Run(name, func(t *testing.T) {
			w := newThemeWorld(t)
			w.setKinds(t, true, false)
			mine := filepath.Join(w.movieDir, name)
			writeFile(t, mine, "my own theme")
			w.fake.tracks = []themeTrack{{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: fakeMP3(6, false, 16)}}
			if state, err := w.themes.find(ctx, w.movie); state != "present" || err != nil {
				t.Fatalf("state %q: %v", state, err)
			}
			if n := w.fake.tunesHits.Load() + w.fake.themerrHits.Load(); n != 0 {
				t.Fatalf("providers asked %d times for a title that has a theme", n)
			}
			if _, err := w.themes.SaveFile(ctx, w.movie, fakeMP3(6, false, 17)); !errors.Is(err, errThemePresent) {
				t.Fatalf("a file by hand replaced it: %v", err)
			}
			if b, _ := os.ReadFile(mine); string(b) != "my own theme" {
				t.Fatal("the existing theme changed")
			}
		})
	}
}

// A file given by hand is checked like a downloaded one.
func TestThemeSaveFileByHand(t *testing.T) {
	w := newThemeWorld(t)
	w.setKinds(t, true, false)
	ctx := context.Background()
	if _, err := w.themes.SaveFile(ctx, w.movie, []byte("<html>"+strings.Repeat("a", 5000)+"</html>")); !errors.Is(err, errNotMP3) {
		t.Fatalf("an HTML file was taken: %v", err)
	}
	noTheme(t, w.movieDir)
	audio := fakeMP3(6, true, 18)
	if state, err := w.themes.SaveFile(ctx, w.movie, audio); state != "saved" || err != nil {
		t.Fatalf("state %q: %v", state, err)
	}
	if !bytes.Equal(readTheme(t, w.movieDir), audio) {
		t.Fatal("wrong audio")
	}
	if r := w.row(t, w.movie); r.Provider != "manual" || r.State != "saved" {
		t.Fatalf("row %+v", r)
	}
}

// Writers racing for one folder: exactly one theme lands, whole, and no
// part file is left.
func TestThemeConcurrentWrites(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Sample Movie (2001)")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var won atomic.Int64
	bodies := make([][]byte, 16)
	for i := range bodies {
		bodies[i] = fakeMP3(6, false, byte(i+1))
		wg.Add(1)
		go func(b []byte) {
			defer wg.Done()
			_, err := publishTheme(root, dir, b)
			switch {
			case err == nil:
				won.Add(1)
			case !errors.Is(err, errThemePresent):
				t.Errorf("writer: %v", err)
			}
		}(bodies[i])
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d writers won", won.Load())
	}
	got := readTheme(t, dir)
	whole := false
	for _, b := range bodies {
		whole = whole || bytes.Equal(got, b)
	}
	if !whole {
		t.Fatal("the theme is a mix of writers")
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("left behind: %v", ents)
	}
	// The exclusive create used where links do not work refuses too.
	if err := createTheme(filepath.Join(dir, themeFileName), fakeMP3(6, false, 99)); !errors.Is(err, errThemePresent) {
		t.Fatalf("exclusive create: %v", err)
	}
	if !bytes.Equal(readTheme(t, dir), got) {
		t.Fatal("the theme changed")
	}
}

// Look-only and shared folders, a folder that is a link and a title with
// no folder are never written in, and nothing is asked for them.
func TestThemeRefusedFolders(t *testing.T) {
	ctx := context.Background()
	t.Run("look-only", func(t *testing.T) {
		w := newThemeWorld(t)
		w.setKinds(t, true, false)
		lo := insertThemeFolder(t, w.s, "movie", t.TempDir(), true)
		id := insertThemeTitle(t, w.s, "movie", "Sample Movie Two", 2002, `{"tmdb":"100002"}`)
		var root string
		_ = w.s.Read().QueryRow("SELECT path FROM library_folders WHERE id = ?", lo).Scan(&root)
		dir := insertThemeVersion(t, w.s, id, lo, root, "Sample Movie Two (2002)", false)
		if _, why, _ := readThemeTitle(ctx, w.s.Read(), id); why != themeLookOnly {
			t.Fatalf("why %q", why)
		}
		if err := w.themes.Find(ctx, id, domain.System); !errors.Is(err, ErrNoThemeFolder) {
			t.Fatalf("find: %v", err)
		}
		if _, err := w.themes.SaveFile(ctx, id, fakeMP3(6, false, 1)); !errors.Is(err, ErrNoThemeFolder) {
			t.Fatalf("by hand: %v", err)
		}
		if state, _ := w.themes.find(ctx, id); state != "skipped" {
			t.Fatalf("state %q", state)
		}
		noTheme(t, dir)
	})
	t.Run("shared", func(t *testing.T) {
		w := newThemeWorld(t)
		w.setKinds(t, true, false)
		other := insertThemeTitle(t, w.s, "movie", "Sample Movie Three", 2003, `{"tmdb":"100003"}`)
		insertThemeVersion(t, w.s, other, w.movieFolderID, w.movieRoot, "Sample Movie (2001)", false)
		marked := insertThemeTitle(t, w.s, "movie", "Sample Movie Four", 2004, `{"tmdb":"100004"}`)
		insertThemeVersion(t, w.s, marked, w.movieFolderID, w.movieRoot, "Collection", true)
		for _, id := range []int64{w.movie, other, marked} {
			if _, why, _ := readThemeTitle(ctx, w.s.Read(), id); why != themeShared {
				t.Fatalf("title %d: why %q", id, why)
			}
			if state, _ := w.themes.find(ctx, id); state != "skipped" {
				t.Fatalf("title %d: state %q", id, state)
			}
		}
		noTheme(t, w.movieDir)
		if n := w.fake.tunesHits.Load() + w.fake.themerrHits.Load(); n != 0 {
			t.Fatalf("providers asked %d times", n)
		}
	})
	t.Run("link", func(t *testing.T) {
		w := newThemeWorld(t)
		w.setKinds(t, true, false)
		outside := t.TempDir()
		id := insertThemeTitle(t, w.s, "movie", "Sample Movie Five", 2005, `{"tmdb":"100005"}`)
		insertThemeVersion(t, w.s, id, w.movieFolderID, w.movieRoot, "Sample Movie Five (2005)", false)
		link := filepath.Join(w.movieRoot, "Sample Movie Five (2005)")
		_ = os.Remove(link)
		if err := os.Symlink(outside, link); err != nil {
			t.Skip("no symlinks here")
		}
		if _, why, _ := readThemeTitle(ctx, w.s.Read(), id); why == "" {
			t.Fatal("a linked folder was taken")
		}
		if _, err := publishTheme(w.movieRoot, link, fakeMP3(6, false, 1)); !errors.Is(err, errThemeFolder) {
			t.Fatalf("publish through a link: %v", err)
		}
		noTheme(t, outside)
	})
	t.Run("hands-off", func(t *testing.T) {
		w := newThemeWorld(t)
		w.setKinds(t, true, false)
		if err := parts.SetHandsOff(ctx, w.s, nil, true, domain.System); err != nil {
			t.Fatal(err)
		}
		if err := w.themes.Find(ctx, w.movie, domain.System); !errors.Is(err, ErrThemeSongsOff) {
			t.Fatalf("find in hands-off mode: %v", err)
		}
		noTheme(t, w.movieDir)
	})
}

// downloadFor makes a finished download of the title's slots (a pack when
// there are several) and answers its id.
func downloadFor(t *testing.T, s *database.Store, slots ...int64) int64 {
	t.Helper()
	var ids []string
	for _, id := range slots {
		ids = append(ids, strconv.FormatInt(id, 10))
	}
	var dl int64
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO downloaders (created_at, created_by, updated_at, updated_by, name, adapter, protocol, url)
			SELECT '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', 'stand-in', 'qbittorrent', 'torrent', 'http://stand-in'
			WHERE NOT EXISTS (SELECT 1 FROM downloaders)`); err != nil {
			return err
		}
		r, err := tx.Exec(`INSERT INTO downloads (created_at, created_by, updated_at, updated_by, downloader_id, slot_ids, external_id, state, started_by)
			VALUES ('2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', (SELECT MIN(id) FROM downloaders), ?, ?, 'finished', '{}')`,
			"["+strings.Join(ids, ",")+"]", "dl"+strings.Join(ids, "-")+strconv.FormatInt(time.Now().UnixNano(), 10))
		if err != nil {
			return err
		}
		dl, err = r.LastInsertId()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return dl
}

// slotsFor gives a seeded title items and slots on its main version.
func slotsFor(t *testing.T, s *database.Store, titleID int64, n int) []int64 {
	t.Helper()
	var out []int64
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		now := database.FormatTime(time.Now().UTC())
		var ver int64
		if err := tx.QueryRow("SELECT id FROM versions WHERE title_id = ? AND is_main = 1", titleID).Scan(&ver); err != nil {
			return err
		}
		for i := 1; i <= n; i++ {
			ir, err := tx.Exec(`INSERT INTO items (title_id, kind, name, numbers, keep_up_to_date, source_ids, created_at, created_by, updated_at, updated_by)
				VALUES (?, 'episode', ?, ?, 1, '{}', ?, '{"kind":"system"}', ?, '{"kind":"system"}')`, titleID, fmt.Sprintf("Part %d", i), fmt.Sprintf(`{"season":1,"episode":%d}`, i), now, now)
			if err != nil {
				return err
			}
			item, _ := ir.LastInsertId()
			sr, err := tx.Exec(`INSERT INTO slots (item_id, version_id, state, created_at, created_by, updated_at, updated_by)
				VALUES (?, ?, 'in_library', ?, '{"kind":"system"}', ?, '{"kind":"system"}')`, item, ver, now, now)
			if err != nil {
				return err
			}
			slot, _ := sr.LastInsertId()
			out = append(out, slot)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func themeJobs(t *testing.T, s *database.Store) int {
	t.Helper()
	var n int
	_ = s.Read().QueryRow("SELECT COUNT(*) FROM jobs WHERE kind IN (?, ?, ?)", KindFindThemeSong, KindSaveThemeSong, KindFillThemeSongs).Scan(&n)
	return n
}

// A title's first import queues one look for its theme; a later import,
// another file of a pack and a second download of the title queue none.
// A kind that is off, and the switch off, queue nothing at all.
func TestThemeAfterImport(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	w.themes.Queue = jobs.New(w.s, jobs.Options{})
	movieSlots := slotsFor(t, w.s, w.movie, 1)
	showSlots := slotsFor(t, w.s, w.show, 3)

	// Off by default: no job, no row.
	w.themes.AfterImport(ctx, downloadFor(t, w.s, movieSlots...))
	if n := themeJobs(t, w.s); n != 0 {
		t.Fatalf("queued %d with the setting off", n)
	}
	// Movies on, shows off: only the movie.
	w.setKinds(t, true, false)
	w.themes.AfterImport(ctx, downloadFor(t, w.s, showSlots...))
	if n := themeJobs(t, w.s); n != 0 {
		t.Fatalf("a show was queued with shows off (%d)", n)
	}
	first := downloadFor(t, w.s, movieSlots...)
	w.themes.AfterImport(ctx, first)
	w.themes.AfterImport(ctx, first)
	w.themes.AfterImport(ctx, downloadFor(t, w.s, movieSlots...))
	if n := themeJobs(t, w.s); n != 1 {
		t.Fatalf("queued %d for one movie", n)
	}
	if r := w.row(t, w.movie); r.State != "queued" {
		t.Fatalf("row %+v", r)
	}
	// A season pack of the show: one look.
	w.setKinds(t, true, true)
	w.themes.AfterImport(ctx, downloadFor(t, w.s, showSlots...))
	w.themes.AfterImport(ctx, downloadFor(t, w.s, showSlots[1]))
	if n := themeJobs(t, w.s); n != 2 {
		t.Fatalf("queued %d after the pack", n)
	}
	// An unknown download (an import that never finished) does nothing.
	w.themes.AfterImport(ctx, 987654)
	// The switch off: nothing, even for a title never looked at.
	other := insertThemeTitle(t, w.s, "movie", "Sample Movie Six", 2006, `{"tmdb":"100006"}`)
	insertThemeVersion(t, w.s, other, w.movieFolderID, w.movieRoot, "Sample Movie Six (2006)", false)
	otherSlots := slotsFor(t, w.s, other, 1)
	t.Setenv("HOLYARRS_FLAGS", "")
	w.themes.AfterImport(ctx, downloadFor(t, w.s, otherSlots...))
	if n := themeJobs(t, w.s); n != 2 {
		t.Fatalf("queued with the switch off (%d)", n)
	}
	if n := w.fake.tunesHits.Load() + w.fake.themerrHits.Load(); n != 0 {
		t.Fatalf("an import asked the providers itself (%d)", n)
	}
}

// Work queued while on finds the setting off when it runs: no request, no
// file, and the title may be queued again once it is back on. Turning the
// setting off deletes no theme already saved.
func TestThemeTurnedOffBeforeTheJobRuns(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	q := jobs.New(w.s, jobs.Options{Workers: 1, PollInterval: 5 * time.Millisecond, BaseBackoff: 10 * time.Millisecond})
	w.themes.Queue = q
	w.themes.Register(q)
	w.fake.tracks = []themeTrack{{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: fakeMP3(6, false, 1)},
		{Hub: "Sample Show", Title: "Sample Show", Version: "Main Theme", Slug: "Sample_Show", Audio: fakeMP3(6, false, 2)}}
	w.setKinds(t, true, true)
	if err := w.themes.Find(ctx, w.movie, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := w.themes.FillMissing(ctx, domain.System); err != nil {
		t.Fatal(err)
	}
	w.setKinds(t, false, false)
	if err := q.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Stop)
	waitThemeJobs(t, w.s)
	if n := w.fake.tunesHits.Load() + w.fake.themerrHits.Load(); n != 0 {
		t.Fatalf("providers asked %d times after the setting went off", n)
	}
	noTheme(t, w.movieDir)
	noTheme(t, w.showDir)
	if _, found, _ := readThemeRow(ctx, w.s.Read(), w.movie); found {
		t.Fatal("the queued row stayed, so the title could never be looked at again")
	}
	// Back on: it runs, and turning it off again deletes nothing.
	w.setKinds(t, true, false)
	if err := w.themes.Find(ctx, w.movie, domain.System); err != nil {
		t.Fatal(err)
	}
	waitThemeJobs(t, w.s)
	saved := readTheme(t, w.movieDir)
	w.setKinds(t, false, false)
	if err := w.themes.Find(ctx, w.movie, domain.System); !errors.Is(err, ErrThemeSongsOff) {
		t.Fatalf("find while off: %v", err)
	}
	if _, err := w.themes.FillMissing(ctx, domain.System); !errors.Is(err, ErrThemeSongsOff) {
		t.Fatalf("fill while off: %v", err)
	}
	if !bytes.Equal(readTheme(t, w.movieDir), saved) {
		t.Fatal("turning it off changed the theme")
	}
	// The switch off: the job skips too.
	w.setKinds(t, true, true)
	t.Setenv("HOLYARRS_FLAGS", "")
	before := w.fake.tunesHits.Load()
	if _, _, err := q.Enqueue(ctx, KindFindThemeSong, &domain.Subject{Type: "title", ID: w.show}, nil, "", domain.System); err != nil {
		t.Fatal(err)
	}
	waitThemeJobs(t, w.s)
	if w.fake.tunesHits.Load() != before {
		t.Fatal("a job ran with the switch off")
	}
	noTheme(t, w.showDir)
}

func waitThemeJobs(t *testing.T, s *database.Store) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var n int
		_ = s.Read().QueryRow("SELECT COUNT(*) FROM jobs WHERE kind IN (?, ?, ?) AND state IN ('queued', 'running')",
			KindFindThemeSong, KindSaveThemeSong, KindFillThemeSongs).Scan(&n)
		if n == 0 {
			return
		}
	}
	t.Fatal("theme jobs did not finish")
}

// Fill missing themes looks for every title of the kinds that are on,
// skipping the ones with a theme or waiting for a choice.
func TestThemeFillMissing(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	q := jobs.New(w.s, jobs.Options{Workers: 1, PollInterval: 5 * time.Millisecond, BaseBackoff: 10 * time.Millisecond})
	w.themes.Queue = q
	w.themes.Register(q)
	if err := q.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Stop)
	waiting := insertThemeTitle(t, w.s, "movie", "Sample Movie Seven", 2007, `{"tmdb":"100007"}`)
	waitDir := insertThemeVersion(t, w.s, waiting, w.movieFolderID, w.movieRoot, "Sample Movie Seven (2007)", false)
	if err := writeThemeRow(ctx, w.s, waiting, themeRow{State: "choose"}); err != nil {
		t.Fatal(err)
	}
	w.fake.tracks = []themeTrack{
		{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: fakeMP3(6, false, 1)},
		{Title: "Sample Movie Seven", Version: "Main Theme", Slug: "Sample_Movie_Seven", Audio: fakeMP3(6, false, 2)},
		{Hub: "Sample Show", Title: "Sample Show", Version: "Main Theme", Slug: "Sample_Show", Audio: fakeMP3(6, false, 3)},
	}
	w.setKinds(t, true, false)
	if _, err := w.themes.FillMissing(ctx, domain.System); err != nil {
		t.Fatal(err)
	}
	waitThemeJobs(t, w.s)
	readTheme(t, w.movieDir)
	noTheme(t, w.showDir) // shows are off
	noTheme(t, waitDir)   // a person chooses this one
}

// Only provider hosts and the paths a lookup uses are ever asked, a
// redirect included.
func TestThemeFetchAllowlist(t *testing.T) {
	outbound.Reset()
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(fakeMP3(6, false, 1)) }))
	defer evil.Close()
	var hits atomic.Int64
	tunes := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, evil.URL+"/uploads/audio/x.mp3", http.StatusFound)
	}))
	defer tunes.Close()
	f := newThemeFetch(&http.Client{Transport: http.DefaultTransport}, "https://themerr.example", tunes.URL)
	f.Gap = 0
	ctx := context.Background()
	if _, err := f.audio(ctx, tunes.URL+"/download.php?f=x"); err == nil {
		t.Fatal("a redirect to another host was followed")
	}
	for _, raw := range []string{evil.URL + "/uploads/audio/x.mp3", tunes.URL + "/admin", tunes.URL + "/a/b.html",
		tunes.URL + "/uploads/audio/x.exe", "https://themerr.example/ThemerrDB/other/x.json", "https://themerr.example/etc/passwd"} {
		if _, err := f.get(ctx, raw, 1024, "*/*"); !errors.Is(err, errThemeHost) {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	if _, err := f.resolve(tunes.URL+"/", "https://elsewhere.example/x.html"); !errors.Is(err, errThemeHost) {
		t.Fatalf("a link to elsewhere resolved: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("the provider was asked %d times", hits.Load())
	}
	for _, ok := range []string{"https://themerr.example/ThemerrDB/movies/themoviedb/1.json", "https://themerr.example/ThemerrDB/movies/imdb/tt0000001.json", "https://themerr.example/ThemerrDB/tv_shows/themoviedb/2.json"} {
		u, _ := http.NewRequest("GET", ok, nil)
		if !f.allowed(u.URL) {
			t.Fatalf("%s refused", ok)
		}
	}
}

// Pages are cached, and a gap is kept between two requests to one host.
func TestThemeFetchCacheAndPace(t *testing.T) {
	outbound.Reset()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("<html></html>"))
	}))
	defer srv.Close()
	f := newThemeFetch(&http.Client{Transport: http.DefaultTransport}, "https://themerr.example", srv.URL)
	f.Gap = 60 * time.Millisecond
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := f.page(ctx, srv.URL+"/search?q=sample", themePageLimit); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("asked %d times for one cached page", hits.Load())
	}
	start := time.Now()
	_, _ = f.page(ctx, srv.URL+"/search?q=one", themePageLimit)
	_, _ = f.page(ctx, srv.URL+"/search?q=two", themePageLimit)
	if time.Since(start) < 60*time.Millisecond {
		t.Fatal("no gap between requests")
	}
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("a"), 4096))
	}))
	defer big.Close()
	g := newThemeFetch(&http.Client{Transport: http.DefaultTransport}, "https://themerr.example", big.URL)
	g.Gap = 0
	if _, err := g.get(ctx, big.URL+"/search?q=x", 1024, "*/*"); !errors.Is(err, errThemeTooBig) {
		t.Fatalf("an answer over the limit: %v", err)
	}
}

func TestCheckMP3(t *testing.T) {
	for name, c := range map[string]struct {
		b  []byte
		ok bool
	}{
		"frames":    {fakeMP3(6, false, 1), true},
		"tagged":    {fakeMP3(6, true, 1), true},
		"html":      {[]byte("<!DOCTYPE html><html>" + strings.Repeat("x", 6000)), false},
		"too small": {fakeMP3(2, false, 1)[:500], false},
		"noise":     {bytes.Repeat([]byte{0xff, 0x00, 0x12}, 3000), false},
		"one frame": {append(fakeMP3(1, false, 1), make([]byte, 4000)...), false},
		"empty":     {nil, false},
	} {
		if err := checkMP3(c.b); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestThemeMatching(t *testing.T) {
	for _, c := range [][2]string{{"Sample & Friends", "sample and friends"}, {"The Sample Show (2010)", "sample show"},
		{"Sámple Shöw", "sample show"}, {"Sample: The Show!", "sample the show"}} {
		if got := normTheme(c[0]); got != c[1] {
			t.Errorf("normTheme(%q) = %q, want %q", c[0], got, c[1])
		}
	}
	if !(trackScore("Main Theme") > trackScore("Opening") && trackScore("Opening") > trackScore("Instrumental") &&
		trackScore("Instrumental") > trackScore("Ending") && trackScore("") > trackScore("Extended Version")) {
		t.Error("track order")
	}
	if !otherKind("movie", "Sample TV Series Opening") || otherKind("movie", "Main Theme") || !otherKind("show", "Sample The Movie") {
		t.Error("media type words")
	}
	if pickTheme([]ThemeCandidate{{Title: "A", Score: 100}, {Title: "A", Score: 100}}) != nil {
		t.Error("a tie was taken")
	}
	if pickTheme([]ThemeCandidate{{Title: "A", Score: 70}}) != nil {
		t.Error("an opening alone was taken as the main theme")
	}
	if pickTheme([]ThemeCandidate{{Title: "A", Score: 100}, {Title: "A", Score: 20}}) == nil {
		t.Error("a clear main theme was not taken")
	}
	if youTubePage("https://evil.example/watch?v=1") != "" || youTubePage("http://www.youtube.com/watch?v=1") != "" {
		t.Error("a non-YouTube or plain http link was kept")
	}
}

// A saved theme gets the same permissions as any file HolyArrs makes (0666
// less the umask), not a private temp file's 0600, so a media server
// running as another user can read it.
func TestThemeFileMode(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Sample Movie (2001)")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := publishTheme(root, dir, fakeMP3(6, false, 1))
	if err != nil {
		t.Fatal(err)
	}
	ref := filepath.Join(root, "reference")
	f, err := os.OpenFile(ref, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	got, _ := os.Stat(p)
	want, _ := os.Stat(ref)
	if got.Mode().Perm() != want.Mode().Perm() {
		t.Fatalf("theme.mp3 is %v, an ordinary new file %v", got.Mode().Perm(), want.Mode().Perm())
	}
}

// Turning the kind off while ThemerrDB is asked stops there: TelevisionTunes
// is not asked, nothing is written and the queued row goes.
func TestThemeTurnedOffDuringPrimary(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	w.setKinds(t, true, false)
	w.record("/ThemerrDB/movies/themoviedb/100001.json", map[string]any{"id": 100001, "youtube_theme_url": "https://www.youtube.com/watch?v=sample0004"})
	w.fake.tracks = []themeTrack{{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: fakeMP3(6, false, 1)}}
	if _, err := claimThemeRow(ctx, w.s, w.movie); err != nil {
		t.Fatal(err)
	}
	w.themes.Finder.PrimaryAudio = func(context.Context, string, string) ([]byte, error) {
		w.setKinds(t, false, false)
		return nil, errors.New("no permitted audio")
	}
	if state, err := w.themes.find(ctx, w.movie); state != "skipped" || err != nil {
		t.Fatalf("state %q: %v", state, err)
	}
	if n := w.fake.tunesHits.Load(); n != 0 {
		t.Fatalf("TelevisionTunes asked %d times after the setting went off", n)
	}
	noTheme(t, w.movieDir)
	if _, found, _ := readThemeRow(ctx, w.s.Read(), w.movie); found {
		t.Fatal("a stale queued row stayed")
	}
}

// What changed while the audio came is read again under the files lock:
// a setting turned off, a folder now shared and a folder renamed all stop
// the write.
func TestThemeRecheckedBeforeWriting(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		change func(t *testing.T, w *themeWorld)
	}{
		{"turned off", func(t *testing.T, w *themeWorld) { w.setKinds(t, false, true) }},
		{"switch off", func(t *testing.T, _ *themeWorld) { t.Setenv("HOLYARRS_FLAGS", "") }},
		{"now shared", func(t *testing.T, w *themeWorld) {
			if err := w.s.Write(ctx, func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE versions SET shared_folder = 1 WHERE title_id = ?", w.movie)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}},
		{"renamed", func(t *testing.T, w *themeWorld) {
			if err := w.s.Write(ctx, func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE versions SET folder_name = 'Sample Movie (2001) Renamed' WHERE title_id = ?", w.movie)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(w.movieRoot, "Sample Movie (2001) Renamed"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newThemeWorld(t)
			w.setKinds(t, true, true)
			w.record("/ThemerrDB/movies/themoviedb/100001.json", map[string]any{"id": 100001, "youtube_theme_url": "https://www.youtube.com/watch?v=sample0005"})
			w.themes.Finder.PrimaryAudio = func(context.Context, string, string) ([]byte, error) {
				return fakeMP3(6, false, 1), nil
			}
			t0, why, err := readThemeTitle(ctx, w.s.Read(), w.movie)
			if err != nil || why != "" {
				t.Fatalf("%q %v", why, err)
			}
			c.change(t, w)
			if state, _ := w.themes.saveFound(ctx, t0, ThemeCandidate{Provider: "themerrdb"}, fakeMP3(6, false, 1), themeRow{}); state != "skipped" {
				t.Fatalf("state %q", state)
			}
			noTheme(t, w.movieDir)
			noTheme(t, filepath.Join(w.movieRoot, "Sample Movie (2001) Renamed"))
		})
	}
}

// Turning the kind off between two provider requests stops the next one:
// after the search, no title page, track page or audio is asked.
func TestThemeTurnedOffBetweenRequests(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	w.setKinds(t, false, true)
	w.fake.tracks = []themeTrack{{Hub: "Sample Show", Title: "Sample Show", Version: "Main Theme", Slug: "Sample_Show", Audio: fakeMP3(6, false, 1)}}
	if _, err := claimThemeRow(ctx, w.s, w.show); err != nil {
		t.Fatal(err)
	}
	w.fake.onTunes = func(path string) {
		if path == "/search" {
			no := false
			_, _ = SaveThemeSongSettings(ctx, w.s, ThemeSongChange{Shows: &no}, domain.System)
		}
	}
	if state, err := w.themes.find(ctx, w.show); state != "skipped" || err != nil {
		t.Fatalf("state %q: %v", state, err)
	}
	if got := w.fake.asked(); len(got) != 1 || !strings.HasPrefix(got[0], "/search?") {
		t.Fatalf("asked after the setting went off: %v", got)
	}
	noTheme(t, w.showDir)
	if _, found, _ := readThemeRow(ctx, w.s.Read(), w.show); found {
		t.Fatal("a stale queued row stayed")
	}
	// The same for a chosen candidate: the track page is asked, the audio not.
	w.setKinds(t, false, true)
	if err := writeThemeRow(ctx, w.s, w.show, themeRow{State: "choose", Candidates: []ThemeCandidate{{ID: "c1", Provider: "televisiontunes", Title: "Sample Show", Track: "Main Theme", Page: w.fake.tunes.URL + "/Sample_Show.html"}}}); err != nil {
		t.Fatal(err)
	}
	w.fake.onTunes = func(path string) {
		if strings.HasSuffix(path, ".html") {
			no := false
			_, _ = SaveThemeSongSettings(ctx, w.s, ThemeSongChange{Shows: &no}, domain.System)
		}
	}
	before := len(w.fake.asked())
	if state, _ := w.themes.saveChosen(ctx, w.show, "c1"); state != "skipped" {
		t.Fatalf("state %q", state)
	}
	if got := w.fake.asked()[before:]; len(got) != 1 || !strings.HasSuffix(got[0], ".html") {
		t.Fatalf("asked after the setting went off: %v", got)
	}
	noTheme(t, w.showDir)
}

// Fill missing themes: with both kinds off it reads nothing; turned off
// part way it stops; a theme deleted from disk since is filled again.
func TestThemeFillStopsAndRefills(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	q := jobs.New(w.s, jobs.Options{Workers: 1, PollInterval: 5 * time.Millisecond, BaseBackoff: 10 * time.Millisecond})
	w.themes.Queue = q
	w.themes.Register(q)
	if err := q.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Stop)
	second := insertThemeTitle(t, w.s, "movie", "Sample Movie Eight", 2008, `{"tmdb":"100008"}`)
	secondDir := insertThemeVersion(t, w.s, second, w.movieFolderID, w.movieRoot, "Sample Movie Eight (2008)", false)
	w.fake.tracks = []themeTrack{
		{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: fakeMP3(6, false, 1)},
		{Title: "Sample Movie Eight", Version: "Main Theme", Slug: "Sample_Movie_Eight", Audio: fakeMP3(6, false, 2)},
	}
	// Both off: the job is refused, and one queued anyway does nothing.
	if _, err := w.themes.FillMissing(ctx, domain.System); !errors.Is(err, ErrThemeSongsOff) {
		t.Fatalf("fill while off: %v", err)
	}
	if _, _, err := q.Enqueue(ctx, KindFillThemeSongs, nil, nil, "", domain.System); err != nil {
		t.Fatal(err)
	}
	waitThemeJobs(t, w.s)
	if n := w.fake.tunesHits.Load() + w.fake.themerrHits.Load(); n != 0 {
		t.Fatalf("asked %d times with both off", n)
	}
	// Turned off after the first title's audio: the second is never asked.
	w.setKinds(t, true, false)
	w.fake.onTunes = func(path string) {
		if strings.HasPrefix(path, "/uploads/audio/") {
			no := false
			_, _ = SaveThemeSongSettings(ctx, w.s, ThemeSongChange{Movies: &no}, domain.System)
		}
	}
	if _, err := w.themes.FillMissing(ctx, domain.System); err != nil {
		t.Fatal(err)
	}
	waitThemeJobs(t, w.s)
	searches := 0
	for _, p := range w.fake.asked() {
		if strings.HasPrefix(p, "/search?") {
			searches++
		}
	}
	if searches != 1 {
		t.Fatalf("searched %d titles; the fill went on after the setting went off", searches)
	}
	noTheme(t, secondDir)
	// A saved theme deleted by hand is filled again; one still there is not asked for.
	w.fake.onTunes = nil
	w.setKinds(t, true, false)
	if err := writeThemeRow(ctx, w.s, w.movie, themeRow{State: "saved", Path: filepath.Join(w.movieDir, themeFileName)}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(secondDir, themeFileName), "kept")
	if err := writeThemeRow(ctx, w.s, second, themeRow{State: "present"}); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(w.movieDir, themeFileName))
	before := len(w.fake.asked())
	if _, err := w.themes.FillMissing(ctx, domain.System); err != nil {
		t.Fatal(err)
	}
	waitThemeJobs(t, w.s)
	readTheme(t, w.movieDir)
	if b, _ := os.ReadFile(filepath.Join(secondDir, themeFileName)); string(b) != "kept" {
		t.Fatal("a theme still there was replaced")
	}
	for _, p := range w.fake.asked()[before:] {
		if strings.Contains(p, "Eight") {
			t.Fatalf("asked for a title that has its theme: %s", p)
		}
	}
}

// Only a clean folder strictly below the Library folder takes a theme.
func TestThemeFolderMustBeBelowTheRoot(t *testing.T) {
	root := t.TempDir()
	in := filepath.Join(root, "Sample Movie (2001)")
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	if !safeThemeDir(root, in) {
		t.Fatal("a title folder was refused")
	}
	for name, dir := range map[string]string{
		"the Library folder itself": root,
		"dots":                      root + "/Sample Movie (2001)/../Sample Movie (2001)",
		"trailing slash":            in + "/",
		"doubled slash":             root + "//Sample Movie (2001)",
		"outside":                   filepath.Dir(root),
		"relative":                  "Sample Movie (2001)",
	} {
		if safeThemeDir(root, dir) {
			t.Errorf("%s was taken", name)
		}
	}
	if _, err := publishTheme(root, root, fakeMP3(6, false, 1)); !errors.Is(err, errThemeFolder) {
		t.Fatalf("theme written in the Library folder itself: %v", err)
	}
	noTheme(t, root)
}

// A version whose folder name only cleaning makes real, or that is the
// Library folder itself, gives the title no folder of its own.
func TestThemeRefusesUncleanFolderNames(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	for _, name := range []string{".", "./Sample Movie (2001)", "Sample Movie (2001)/", "x/../Sample Movie (2001)"} {
		if err := w.s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "UPDATE versions SET folder_name = ? WHERE title_id = ?", name, w.movie)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if tt, why, err := readThemeTitle(ctx, w.s.Read(), w.movie); err != nil || tt.Dir != "" || why == "" {
			t.Errorf("%q: dir %q why %q err %v", name, tt.Dir, why, err)
		}
	}
}

// migrationsBefore is the main migrations older than the theme songs one,
// read from the source folder: a database made with them is one the release
// before this feature left behind.
func migrationsBefore(t *testing.T, n int) fstest.MapFS {
	t.Helper()
	src := os.DirFS(filepath.Join("..", "core", "database", "migrations", "main"))
	entries, err := fs.ReadDir(src, ".")
	if err != nil {
		t.Fatal(err)
	}
	out := fstest.MapFS{}
	for _, e := range entries {
		v, err := strconv.Atoi(strings.SplitN(e.Name(), "_", 2)[0])
		if err != nil || v >= n {
			continue
		}
		b, err := fs.ReadFile(src, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = &fstest.MapFile{Data: b}
	}
	if len(out) == 0 {
		t.Fatal("no older migrations found")
	}
	return out
}

func allSettings(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT grp, key, value, updated_at, updated_by FROM settings`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var g, k, v, at, by string
		if err := rows.Scan(&g, &k, &v, &at, &by); err != nil {
			t.Fatal(err)
		}
		out[g+"/"+k] = v + "|" + at + "|" + by
	}
	return out
}

// An install from the release before theme songs: the migration adds its
// table, both kinds stay off, and every setting it already had is the same
// after the upgrade, after saving one kind and after another restart.
func TestThemeSongsUpgradeKeepsSettings(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	old, err := database.Open(dir, database.Options{MainMigrations: migrationsBefore(t, 233)})
	if err != nil {
		t.Fatal(err)
	}
	var tables int
	_ = old.Read().QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'theme_songs'`).Scan(&tables)
	if tables != 0 {
		t.Fatal("the older database already has theme_songs")
	}
	if err := old.Write(ctx, func(tx *sql.Tx) error {
		now := time.Now().UTC().Add(-time.Hour)
		for _, s := range [][3]string{
			{"where_files_go", "id_files", "nfo"},
			{"where_files_go", "file_rules", `{"movie":"{title} ({year})"}`},
			{"this_app", "trailers_movies", "on"},
			{"this_app", "trailers_shows", "off"},
			{"what_to_pick", "language", "en"},
		} {
			if err := database.PutSetting(tx, s[0], s[1], s[2], domain.System, now); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := allSettings(t, old.Read())
	_ = old.Close()

	s, err := database.Open(dir, database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Read().QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'theme_songs'`).Scan(&tables)
	if tables != 1 {
		t.Fatal("the upgrade did not add theme_songs")
	}
	if got, err := ReadThemeSongSettings(ctx, s.Read()); err != nil || got.Movies || got.Shows {
		t.Fatalf("upgraded install: %+v %v", got, err)
	}
	if after := allSettings(t, s.Read()); !reflect.DeepEqual(after, before) {
		t.Fatalf("the upgrade changed settings:\nbefore %v\nafter  %v", before, after)
	}
	yes := true
	if _, err := SaveThemeSongSettings(ctx, s, ThemeSongChange{Shows: &yes}, domain.System); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	s, err = database.Open(dir, database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, _ := ReadThemeSongSettings(ctx, s.Read()); got.Movies || !got.Shows {
		t.Fatalf("after a restart: %+v", got)
	}
	after := allSettings(t, s.Read())
	delete(after, themeGroup+"/"+themeShowsKey)
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("saving a kind changed other settings:\nbefore %v\nafter  %v", before, after)
	}
}

// A server put together without providers answers the routes but fetches
// and writes nothing, and never fails on the missing finder.
func TestThemeWithoutProviders(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	w.setKinds(t, true, true)
	bare := &ThemeSongs{Store: w.s, KindOn: w.themes.KindOn}
	if err := writeThemeRow(ctx, w.s, w.movie, themeRow{State: "choose", Candidates: []ThemeCandidate{{ID: "c1", Provider: "televisiontunes", Title: "Sample Movie", Track: "Main Theme", Page: w.fake.tunes.URL + "/Sample_Movie.html"}}}); err != nil {
		t.Fatal(err)
	}
	if state, err := bare.saveChosen(ctx, w.movie, "c1"); state != "skipped" || err != nil {
		t.Fatalf("state %q: %v", state, err)
	}
	if state, err := bare.find(ctx, w.movie); err != nil || state == "saved" {
		t.Fatalf("state %q: %v", state, err)
	}
	noTheme(t, w.movieDir)
	if n := w.fake.tunesHits.Load() + w.fake.themerrHits.Load(); n != 0 {
		t.Fatalf("asked providers %d times", n)
	}
}

func themeIDs(cs []ThemeCandidate) map[string]string {
	out := map[string]string{}
	for _, c := range cs {
		out[c.ID] = c.Page
	}
	return out
}

// A candidate's id comes from its provider and page: a look run again with
// the provider answering in another order gives every page the same id, a
// preview of an id plays that page's audio, and choosing it saves that audio.
func TestThemePreviewAndChoiceByStableID(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	q := jobs.New(w.s, jobs.Options{Workers: 1, PollInterval: 5 * time.Millisecond, BaseBackoff: 10 * time.Millisecond})
	w.themes.Queue = q
	w.themes.Register(q)
	if err := q.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Stop)
	w.setKinds(t, true, false)
	pick, other := fakeMP3(6, false, 7), fakeMP3(6, false, 6)
	tracks := []themeTrack{
		{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: other},
		{Title: "Sample Movie (2001)", Version: "Main Theme", Slug: "Sample_Movie_2001", Audio: pick},
	}
	w.fake.tracks = tracks
	if state, err := w.themes.find(ctx, w.movie); state != "choose" || err != nil {
		t.Fatalf("state %q: %v", state, err)
	}
	first := themeIDs(w.row(t, w.movie).Candidates)
	for id, page := range first {
		if id != themeCandidateID("televisiontunes", page) {
			t.Fatalf("id %q is not its page's id", id)
		}
	}
	// The second look really asks again, with the answers in the other order.
	w.themes.Finder.fetch.mu.Lock()
	w.themes.Finder.fetch.cache = nil
	w.themes.Finder.fetch.mu.Unlock()
	w.fake.tracks = []themeTrack{tracks[1], tracks[0]}
	searches := func() int {
		n := 0
		for _, p := range w.fake.asked() {
			if strings.HasPrefix(p, "/search?") {
				n++
			}
		}
		return n
	}
	asked := searches()
	if state, err := w.themes.find(ctx, w.movie); state != "choose" || err != nil {
		t.Fatalf("again: state %q: %v", state, err)
	}
	if searches() != asked+1 {
		t.Fatalf("the second look was not asked again: %v", w.fake.asked())
	}
	if again := themeIDs(w.row(t, w.movie).Candidates); !reflect.DeepEqual(again, first) {
		t.Fatalf("ids moved between looks:\n%v\n%v", first, again)
	}
	var id string
	for _, c := range w.row(t, w.movie).Candidates {
		if c.Year == 2001 {
			id = c.ID
		}
	}

	m := http.NewServeMux()
	(&ThemeSongHandlers{Themes: w.themes}).Routes(m)
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	base := fmt.Sprintf("%s/api/v1/titles/%d/theme-song", srv.URL, w.movie)
	resp, err := http.Get(base)
	if err != nil {
		t.Fatal(err)
	}
	var view struct {
		State      string `json:"state"`
		Candidates []struct {
			ID       string `json:"id"`
			Download string `json:"download"`
		} `json:"candidates"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&view)
	resp.Body.Close()
	if view.State != "choose" || len(view.Candidates) != 2 {
		t.Fatalf("view %+v", view)
	}
	for _, c := range view.Candidates {
		if c.Download != "" || first[c.ID] == "" {
			t.Fatalf("candidate sent as %+v", c)
		}
	}
	resp, err = http.Get(base + "/candidates/" + id + "/preview")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "audio/mpeg" || !bytes.Equal(got, pick) {
		t.Fatalf("preview: %d %s, %d bytes, the chosen audio: %v", resp.StatusCode, resp.Header.Get("Content-Type"), len(got), bytes.Equal(got, pick))
	}
	if resp, err = http.Get(base + "/candidates/c1/preview"); err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("an old positional id: %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()
	noTheme(t, w.movieDir)

	resp, err = http.Post(base+"/choose", "application/json", strings.NewReader(`{"candidate":"`+id+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("choose: %d", resp.StatusCode)
	}
	waitThemeJobs(t, w.s)
	if !bytes.Equal(readTheme(t, w.movieDir), pick) {
		t.Fatal("not the chosen audio")
	}
}

// A redirect waits its turn like any request, and is not followed once
// theme songs were turned off after the first request.
func TestThemeRedirectsArePacedAndStop(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	w.setKinds(t, true, false)
	w.fake.tracks = []themeTrack{{Title: "Sample Movie", Version: "Main Theme", Slug: "Sample_Movie", Audio: fakeMP3(6, false, 1)}}
	c := ThemeCandidate{ID: "x", Provider: "televisiontunes", Title: "Sample Movie", Track: "Main Theme", Page: w.fake.tunes.URL + "/Sample_Movie.html"}
	c.ID = themeCandidateID(c.Provider, c.Page)
	w.themes.Finder.fetch.Gap = 150 * time.Millisecond
	if err := writeThemeRow(ctx, w.s, w.movie, themeRow{State: "choose", Candidates: []ThemeCandidate{c}}); err != nil {
		t.Fatal(err)
	}
	if state, err := w.themes.saveChosen(ctx, w.movie, c.ID); state != "saved" || err != nil {
		t.Fatalf("state %q: %v", state, err)
	}
	from, ok1 := w.fake.askedAt("/download.php")
	to, ok2 := w.fake.askedAt("/uploads/audio/")
	if !ok1 || !ok2 {
		t.Fatalf("asked %v", w.fake.asked())
	}
	if gap := to.Sub(from); gap < 140*time.Millisecond {
		t.Fatalf("the redirect came %v after its request", gap)
	}

	_ = os.Remove(filepath.Join(w.movieDir, themeFileName))
	w.themes.Finder.fetch.Gap = 0
	if err := writeThemeRow(ctx, w.s, w.movie, themeRow{State: "choose", Candidates: []ThemeCandidate{c}}); err != nil {
		t.Fatal(err)
	}
	w.fake.onTunes = func(path string) {
		if strings.HasPrefix(path, "/download.php") {
			no := false
			_, _ = SaveThemeSongSettings(ctx, w.s, ThemeSongChange{Movies: &no}, domain.System)
		}
	}
	before := len(w.fake.asked())
	if state, _ := w.themes.saveChosen(ctx, w.movie, c.ID); state != "skipped" {
		t.Fatalf("state %q", state)
	}
	for _, p := range w.fake.asked()[before:] {
		if strings.HasPrefix(p, "/uploads/audio/") {
			t.Fatalf("followed the redirect after the setting went off: %v", w.fake.asked()[before:])
		}
	}
	noTheme(t, w.movieDir)
}

// Find that cannot queue its look puts the row back as it was, so the title
// never shows a look on its way that never comes.
func TestThemeFindPutsTheRowBackWhenNotQueued(t *testing.T) {
	ctx := context.Background()
	w := newThemeWorld(t)
	w.setKinds(t, true, false)
	w.themes.Queue = nil
	if err := w.themes.Find(ctx, w.movie, domain.System); err == nil {
		t.Fatal("queued with no queue")
	}
	if _, found, _ := readThemeRow(ctx, w.s.Read(), w.movie); found {
		t.Fatal("a queued row stayed")
	}
	if err := writeThemeRow(ctx, w.s, w.movie, themeRow{State: "none", Note: "kept"}); err != nil {
		t.Fatal(err)
	}
	if err := w.themes.Find(ctx, w.movie, domain.System); err == nil {
		t.Fatal("queued with no queue")
	}
	if r := w.row(t, w.movie); r.State != "none" || r.Note != "kept" {
		t.Fatalf("row %+v", r)
	}

	// The request ends between marking the row and queueing the look: the
	// queue fails on the ended request, and the row is still put back.
	q := jobs.New(w.s, jobs.Options{Workers: 1, PollInterval: 5 * time.Millisecond})
	w.themes.Queue = q
	cancelled := func() (context.Context, context.CancelFunc) {
		c, cancel := context.WithCancel(ctx)
		w.themes.beforeQueue = func(context.Context) { cancel() }
		return c, cancel
	}
	t.Cleanup(func() { w.themes.beforeQueue = nil })
	c, cancel := cancelled()
	if err := w.themes.Find(c, w.movie, domain.System); err == nil {
		t.Fatal("queued on an ended request")
	}
	cancel()
	if r := w.row(t, w.movie); r.State != "none" || r.Note != "kept" {
		t.Fatalf("existing row after an ended request: %+v", r)
	}
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM theme_songs WHERE title_id = ?`, w.movie)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c, cancel = cancelled()
	if err := w.themes.Find(c, w.movie, domain.System); err == nil {
		t.Fatal("queued on an ended request")
	}
	cancel()
	if _, found, _ := readThemeRow(ctx, w.s.Read(), w.movie); found {
		t.Fatal("a queued row stayed after an ended request")
	}
	if n := themeJobs(t, w.s); n != 0 {
		t.Fatalf("%d jobs queued", n)
	}
}

// Every frame counted must be whole.
func TestThemeFramesMustBeWhole(t *testing.T) {
	b := fakeMP3(3, false, 1)
	if !framesFrom(b, 0, 3) {
		t.Fatal("three whole frames refused")
	}
	if framesFrom(b[:len(b)-1], 0, 3) {
		t.Fatal("a cut last frame taken")
	}
}

func TestIsThemeSongFilePath(t *testing.T) {
	for p, want := range map[string]bool{
		"/api/v1/titles/12/theme-song/file":      true,
		"/api/v1/titles/12/theme-song":           false,
		"/api/v1/titles/x/theme-song/file":       false,
		"/api/v1/titles//theme-song/file":        false,
		"/api/v1/titles/12/theme-song/file/":     false,
		"/api/v1/titles/12/theme-song/file/more": false,
		"/api/v1/titles/1/2/theme-song/file":     false,
		"/api/v1/account/avatar":                 false,
	} {
		if IsThemeSongFilePath(p) != want {
			t.Errorf("%s: want %v", p, want)
		}
	}
}
