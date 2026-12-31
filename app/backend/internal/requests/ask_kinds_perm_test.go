package requests

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// Someone who may ask for one kind is refused the other kinds, on every way
// of asking for them, and still gets their own.
func TestAskingIsRefusedForAKindWithoutPermission(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	movies, shows := r.ana, r.bo
	movies.NoShows, movies.NoMusic = true, true
	shows.NoMovies, shows.NoMusic = true, true

	if _, err := r.svc.AskShow(ctx, movies, "tmdb:100", nil); !errors.Is(err, ErrAboveLimit) || err.Error() != "This account cannot ask for TV shows." {
		t.Fatalf("a show with movies only: %v", err)
	}
	if _, err := r.svc.Ask(ctx, shows, "693134"); !errors.Is(err, ErrAboveLimit) || err.Error() != "This account cannot ask for movies." {
		t.Fatalf("a movie with shows only: %v", err)
	}
	for name, p := range map[string]Person{"movies only": movies, "shows only": shows} {
		if err := kindRefused(p, "artist"); err == nil || err.Error() != "This account cannot ask for music." {
			t.Fatalf("music with %s: %v", name, err)
		}
	}
	if _, err := r.svc.Ask(ctx, movies, "693134"); err != nil {
		t.Fatalf("a movie with movies only: %v", err)
	}
	if _, err := r.svc.AskShow(ctx, shows, "tmdb:100", nil); err != nil {
		t.Fatalf("a show with shows only: %v", err)
	}
}

// Both ways of reading a person agree on the kinds their permissions cover.
func TestPersonReadsTheKindsTheyMayAskFor(t *testing.T) {
	for perms, want := range map[string][3]bool{
		`["ask"]`:                    {true, true, true},
		`["ask_movies"]`:             {true, false, false},
		`["ask_shows"]`:              {false, true, false},
		`["ask_movies","ask_shows"]`: {true, true, false},
		`["ask","ask_movies"]`:       {true, true, true},
	} {
		p := personOf(2, "ana", "member", perms, "")
		if p == nil {
			t.Fatalf("%s: may not ask at all", perms)
		}
		if got := [3]bool{p.mayAsk("movie"), p.mayAsk("show"), p.mayAsk("artist")}; got != want {
			t.Errorf("%s from the store: %v, want %v", perms, got, want)
		}
	}
	if p := personOf(2, "ana", "member", `["ask_four_k"]`, ""); p != nil {
		t.Errorf("4K alone lets nobody ask: %+v", p)
	}
	for perm, want := range map[webserver.Perm][3]bool{
		webserver.PermAsk:       {true, true, true},
		webserver.PermAskMovies: {true, false, false},
		webserver.PermAskShows:  {false, true, false},
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req = req.WithContext(webserver.ContextWith(req.Context(), webserver.Caller{UserID: 2, Role: webserver.RoleMember, Perms: []webserver.Perm{perm}}))
		p := PersonOf(req, nil, nil)
		if got := [3]bool{p.mayAsk("movie"), p.mayAsk("show"), p.mayAsk("artist")}; got != want {
			t.Errorf("%s signed in: %v, want %v", perm, got, want)
		}
	}
}

// A watchlist title of a kind its person may not ask for is left unread, so
// it is asked for once they may.
func TestWatchlistLeavesAKindWithoutPermission(t *testing.T) {
	r, f, w := watchRig(t)
	ctx := context.Background()
	give := func(perms string) {
		t.Helper()
		if err := r.st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE users SET perms = ? WHERE id = ?", perms, r.ana.UserID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveWatchlistSwitches(ctx, r.st, r.ana.UserID, WatchlistSwitches{Movies: true, Shows: true}); err != nil {
		t.Fatal(err)
	}
	f.set("tok-ana", plexMovie("k-m", "Quiet Orchard", 2022, "tmdb://900003"))
	give(`["ask_shows"]`)
	if _, err := w.Pass(ctx, r.ana.UserID); err != nil {
		t.Fatal(err)
	}
	if got := itemStates(t, r, r.ana.UserID); len(got) != 0 {
		t.Fatalf("a movie was acted on with shows only: %v", got)
	}
	give(`["ask_movies"]`)
	if _, err := w.Pass(ctx, r.ana.UserID); err != nil {
		t.Fatal(err)
	}
	if got := itemStates(t, r, r.ana.UserID); len(got) != 1 || got["k-m"] != WatchAsked {
		t.Fatalf("the movie with movies only: %v", got)
	}
}

// A list that makes Requests needs the person who saved it to hold its kind.
func TestListAskerNeedsTheKindOfTheList(t *testing.T) {
	r := showRig(t)
	ctx := context.Background()
	if err := r.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE users SET perms = '["ask_movies"]' WHERE id = ?`, r.ana.UserID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s := &OutsideLists{Store: r.st}
	by := domain.Actor{Kind: "user", ID: r.ana.UserID}
	if p, err := s.asker(ctx, domain.OutsideList{TitleKind: "movie", UpdatedBy: by}); err != nil || p.UserID != r.ana.UserID {
		t.Fatalf("a movie list: %+v %v", p, err)
	}
	if _, err := s.asker(ctx, domain.OutsideList{TitleKind: "show", UpdatedBy: by}); !errors.Is(err, errNoAsker) {
		t.Fatalf("a show list: %v", err)
	}
}
