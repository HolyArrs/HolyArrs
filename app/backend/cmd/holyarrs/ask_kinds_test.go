package main

import (
	"encoding/json"
	"strings"
	"testing"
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
