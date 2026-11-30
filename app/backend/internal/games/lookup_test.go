package games

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLookupIGDB(t *testing.T) {
	var tokens, calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokens.Add(1)
			if r.FormValue("client_id") != "cid" || r.FormValue("client_secret") != "sec" || r.FormValue("grant_type") != "client_credentials" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":5000000,"token_type":"bearer"}`)
		case "/v4/games":
			calls.Add(1)
			if r.Header.Get("Client-ID") != "cid" || r.Header.Get("Authorization") != "Bearer tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `search "Hades  2";`) && !strings.Contains(string(b), "where id = 113112;") {
				t.Errorf("query %q", b)
			}
			_, _ = io.WriteString(w, `[{"id":113112,"name":"Hades","first_release_date":1600300800,"summary":"Defy the god of the dead.",
				"cover":{"image_id":"co39vc"},"platforms":[{"name":"PC (Microsoft Windows)"},{"name":"Nintendo Switch"},{"name":"iOS"},{"name":"PlayStation 5"}],
				"genres":[{"name":"Role-playing (RPG)"}]}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	l := &Lookup{HTTP: srv.Client(), TokenURL: srv.URL + "/token", IGDB: srv.URL + "/v4"}
	k := Keys{IGDBClientID: "cid", IGDBClientSecret: "sec", RAWGKey: "unused"}
	if k.Which() != "igdb" {
		t.Fatalf("which %q", k.Which())
	}
	got, err := l.Search(context.Background(), k, `Hades "2`)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	g := got[0]
	if g.Source != "igdb" || g.SourceID != "113112" || g.Name != "Hades" || g.Year != 2020 || g.Released != "2020-09-17" ||
		g.CoverURL != igdbCover+"co39vc.jpg" || strings.Join(g.Platforms, ",") != "pc,switch,ps5" || g.Genres[0] != "Role-playing (RPG)" {
		t.Fatalf("%+v", g)
	}
	if _, err := l.Get(context.Background(), k, "igdb", "113112"); err != nil {
		t.Fatal(err)
	}
	if tokens.Load() != 1 || calls.Load() != 2 {
		t.Fatalf("tokens %d calls %d: the token is kept", tokens.Load(), calls.Load())
	}
	if _, err := l.Search(context.Background(), Keys{IGDBClientID: "cid", IGDBClientSecret: "wrong"}, "Hades"); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("wrong secret: %v", err)
	}
}

func TestLookupRAWG(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "rk" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/games":
			if r.URL.Query().Get("search") != "Celeste" {
				t.Errorf("search %q", r.URL.Query().Get("search"))
			}
			_, _ = io.WriteString(w, `{"results":[{"id":3504,"name":"Celeste","released":"2018-01-25","background_image":"https://media.rawg.io/media/games/x.jpg",
				"platforms":[{"platform":{"name":"PC"}},{"platform":{"name":"Xbox One"}},{"platform":{"name":"macOS"}}],"genres":[{"name":"Platformer"}]}]}`)
		case "/api/games/3504":
			_, _ = io.WriteString(w, `{"id":3504,"name":"Celeste","released":"2018-01-25","description_raw":"Help Madeline survive.","platforms":[{"platform":{"name":"Nintendo Switch"}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	l := &Lookup{HTTP: srv.Client(), RAWG: srv.URL + "/api"}
	k := Keys{RAWGKey: "rk"}
	got, err := l.Search(context.Background(), k, "Celeste")
	if err != nil || len(got) != 1 || got[0].Source != "rawg" || got[0].Year != 2018 || strings.Join(got[0].Platforms, ",") != "pc,mac,xboxone" {
		t.Fatalf("%+v %v", got, err)
	}
	one, err := l.Get(context.Background(), k, "rawg", "3504")
	if err != nil || one.Summary != "Help Madeline survive." || strings.Join(one.Platforms, ",") != "switch" {
		t.Fatalf("%+v %v", one, err)
	}
	_, err = l.Search(context.Background(), Keys{RAWGKey: "bad"}, "Celeste")
	if err == nil || strings.Contains(err.Error(), "bad") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("a refused key must say so without the key: %v", err)
	}
	if _, err := l.Search(context.Background(), Keys{}, "Celeste"); err != ErrNoKeys {
		t.Fatalf("no keys: %v", err)
	}
}
