package mediaservers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

func TestImportTautulliHistory(t *testing.T) {
	w := newWorld(t)
	movie, _ := watchTitles(t, w)
	var down atomic.Bool
	plex := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if down.Load() && r.URL.Path != "/accounts" {
			http.Error(rw, "busy", http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/accounts":
			fmt.Fprint(rw, `<MediaContainer><Account id="1" name="Alex"/></MediaContainer>`)
		case "/library/metadata/18":
			fmt.Fprint(rw, `<MediaContainer librarySectionTitle="Films"><Video><Guid id="tmdb://603"/></Video></MediaContainer>`)
		default:
			http.NotFound(rw, r) // an item that has left Plex
		}
	}))
	defer plex.Close()
	tautulli := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/tautulli/api/v2" || q.Get("apikey") != "k" || q.Get("cmd") != "get_history" || q.Get("grouping") != "0" {
			fmt.Fprint(rw, `{"response":{"result":"error","message":"Invalid apikey"}}`)
			return
		}
		fmt.Fprint(rw, `{"response":{"result":"success","data":{"recordsFiltered":4,"data":[
			{"row_id":1,"date":1700000000,"stopped":1700003600,"play_duration":3000,"user_id":999,"user":"alex","friendly_name":"Al","player":"TV",
			 "media_type":"movie","rating_key":18,"grandparent_rating_key":"","title":"The Matrix","transcode_decision":"direct play","live":0},
			{"row_id":2,"started":1700100000,"stopped":1700101800,"duration":1500,"user_id":42,"user":"sam","friendly_name":"Sam",
			 "media_type":"episode","rating_key":"19","grandparent_rating_key":20,"title":"The Signal","grandparent_title":"Deep Space","transcode_decision":"transcode"},
			{"row_id":3,"date":1700200000,"stopped":1700200100,"user_id":42,"media_type":"track","rating_key":5,"title":"A song"},
			{"row_id":null,"date":1700300000,"stopped":0,"user_id":42,"media_type":"movie","rating_key":18,"title":"Still playing"}
		]}}}`)
	}))
	defer tautulli.Close()
	ctx := t.Context()
	m, err := Add(ctx, w.s, w.v, Input{Name: "Plex", Kind: "plex", URL: plex.URL, Token: tok}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	l := &Linker{Store: w.s, Vault: w.v}
	if _, err := l.importTautulli(ctx, m, tautulli.URL+"/tautulli/", "wrong", 0); err != errTautulli {
		t.Fatalf("a refused key: %v", err)
	}
	down.Store(true)
	if _, err := l.importTautulli(ctx, m, tautulli.URL+"/tautulli/", "k", 0); err == nil {
		t.Fatal("a silent Plex saved unlinked plays")
	}
	down.Store(false)
	outbound.Reset()
	out, err := l.importTautulli(ctx, m, tautulli.URL+"/tautulli/", "k", 0)
	if err != nil || out != (tautulliResult{Next: 4, Total: 4, Added: 2, Done: true}) {
		t.Fatalf("first import %+v, %v", out, err)
	}
	again, err := l.importTautulli(ctx, m, tautulli.URL+"/tautulli", "k", 0)
	if err != nil || again.Added != 0 {
		t.Fatalf("second import %+v, %v", again, err)
	}
	view := readPlaybackForTest(t, w, m, playbackFilter{}, time.Now())
	if view.Plays != 2 || view.WatchMS != 4_500_000 || view.Viewers != 2 || len(view.History) != 2 {
		t.Fatalf("imported view %+v", view)
	}
	episode, film := view.History[0], view.History[1]
	if film.Account != "1" || film.Person != "Alex" || film.Library != "Films" || film.Method != "direct_play" || film.TitleID == nil || *film.TitleID != movie {
		t.Fatalf("imported movie %+v", film)
	}
	if episode.Title != "Deep Space · The Signal" || episode.Account != "42" || episode.TitleID != nil {
		t.Fatalf("imported episode %+v", episode)
	}
}

func TestImportTautulliKeepsRecordedPlay(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	m, err := Add(ctx, w.s, w.v, Input{Name: "Plex", Kind: "plex", URL: "http://127.0.0.1:32400", Token: tok}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1700000000, 0)
	own := importedPlay{session: "s1", account: "1", item: "18", title: "The Matrix", method: "direct_play", started: at, stopped: at.Add(time.Hour)}
	if n, err := saveImportedPlays(ctx, w.s, m.ID, []importedPlay{own}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	same, later := own, own
	same.session, same.started = tautulliSession+"7", at.Add(time.Minute)
	later.session, later.started, later.stopped = tautulliSession+"8", at.Add(24*time.Hour), at.Add(25*time.Hour)
	if n, err := saveImportedPlays(ctx, w.s, m.ID, []importedPlay{same, later}); err != nil || n != 1 {
		t.Fatalf("added %d, %v", n, err)
	}
}
