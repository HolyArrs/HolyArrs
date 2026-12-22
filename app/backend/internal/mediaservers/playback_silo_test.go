package mediaservers

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// siloMovieRow and siloEpisodeRow have the shape of Silo's admin sessions list.
const siloMovieRow = `{"session_id":"s1","user_id":"1","username":"alex","profile_id":"p-main","profile_name":"Alex","media_file_id":"44","requested_media_file_id":"44",
 "media_item_id":"movie-tmdb-603","media_title":"The Matrix","media_type":"movie","play_method":"direct","effective_play_method":"direct","video_decision":"direct","audio_decision":"direct",
 "file_duration":60,"position_seconds":6.5,"is_paused":true,"client_name":"Silo Web","client_label":"Living room","stream_location":"local","stream_bitrate_kbps":18000,
 "source_video_codec":"hevc","source_audio_codec":"truehd","source_video_resolution":"2160p","poster_url":"/api/v2/item-posters/movie-tmdb-603?exp=1&sig=old","subtitle":null}`

const siloEpisodeRow = `{"session_id":"s2","user_id":"1","username":"alex","profile_id":"p-sam","profile_name":"Sam","media_file_id":"45","requested_media_file_id":"45",
 "media_item_id":"e-1","media_title":"Good News","series_title":"Severance","media_type":"episode","play_method":"transcode","effective_play_method":"transcode","video_decision":"transcode","audio_decision":"remux",
 "file_duration":3000,"position_seconds":0,"is_paused":false,"client_name":"Silo Android","stream_location":"remote","stream_bitrate_kbps":4000,
 "source_video_codec":"hevc","source_audio_codec":"aac","source_video_resolution":"1080p","target_video_codec":"h264","target_resolution":"720p","transcode_hw_accel":"vaapi",
 "subtitle":{"track_id":"t","delivery":"burn_in"}}`

const siloBookRow = `{"session_id":"s3","user_id":"1","username":"alex","profile_id":"p-main","media_file_id":"9","media_item_id":"book-1","media_title":"A Book","media_type":"audiobook","position_seconds":1}`

// fakeSilo answers what a playback pass asks a Silo for.
type fakeSilo struct {
	mu       sync.Mutex
	rows     []string
	file     string // the path of the playing movie file; "" for a Silo that does not give paths
	profiles int    // the status of the profile list
	calls    map[string]int
}

func (f *fakeSilo) set(fn func()) { f.mu.Lock(); defer f.mu.Unlock(); fn() }

func (f *fakeSilo) called(path string) int { f.mu.Lock(); defer f.mu.Unlock(); return f.calls[path] }

func (f *fakeSilo) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := r.URL.Query()
	call := r.URL.Path
	if id := q.Get("content_ids"); id != "" {
		call += "|" + id
	}
	f.calls[call]++
	page := func(items ...string) {
		_, _ = io.WriteString(rw, `{"items":[`+strings.Join(items, ",")+`],"page":{"has_more":false}}`)
	}
	if r.Header.Get("Authorization") != "Bearer "+tok || r.Method != http.MethodGet {
		rw.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case r.URL.Path == "/api/v2/admin/sessions" && q.Get("cursor") == "" && len(f.rows) > 1:
		// The rows come over two pages.
		_, _ = io.WriteString(rw, `{"items":[`+f.rows[0]+`],"page":{"has_more":true,"next_cursor":"more"}}`)
	case r.URL.Path == "/api/v2/admin/sessions" && q.Get("cursor") == "more":
		page(f.rows[1:]...)
	case r.URL.Path == "/api/v2/admin/sessions":
		page(f.rows...)
	case r.URL.Path == "/api/v2/admin/users/1/profiles" && f.profiles != http.StatusOK:
		rw.WriteHeader(f.profiles)
	case r.URL.Path == "/api/v2/admin/users/1/profiles":
		page(`{"id":"p-main","name":"Alex","is_primary":true}`, `{"id":"p-sam","name":"Sam","is_primary":false}`)
	case r.URL.Path == "/api/v2/libraries":
		page(`{"id":"1","name":"Films","type":"movies","enabled":true}`, `{"id":"2","name":"Films 4K","type":"mixed","enabled":true}`, `{"id":"3","name":"Series","type":"series","enabled":true}`)
	case r.URL.Path == "/api/v2/admin/catalog/capabilities":
		_, _ = fmt.Fprintf(rw, `{"item_file_paths":%t}`, f.file != "")
	case r.URL.Path == "/api/v2/admin/catalog/items" && q.Has("include_file_paths") && f.file == "":
		rw.WriteHeader(http.StatusUnprocessableEntity) // as a Silo that does not know the parameter
	case call == "/api/v2/admin/catalog/items|movie-tmdb-603":
		path := ""
		if q.Get("include_file_paths") == "true" {
			path = `,"file_path":"` + f.file + `"`
		}
		page(`{"content_id":"movie-tmdb-603","type":"movie","tmdb_id":"603","library_ids":["1","2"],"poster_url":"/api/v2/item-posters/movie-tmdb-603?exp=2&sig=new",
			"versions":[{"file_id":"43","library_id":"1"},{"file_id":"44","library_id":"2"` + path + `}]}`)
	case call == "/api/v2/admin/catalog/items|e-1":
		page(`{"content_id":"e-1","type":"episode","tvdb_id":"999","series_id":"series-s1","library_ids":["3"],"versions":[{"file_id":"45","library_id":"3"}]}`)
	case call == "/api/v2/admin/catalog/items|series-s1":
		page(`{"content_id":"series-s1","type":"series","tvdb_id":"100","library_ids":["3"],"versions":[]}`)
	case r.URL.Path == "/api/v2/item-posters/movie-tmdb-603" && q.Get("sig") == "new":
		_, _ = io.WriteString(rw, "\xff\xd8\xff\xe0 poster")
	default:
		rw.WriteHeader(http.StatusNotFound)
	}
}

func monitoredSilo(t *testing.T, w *world, rows ...string) (*fakeSilo, *Linker, domain.MediaServer) {
	t.Helper()
	f := &fakeSilo{rows: rows, profiles: http.StatusOK, calls: map[string]int{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	on := true
	m, err := Add(t.Context(), w.s, w.v, Input{Name: "Silo", Kind: "silo", URL: srv.URL, Token: tok, MonitorPlayback: &on}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if !m.MonitorPlayback {
		t.Fatal("Silo playback cannot be monitored")
	}
	return f, &Linker{Store: w.s, Vault: w.v}, m
}

func pollSilo(t *testing.T, w *world, l *Linker, m domain.MediaServer) playbackPage {
	t.Helper()
	if err := l.PollPlayback(t.Context()); err != nil {
		t.Fatal(err)
	}
	return readPlaybackForTest(t, w, m, playbackFilter{}, time.Now())
}

func TestPlaybackFromSilo(t *testing.T) {
	w := newWorld(t)
	movie, show := watchTitles(t, w)
	f, l, m := monitoredSilo(t, w, siloMovieRow, siloEpisodeRow, siloBookRow)
	pollSilo(t, w, l, m)
	view := pollSilo(t, w, l, m)
	if view.Stale || len(view.Active) != 2 {
		t.Fatalf("wrong live view: %+v", view)
	}
	var moviePlay int64
	for _, p := range view.Active {
		d := p.Details
		switch p.Title {
		case "The Matrix":
			moviePlay = p.ID
			// The account's main profile keeps the account's key and name, as in the watch history.
			if p.TitleID == nil || *p.TitleID != movie || p.Account != "1" || p.Person != "alex" || p.Device != "Living room" || p.Library != "Films 4K" ||
				p.State != "paused" || p.Method != "direct_play" || p.PositionMS != 6500 || p.DurationMS != 60000 {
				t.Fatalf("movie: %+v", p)
			}
			if d.SourceVideo != "hevc" || d.SourceAudio != "truehd" || d.SourceResolution != "2160p" || d.OutputHeight != 0 || d.VideoDecision != "" ||
				d.Connection != "lan" || d.BandwidthKbps != 18000 || !d.NoBuffering {
				t.Fatalf("movie details: %+v", d)
			}
		case "Severance · Good News":
			if p.TitleID == nil || *p.TitleID != show || p.Account != "1:p-sam" || p.Person != "Sam" || p.Device != "Silo Android" || p.Library != "Series" ||
				p.State != "playing" || p.Method != "transcode" {
				t.Fatalf("episode: %+v", p)
			}
			if d.VideoDecision != "transcode" || d.AudioDecision != "copy" || d.SubtitleDecision != "transcode" || d.OutputVideo != "h264" || d.OutputHeight != 720 ||
				d.Hardware != "vaapi" || d.Connection != "wan" {
				t.Fatalf("episode details: %+v", d)
			}
		default:
			t.Fatalf("unexpected play: %+v", p)
		}
	}
	for _, path := range []string{"/api/v2/admin/users/1/profiles", "/api/v2/admin/catalog/items|movie-tmdb-603", "/api/v2/admin/catalog/items|e-1", "/api/v2/admin/catalog/items|series-s1"} {
		if n := f.called(path); n != 1 {
			t.Errorf("%s read %d times over two passes, want once", path, n)
		}
	}

	f.set(func() { f.rows = nil })
	view = pollSilo(t, w, l, m)
	if len(view.Active) != 0 || view.Plays != 2 || view.Viewers != 2 {
		t.Fatalf("stopped plays: %+v", view)
	}

	// Silo's poster links expire, so a play kept in history asks for a fresh one.
	mux := http.NewServeMux()
	(&Handlers{Store: w.s, Vault: w.v, Linker: l}).Routes(mux)
	owner := webserver.ContextWith(t.Context(), webserver.Caller{Role: webserver.RoleOwner, Via: "session"})
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequestWithContext(owner, "GET", fmt.Sprintf("/api/v1/media-servers/%d/playback/%d/poster", m.ID, moviePlay), nil))
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "poster") {
		t.Fatalf("poster = %d %s", res.Code, res.Body)
	}
}

// Silo gives a file's path only when asked, and only a newer Silo knows how.
func TestPlaybackSiloFilePath(t *testing.T) {
	for _, file := range []string{"", "/data/movies/The Matrix/matrix.mkv"} {
		w := newWorld(t)
		watchTitles(t, w)
		f, l, m := monitoredSilo(t, w)
		f.set(func() { f.file, f.rows = file, []string{siloMovieRow} })
		view := pollSilo(t, w, l, m)
		if len(view.Active) != 1 || view.Active[0].SourcePart != file || view.Active[0].TitleID == nil {
			t.Fatalf("file %q: %+v", file, view.Active)
		}
	}
}

// A failed profile list must not count one person's play for another.
func TestPlaybackSiloProfiles(t *testing.T) {
	w := newWorld(t)
	watchTitles(t, w)
	f, l, m := monitoredSilo(t, w, siloEpisodeRow)
	f.set(func() { f.profiles = http.StatusInternalServerError })
	if view := pollSilo(t, w, l, m); !view.Stale || len(view.Active) != 0 {
		t.Fatalf("failed profile list: %+v", view)
	}
	f.set(func() { f.profiles = http.StatusNotFound }) // a Silo without profile lists
	if view := pollSilo(t, w, l, m); view.Stale || len(view.Active) != 1 || view.Active[0].Account != "1" || view.Active[0].Person != "alex" {
		t.Fatalf("no profile list: %+v", view)
	}
}

func TestPlaybackSiloRefusedOrOdd(t *testing.T) {
	w := newWorld(t)
	watchTitles(t, w)
	f, l, m := monitoredSilo(t, w, `{"session_id":"","user_id":"1","media_item_id":"x","media_type":"movie"}`, `{"session_id":"s","user_id":"1","media_type":"movie"}`, siloMovieRow)
	if view := pollSilo(t, w, l, m); view.Stale || len(view.Active) != 1 {
		t.Fatalf("an odd session hid the others: %+v", view)
	}
	f.set(func() { f.rows = []string{`"nonsense"`} })
	if view := pollSilo(t, w, l, m); !view.Stale || len(view.Active) != 1 {
		t.Fatalf("a broken answer ended the play: %+v", view)
	}
}

func TestSiloSessionPosition(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 30, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	length := 100.0
	for name, c := range map[string]struct {
		s    siloSession
		want int64
	}{
		"moves on since Silo saw it":     {siloSession{Position: 10, PositionAt: ago(12 * time.Second), Duration: &length}, 22000},
		"paused":                         {siloSession{Position: 10, PositionAt: ago(12 * time.Second), Duration: &length, Paused: true}, 10000},
		"no time given":                  {siloSession{Position: 10, Duration: &length}, 10000},
		"a player gone quiet":            {siloSession{Position: 10, PositionAt: ago(time.Hour), Duration: &length}, 40000},
		"never past the end":             {siloSession{Position: 95, PositionAt: ago(12 * time.Second), Duration: &length}, 100000},
		"Silo's clock ahead":             {siloSession{Position: 10, PositionAt: ago(-time.Minute), Duration: &length}, 10000},
		"length unknown":                 {siloSession{Position: 10, PositionAt: ago(5 * time.Second)}, 15000},
		"a position below zero is start": {siloSession{Position: -3}, 0},
	} {
		if got := c.s.position(now); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

func TestSiloSessionMethod(t *testing.T) {
	for method, want := range map[string]string{
		"direct": "direct_play", "remux": "direct_stream", "transcode": "transcode",
		"direct_stream": "transcode", // the sound is converted, which counts as a transcode for Plex too
		"":              "unknown", "new": "unknown",
	} {
		if got := (siloSession{Method: method}).method(); got != want {
			t.Errorf("%q = %q, want %q", method, got, want)
		}
	}
}

func TestSiloPosterPath(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/v2/item-posters/movie-tmdb-603?exp=1&sig=a": true,
		"/api/v2/artwork/tmdb/a/w500.jpg?exp=1&sig=a":     true,
		"":                                   false,
		"https://evil.test/api/v2/artwork/a": false,
		"//evil.test/api/v2/artwork/a":       false,
		"/api/v2/admin/users":                false,
		"/api/v2/artwork/../admin/users":     false,
		"/api/v2/artwork/%2e%2e/admin/users": false,
	} {
		if got := siloPosterPath(path); got != want {
			t.Errorf("%q = %t, want %t", path, got, want)
		}
	}
}
