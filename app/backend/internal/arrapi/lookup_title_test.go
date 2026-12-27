package arrapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A lookup by title answers each show with its TVDB id and seasons, in one
// request per result, and the same search asks no details again. Shows
// without a TVDB id come last.
func TestLookupByTitleCarriesTVDBIDAndSeasons(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/3/search/tv":
			_, _ = w.Write([]byte(`{"results":[{"id":2,"name":"Broken Details"},{"id":3,"name":"No TVDB"},
				{"id":1396,"name":"Breaking Bad","first_air_date":"2008-01-20"}]}`))
		case "/3/tv/1396":
			_, _ = w.Write([]byte(`{"id":1396,"name":"Breaking Bad","status":"Ended","external_ids":{"tvdb_id":81189,"imdb_id":"tt0903747"},
				"seasons":[{"season_number":0},{"season_number":1},{"season_number":2}]}`))
		case "/3/tv/3":
			_, _ = w.Write([]byte(`{"id":3,"name":"No TVDB","seasons":[{"season_number":1}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	rig := newHookRig(t)
	tmdb := &metadata.TMDB{BaseURL: srv.URL + "/3", Access: func(context.Context) (string, error) { return "k", nil }, Gap: time.Millisecond}
	app := Sonarr(Deps{Store: rig.st, Secrets: rig.vault, Library: &library.Service{Store: rig.st, Shows: metadata.ShowSources{"tmdb": tmdb}}})
	type answer struct {
		Title   string `json:"title"`
		TvdbID  int64  `json:"tvdbId"`
		Ended   bool   `json:"ended"`
		Seasons []struct {
			SeasonNumber int  `json:"seasonNumber"`
			Monitored    bool `json:"monitored"`
		} `json:"seasons"`
	}
	for pass := 1; pass <= 2; pass++ {
		rec := serveGET(app, "/sonarr/api/v3/series/lookup?term=Breaking%20Bad")
		var got []answer
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got) != 3 {
			t.Fatalf("pass %d: %d %v %s", pass, rec.Code, err, rec.Body)
		}
		bb := got[0]
		if bb.Title != "Breaking Bad" || bb.TvdbID != 81189 || !bb.Ended || len(bb.Seasons) != 3 || bb.Seasons[0].Monitored || !bb.Seasons[1].Monitored {
			t.Fatalf("pass %d: %s", pass, rec.Body)
		}
		if got[1].Title != "Broken Details" || got[1].TvdbID != 0 || len(got[1].Seasons) != 0 {
			t.Fatalf("pass %d: a result without details must stay: %s", pass, rec.Body)
		}
		if got[2].TvdbID != 0 || len(got[2].Seasons) != 1 {
			t.Fatalf("pass %d: %s", pass, rec.Body)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if asked["/3/tv/1396"] != 1 || asked["/3/tv/3"] != 1 {
		t.Fatalf("details must be asked once: %v", asked)
	}
	for p := range asked {
		if strings.Contains(p, "/season/") {
			t.Fatalf("a lookup must not read episodes: %v", asked)
		}
	}
}

// A source with no one-request summary gives its seasons through the show's
// episodes (TheTVDB and TVmaze).
func TestLookupByTitleTakesSeasonsFromEpisodes(t *testing.T) {
	rig := newHookRig(t)
	rig.exec(`INSERT OR REPLACE INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by)
		VALUES ('what_to_pick', 'show_details_source', 'tvdb', ?, '{}', ?, '{}')`, pinStamp, pinStamp)
	app := Sonarr(Deps{Store: rig.st, Secrets: rig.vault, Library: &library.Service{Store: rig.st, Shows: metadata.ShowSources{"tvdb": episodesOnly{}}}})
	rec := serveGET(app, "/sonarr/api/v3/series/lookup?term=dark")
	if !strings.Contains(rec.Body.String(), `"seasons":[{"seasonNumber":1,"monitored":true},{"seasonNumber":2,"monitored":true}]`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

type episodesOnly struct{}

func (episodesOnly) SearchShows(context.Context, string) ([]metadata.Show, error) {
	return []metadata.Show{{Source: "tvdb", Name: "Dark", IDs: map[string]string{"tvdb": "334824"}}}, nil
}

func (episodesOnly) Show(context.Context, string) (metadata.Show, error) {
	return metadata.Show{Source: "tvdb", Name: "Dark", IDs: map[string]string{"tvdb": "334824"},
		Episodes: []metadata.Episode{{Season: 1, Number: 1}, {Season: 1, Number: 2}, {Season: 2, Number: 1}}}, nil
}

// A kept answer is read without waiting for a turn, so slow reads of other
// results cannot empty it.
func TestLookupKeptAnswerDoesNotWaitForATurn(t *testing.T) {
	rig := newHookRig(t)
	h := &handler{Deps: Deps{Store: rig.st}}
	metadata.KeepOnDisk(context.Background(), rig.st, "arrseries|tmdb:1396", metadata.Show{Name: "Breaking Bad"})
	noTurns := make(chan struct{})
	if sh, ok := h.showDetails(context.Background(), noTurns, "tmdb", "tmdb:1396"); !ok || sh.Name != "Breaking Bad" {
		t.Fatal(sh, ok)
	}
}
