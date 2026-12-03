package metadata

import (
	"context"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// TestTraktKeysUseSignIn: the Trakt tab uses a hand-saved VIP token first
// and the Trakt sign-in's token otherwise; with neither it has no token.
func TestTraktKeysUseSignIn(t *testing.T) {
	cases := []struct {
		name, saved, access, want string
	}{
		{"saved token wins", "saved", "signin", "saved"},
		{"sign-in used", "", "signin", "signin"},
		{"nothing", "", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
			a := traktAuthRig(t, newFakeTrakt(t), &now)
			by := database.Actor{Kind: "user", ID: 1}
			set := func(n, v string) {
				if v == "" {
					return
				}
				if err := a.Secrets.SetSetting(ctx, TraktKeyGroup, n, v, by); err != nil {
					t.Fatal(err)
				}
			}
			set(TraktKeyName, "cid")
			set(traktTokenName, c.saved)
			set(traktAccessName, c.access)
			set(traktExpiresName, now.Add(24*time.Hour).Format(time.RFC3339))
			h := &ReviewHandlers{Secrets: a.Secrets, Trakt: a}
			id, tok := h.traktKeys(ctx)
			if id != "cid" || tok != c.want {
				t.Fatalf("got %q %q, want cid %q", id, tok, c.want)
			}
		})
	}
}
