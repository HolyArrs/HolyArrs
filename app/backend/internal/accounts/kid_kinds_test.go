package accounts

import (
	"context"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// Someone who may ask for movies only still may only do that once a media
// server says they are a Kid.
func TestImportedKidKeepsTheKindTheyMayAskFor(t *testing.T) {
	p := newFakePlex(t)
	p.restricted.Store(true)
	f := gated(t, Options{PlexURL: p.srv.URL})
	own := ownerOf(t, f)
	bea := imported(t, f, "Bea", webserver.RoleMember, ProviderPlex, "4242", "kidplex", webserver.PermAskMovies, webserver.PermAutoApprove)
	own.do(t, f, "PUT", "/api/v1/auth/settings", `{"plex":{"on":true,"server_id":"machine-1","join":"nobody"}}`)
	if _, code, out := plexSignIn(t, f, p); code != 200 {
		t.Fatalf("plex sign-in: %d %s", code, out)
	}
	if state, _, perms, rating := stateOf(t, f, bea); state != "active" || rating != "PG" || perms != `["ask_movies"]` {
		t.Fatalf("after: %s %s %q", state, perms, rating)
	}
}

// The New people list decides which kinds a new Kid may ask for, on every way in.
func TestNewKidsStartWithTheKindsOfTheList(t *testing.T) {
	f := gated(t, Options{})
	own := ownerOf(t, f)
	for name, c := range map[string]struct{ list, want string }{
		"one":  {`["ask_movies","auto_approve"]`, `["ask_movies"]`},
		"all":  {`["ask","auto_approve"]`, `["ask"]`},
		"none": {`["ask_four_k"]`, `["ask"]`},
	} {
		startWith(t, f, own, c.list)
		id, _, err := f.a.linkedUser(context.Background(), ProviderJellyfin, name, name, true, true, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := permsOf(t, f, id); got != c.want {
			t.Errorf("list %s, first sign-in: %s, want %s", c.list, got, c.want)
		}
	}
	startWith(t, f, own, `["ask_shows"]`)
	join(t, f, invite(t, f, own, `{"max_rating":"PG"}`), "kiddo")
	if got := permsOf(t, f, userID(t, f, "kiddo")); got != `["ask_shows"]` {
		t.Errorf("invited: %s", got)
	}
}

// Someone hands on what they hold: one kind of a list that says every kind.
func TestHeldByKeepsTheKindsHeld(t *testing.T) {
	list := []webserver.Perm{webserver.PermAsk, webserver.PermAutoApprove}
	for _, c := range []struct {
		holds []webserver.Perm
		want  string
	}{
		{[]webserver.Perm{webserver.PermAsk}, `["ask"]`},
		{[]webserver.Perm{webserver.PermAskShows, webserver.PermAutoApprove}, `["ask_shows","auto_approve"]`},
		{[]webserver.Perm{webserver.PermApprove}, `[]`},
	} {
		if got := permsJSON(heldBy(webserver.Caller{Role: webserver.RoleAdmin, Perms: c.holds}, list)); got != c.want {
			t.Errorf("%v: %s, want %s", c.holds, got, c.want)
		}
	}
}
