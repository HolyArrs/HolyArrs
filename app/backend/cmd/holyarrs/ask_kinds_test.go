package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
)

// Someone given one kind of title may ask for it, read their limit and take
// their request back; the other kinds are refused with the reason.
// route: PUT /api/v1/users/{id}
// route: POST /api/v1/asks
// route: GET /api/v1/asks/limit
// route: DELETE /api/v1/asks/{id}
func TestMemberAsksOnlyForTheKindTheyMay(t *testing.T) {
	t.Parallel()
	r := newAskRig(t)
	const movie, show, artist = `{"id":"tmdb:693134"}`, `{"kind":"show","id":"tmdb:100","seasons":[]}`, `{"kind":"artist","id":"mbid:a0000000-0000-0000-0000-000000000001"}`
	give := func(perms string) {
		t.Helper()
		r.owner.call("PUT", "/api/v1/users/"+itoa(r.ana.id), `{"perms":`+perms+`}`, 200)
	}
	refused := func(body, why string) {
		t.Helper()
		if b := r.ana.call("POST", "/api/v1/asks", body, 403); !strings.Contains(string(b), why) {
			t.Fatalf("refused with %s, want %q", b, why)
		}
	}

	give(`["ask_movies"]`)
	r.ana.call("GET", "/api/v1/asks/limit", "", 200)
	refused(show, "This account cannot ask for TV shows.")
	refused(artist, "This account cannot ask for music.")
	a := askOf(t, r.ana.call("POST", "/api/v1/asks", movie, 201))
	r.ana.call("DELETE", "/api/v1/asks/"+itoa(a.ID), "", 204)

	give(`["ask_shows"]`)
	refused(movie, "This account cannot ask for movies.")
	refused(artist, "This account cannot ask for music.")

	// Without any of them the routes themselves are closed.
	give(`["ask_four_k"]`)
	r.ana.call("GET", "/api/v1/asks/limit", "", 403)
	refused(movie, "your account may not do this")

	// The whole beside a part is kept as the whole, and reads back as that.
	give(`["ask_movies","ask"]`)
	var me struct {
		Perms []string `json:"perms"`
	}
	if err := json.Unmarshal(r.ana.call("GET", "/api/v1/auth/me", "", 200), &me); err != nil || strings.Join(me.Perms, ",") != "ask" {
		t.Fatalf("holds %v %v", me.Perms, err)
	}
	r.ana.call("POST", "/api/v1/asks", movie, 201)
}

// An admin who may ask for everything may give a member one part of it.
// route: PUT /api/v1/users/{id}
func TestAdminGivesAPartOfAsking(t *testing.T) {
	t.Parallel()
	r := newAskRig(t)
	r.owner.call("PUT", "/api/v1/users/"+itoa(r.bo.id), `{"role":"admin"}`, 200)
	r.owner.call("PUT", "/api/v1/users/"+itoa(r.bo.id), `{"perms":["ask"]}`, 200)
	r.bo.call("PUT", "/api/v1/users/"+itoa(r.ana.id), `{"perms":["ask_shows"]}`, 200)
	r.owner.call("PUT", "/api/v1/users/"+itoa(r.bo.id), `{"perms":["ask_shows"]}`, 200)
	r.bo.call("PUT", "/api/v1/users/"+itoa(r.ana.id), `{"perms":["ask_movies"]}`, 403)
	r.bo.call("PUT", "/api/v1/users/"+itoa(r.ana.id), `{"perms":["ask"]}`, 403)
}

// A watchlist the owner turned on for everyone shows on only for the kinds a
// person may ask for, as only those are read.
// route: GET /api/v1/my/plex-watchlist
func TestWatchlistForEveryoneShowsTheKindsTheyMayAskFor(t *testing.T) {
	t.Parallel()
	r := newAskRig(t)
	*r.wl = requests.Watchlists{Asks: r.asks, Token: func(context.Context, int64) (string, error) { return "tok", nil }}
	if err := r.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO user_links (user_id, provider, external_id, external_name, created_at) VALUES (?, 'plex', '9001', 'anaplex', '2026-10-01T00:00:00Z')", r.ana.id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r.owner.call("PUT", "/api/v1/settings/asks", `{"movies_per_week":10,"shows_per_week":10,"music_per_week":10,"search_on_approve":true,"plex_watchlists":true,"plex_watchlists_everyone":true}`, 200)
	for perms, want := range map[string][2]bool{`["ask"]`: {true, true}, `["ask_movies"]`: {true, false}, `["ask_shows"]`: {false, true}} {
		r.owner.call("PUT", "/api/v1/users/"+itoa(r.ana.id), `{"perms":`+perms+`}`, 200)
		var v struct{ Everyone, Movies, Shows bool }
		if err := json.Unmarshal(r.ana.call("GET", "/api/v1/my/plex-watchlist", "", 200), &v); err != nil || !v.Everyone || [2]bool{v.Movies, v.Shows} != want {
			t.Errorf("%s: %+v %v, want %v", perms, v, err, want)
		}
	}
}
