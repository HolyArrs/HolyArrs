package mediaservers

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// copiedShowIDs are a Library show's ids, and whether the server's show with
// TMDB id 7 and TVDB id 8 is that show.
var copiedShowIDs = map[string]struct {
	ids  map[string]string
	used bool
}{
	"tvdb copy":   {map[string]string{"tmdb": "7", "tvdb": "7"}, false},
	"tvmaze copy": {map[string]string{"tmdb": "7", "tvmaze": "7"}, false},
	"real id":     {map[string]string{"tmdb": "7", "tvdb": "9"}, true},
	"tvdb match":  {map[string]string{"tmdb": "8", "tvdb": "8"}, true},
}

// What was watched on the server's other show is not the Library show's.
func TestCopiedShowIDWatchHistory(t *testing.T) {
	for name, c := range copiedShowIDs {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			ctx := context.Background()
			show, _ := packShow(t, w)
			setTitleIDs(t, w, show, c.ids)
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/System/Info":
					_, _ = rw.Write([]byte(`{"Id":"srv"}`))
				case "/Users":
					_, _ = rw.Write([]byte(`[{"Id":"u1","Name":"Ana"}]`))
				case "/Items":
					_, _ = rw.Write([]byte(`{"Items":[{"Id":"other","ProviderIds":{"Tmdb":"7","Tvdb":"8"}}]}`))
				case "/Users/u1/Items":
					_, _ = rw.Write([]byte(`{"Items":[{"Type":"Episode","SeriesId":"other","ParentIndexNumber":1,"IndexNumber":1,"UserData":{"PlayCount":1}}]}`))
				default:
					rw.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(srv.Close)
			if _, err := Add(ctx, w.s, w.v, Input{Name: "Home", Kind: "jellyfin", URL: srv.URL, Token: tok}, domain.System); err != nil {
				t.Fatal(err)
			}
			watchOn(t, w, true)
			if err := (&Linker{Store: w.s, Vault: w.v}).ReadWatchHistory(ctx); err != nil {
				t.Fatal(err)
			}
			if got := watchRows(t, w); (len(got) == 1) != c.used {
				t.Fatalf("watch rows %v, want recorded=%v", got, c.used)
			}
		})
	}
}

// Nor does that other show get the Library show's labels in Plex.
func TestCopiedShowIDPlexLabels(t *testing.T) {
	for name, c := range copiedShowIDs {
		t.Run(name, func(t *testing.T) {
			w, p, l, _ := labelWorld(t)
			var show int64
			if err := w.s.Read().QueryRowContext(context.Background(), "SELECT id FROM titles WHERE kind = 'show'").Scan(&show); err != nil {
				t.Fatal(err)
			}
			setTitleIDs(t, w, show, c.ids)
			p.show = "tmdb://7"
			if c.ids["tmdb"] == "8" {
				p.show = "tvdb://8"
			}
			labelsOn(t, w, LabelSettings{Enabled: true, Label: "holyarrs"})
			if _, err := l.LabelPlex(context.Background(), false); err != nil {
				t.Fatal(err)
			}
			if got, _ := p.state(); (len(got["7"]) > 0) != c.used {
				t.Fatalf("labels %v, want on the show=%v", got["7"], c.used)
			}
		})
	}
}

// Nor does it go into the Leaving soon collection.
func TestCopiedShowIDLeavingSoonCollection(t *testing.T) {
	for name, c := range copiedShowIDs {
		t.Run(name, func(t *testing.T) {
			p, l, _, show := collWorld(t, "jellyfin")
			setTitleIDs(t, &world{s: l.Store}, show, c.ids)
			p.series = map[string]string{"Tmdb": "7", "Tvdb": "8"}
			leave(t, l, show)
			if got, _ := p.in(); (len(got) == 1) != c.used {
				t.Fatalf("collection holds %v, want the show=%v", got, c.used)
			}
		})
	}
}

// The server holds another show under the number a copied TMDB id has: its
// watched episodes don't count and it is nobody's new favourite. The same
// number as a real id does both.
func TestCopiedShowIDOnServer(t *testing.T) {
	for name, c := range map[string]struct {
		ids  map[string]string
		used bool
	}{
		"tvdb copy":   {map[string]string{"tmdb": "7", "tvdb": "7"}, false},
		"tvmaze copy": {map[string]string{"tmdb": "7", "tvmaze": "7", "tvdb": "8"}, false},
		"real id":     {map[string]string{"tmdb": "7", "tvdb": "8"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			ctx := context.Background()
			show, _ := packShow(t, w)
			setTitleIDs(t, w, show, c.ids)
			marked := false
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/FavoriteItems/other"):
					marked = true
				case r.URL.Path == "/System/Info":
					_, _ = rw.Write([]byte(`{"Id":"srv"}`))
				case r.URL.Path == "/Users":
					_, _ = rw.Write([]byte(`[{"Id":"u1"}]`))
				case r.URL.Path == "/Items":
					_, _ = rw.Write([]byte(`{"Items":[{"Id":"other","ProviderIds":{"Tmdb":"7"}}]}`))
				case r.URL.Path == "/Users/u1/Items":
					_, _ = rw.Write([]byte(`{"Items":[{"Id":"other","ParentIndexNumber":1,"IndexNumber":1,"UserData":{"IsFavorite":false}}]}`))
				default:
					rw.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(srv.Close)
			if _, err := Add(ctx, w.s, w.v, Input{Name: "Home", Kind: "jellyfin", URL: srv.URL, Token: tok}, domain.System); err != nil {
				t.Fatal(err)
			}
			if err := w.s.Write(ctx, func(tx *sql.Tx) error {
				if _, err := tx.Exec(`INSERT INTO users(id, created_at, created_by, updated_at, updated_by, name, role, password_hash) VALUES (7, 't', '{}', 't', '{}', 'Ana', 'member', '')`); err != nil {
					return err
				}
				_, err := tx.Exec("INSERT INTO user_links(user_id, provider, external_id, external_name, created_at) VALUES (7, 'jellyfin', 'u1', 'Ana', '')")
				return err
			}); err != nil {
				t.Fatal(err)
			}
			l := &Linker{Store: w.s, Vault: w.v}
			l.Favs.Wanted = func(context.Context) ([]Favourite, error) {
				return []Favourite{{UserID: 7, AskID: 1, TitleID: show}}, nil
			}
			got := advanced{}
			if err := l.AdvancePacks(ctx, []int64{show}, got.fn); err != nil {
				t.Fatal(err)
			}
			if err := l.FavouritePass(ctx); err != nil {
				t.Fatal(err)
			}
			if (len(got[show]) > 0) != c.used || marked != c.used {
				t.Fatalf("watched %v, favourite %v, want %v", got[show], marked, c.used)
			}
		})
	}
}
