package accounts

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func TestBooksHiddenPartsAndSwitchOffPreservation(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	f := gated(t, Options{})
	owner := ownerOf(t, f)

	// Create an invite hiding books and join as a member.
	tok := invite(t, f, owner, `{"role":"member","perms":["ask"],"days":7,"hidden_parts":["books"]}`)
	_ = join(t, f, tok, "nobooks")

	// Verify user has hidden_parts = ["books"] while books switch is on.
	res, body := owner.do(t, f, "GET", "/api/v1/users", "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("list users: %d %s", res.StatusCode, body)
	}
	var usersResp struct {
		Users []UserView `json:"users"`
	}
	jsonOf(t, body, &usersResp)
	var member UserView
	for _, u := range usersResp.Users {
		if u.Name == "nobooks" {
			member = u
		}
	}
	if member.ID == 0 || !slices.Equal(member.HiddenParts, []string{"books"}) {
		t.Fatalf("member hidden_parts with books on = %v, want [books]", member.HiddenParts)
	}

	// Turn books switch off: hidden_parts response hides "books", and editing the
	// user's other hidden_parts preserves stored "books" in the database.
	t.Setenv("HOLYARRS_FLAGS", "")
	_, bodyOff := owner.do(t, f, "GET", "/api/v1/users", "")
	var usersOff struct {
		Users []UserView `json:"users"`
	}
	jsonOf(t, bodyOff, &usersOff)
	for _, u := range usersOff.Users {
		if u.ID == member.ID && len(u.HiddenParts) != 0 {
			t.Fatalf("hidden_parts leaked while books off: %v", u.HiddenParts)
		}
	}

	resEdit, editBody := owner.do(t, f, "PUT", fmt.Sprintf("/api/v1/users/%d", member.ID), `{"hidden_parts":["music"]}`)
	if resEdit.StatusCode != http.StatusOK {
		t.Fatalf("edit user with books off: %d %s", resEdit.StatusCode, editBody)
	}

	// Turn books switch back on: both "music" and preserved "books" are present.
	t.Setenv("HOLYARRS_FLAGS", "books")
	_, bodyBack := owner.do(t, f, "GET", "/api/v1/users", "")
	var usersBack struct {
		Users []UserView `json:"users"`
	}
	jsonOf(t, bodyBack, &usersBack)
	for _, u := range usersBack.Users {
		if u.ID == member.ID && !slices.Equal(u.HiddenParts, []string{"music", "books"}) {
			t.Fatalf("preserved hidden_parts after switch back on = %v, want [music books]", u.HiddenParts)
		}
	}

	// KidMax checks: member with PG rating sees non-adult books, not adult books,
	// unless books is hidden.
	rKid := httptest.NewRequest("GET", "/", nil)
	rKid = rKid.WithContext(webserver.ContextWith(rKid.Context(), webserver.Caller{UserID: 2, Role: webserver.RoleMember, MaxRating: "PG"}))
	vKid := KidMax(rKid)
	if !vKid.Allows("book", "") {
		t.Fatalf("kid should see non-adult books")
	}
	if vKid.Allows("book", metadata.BookAdultRating) {
		t.Fatalf("kid must not see adult books")
	}
	rNoBooks := httptest.NewRequest("GET", "/", nil)
	rNoBooks = rNoBooks.WithContext(webserver.ContextWith(rNoBooks.Context(), webserver.Caller{UserID: 3, Role: webserver.RoleMember, HiddenParts: []string{"books"}}))
	if !KidMax(rNoBooks).NoBooks() || KidMax(rNoBooks).Allows("book", "") {
		t.Fatalf("member with hidden books must not see books")
	}
}
