package mediaservers

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

const jellySessions = `[
 {"Id":"idle","UserId":"u1","UserName":"Alex","DeviceName":"Phone"},
 {"Id":"s1","UserId":"u1","UserName":"Alex","DeviceName":"TV",
  "NowPlayingItem":{"Id":"a1","Type":"Movie","Name":"The Matrix","RunTimeTicks":600000000,"ProviderIds":{"Tmdb":"603"},"ImageTags":{"Primary":"x"},
   "MediaStreams":[{"Type":"Video","Index":0,"Codec":"hevc","Height":2160},{"Type":"Audio","Index":1,"Codec":"truehd"},{"Type":"Audio","Index":2,"Codec":"ac3"}]},
  "PlayState":{"PositionTicks":60000000,"IsPaused":false,"PlayMethod":"DirectPlay","AudioStreamIndex":2}},
 {"Id":"s2","UserId":"u2","UserName":"Sam","DeviceName":"Tablet",
  "NowPlayingItem":{"Id":"e1","Type":"Episode","Name":"Good News","SeriesName":"Severance","SeriesId":"c0ffee","SeriesPrimaryImageTag":"y","RunTimeTicks":540000000},
  "PlayState":{"PositionTicks":0,"IsPaused":true,"PlayMethod":"Transcode"},
  "TranscodingInfo":{"IsVideoDirect":false,"IsAudioDirect":true,"VideoCodec":"h264","AudioCodec":"aac","Height":720,"Bitrate":4000000,"HardwareAccelerationType":"nvenc"}}
]`

func TestPlaybackFromJellyfinAndEmby(t *testing.T) {
	for _, kind := range []string{"jellyfin", "emby"} {
		t.Run(kind, func(t *testing.T) {
			w := newWorld(t)
			movie, show := watchTitles(t, w)
			var playing atomic.Bool
			playing.Store(true)
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/Sessions" && playing.Load():
					_, _ = io.WriteString(rw, jellySessions)
				case r.URL.Path == "/Sessions":
					_, _ = io.WriteString(rw, "[]")
				case r.URL.Path == "/Items" && r.URL.Query().Get("Ids") == "c0ffee":
					_, _ = io.WriteString(rw, `{"Items":[{"ProviderIds":{"Tvdb":"100"}}]}`)
				case r.URL.Path == "/Items":
					_, _ = io.WriteString(rw, `{"Items":[{}]}`)
				case r.URL.Path == "/Items/a1/Images/Primary":
					_, _ = io.WriteString(rw, "\xff\xd8\xff\xe0 poster")
				default:
					http.NotFound(rw, r)
				}
			}))
			defer srv.Close()
			on := true
			ctx := t.Context()
			m, err := Add(ctx, w.s, w.v, Input{Name: kind, Kind: kind, URL: srv.URL, Token: tok, MonitorPlayback: &on}, domain.System)
			if err != nil || !m.MonitorPlayback {
				t.Fatalf("monitoring = %t, err %v", m.MonitorPlayback, err)
			}
			l := &Linker{Store: w.s, Vault: w.v}
			if err := l.PollPlayback(ctx); err != nil {
				t.Fatal(err)
			}
			view := readPlaybackForTest(t, w, m, playbackFilter{}, time.Now())
			if len(view.Active) != 2 || view.Stale {
				t.Fatalf("wrong live view: %+v", view)
			}
			var moviePlay int64
			for _, p := range view.Active {
				switch p.Title {
				case "The Matrix":
					moviePlay = p.ID
					if p.TitleID == nil || *p.TitleID != movie || p.Method != "direct_play" || p.PositionMS != 6000 || p.DurationMS != 60000 ||
						p.State != "playing" || p.Person != "Alex" || p.Device != "TV" || p.Details.SourceVideo != "hevc" || p.Details.SourceAudio != "ac3" || p.Details.SourceResolution != "2160p" {
						t.Fatalf("movie: %+v %+v", p, p.Details)
					}
				case "Severance · Good News":
					if p.TitleID == nil || *p.TitleID != show || p.Method != "transcode" || p.State != "paused" ||
						p.Details.OutputHeight != 720 || p.Details.VideoDecision != "transcode" || p.Details.AudioDecision != "copy" || p.Details.BandwidthKbps != 4000 || p.Details.Hardware != "nvenc" {
						t.Fatalf("episode: %+v %+v", p, p.Details)
					}
				default:
					t.Fatalf("unexpected play: %+v", p)
				}
			}

			mux := http.NewServeMux()
			(&Handlers{Store: w.s, Vault: w.v, Linker: l}).Routes(mux)
			owner := webserver.ContextWith(ctx, webserver.Caller{Role: webserver.RoleOwner, Via: "session"})
			res := httptest.NewRecorder()
			mux.ServeHTTP(res, httptest.NewRequestWithContext(owner, "GET", fmt.Sprintf("/api/v1/media-servers/%d/playback/%d/poster", m.ID, moviePlay), nil))
			if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "poster") {
				t.Fatalf("poster = %d %s", res.Code, res.Body)
			}

			playing.Store(false)
			if err := l.PollPlayback(ctx); err != nil {
				t.Fatal(err)
			}
			view = readPlaybackForTest(t, w, m, playbackFilter{}, time.Now())
			if len(view.Active) != 0 || view.Plays != 2 {
				t.Fatalf("stopped plays: %+v", view)
			}
		})
	}
}

func TestPlaybackRefusesAnAnswerThatIsNotASessionList(t *testing.T) {
	for _, body := range []string{``, `null`, `{}`, `<MediaContainer size="0"/>`} {
		if plays, err := parseJellyPlayback([]byte(body)); err == nil {
			t.Fatalf("%q was read as %v", body, plays)
		}
	}
}

// Jellyfin describes the first copy of a movie even when another one plays.
func TestPlaybackOfAnotherCopyNamesNoFile(t *testing.T) {
	for source, path := range map[string]string{"a1": "/m/a.mkv", "mediasource_a1": "/m/a.mkv", "": "/m/a.mkv", "b2": "", "mediasource_b2": ""} {
		plays, err := parseJellyPlayback([]byte(`[{"Id":"s","UserId":"u","NowPlayingItem":{"Id":"a1","Type":"Movie","Name":"A","Path":"/m/a.mkv",
			"MediaStreams":[{"Type":"Video","Codec":"hevc","Height":2160}]},"PlayState":{"MediaSourceId":"` + source + `"}}]`))
		got := plays[playbackKey{Session: "s", Account: "u", Item: "a1"}]
		if err != nil || got.file != path || (got.details.SourceVideo == "") != (path == "") {
			t.Fatalf("source %q: file %q, details %+v, err %v", source, got.file, got.details, err)
		}
	}
}
