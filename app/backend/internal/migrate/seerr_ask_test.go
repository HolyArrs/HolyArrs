package migrate

import (
	"slices"
	"testing"
)

// Someone who may ask for movies and for shows may ask for everything here.
// One half alone stays that half, and is not listed as left behind.
func TestSeerrSplitAskPermission(t *testing.T) {
	for _, c := range []struct {
		name string
		has  []string
		want []string
	}{
		{"both halves", []string{"REQUEST_MOVIE", "REQUEST_TV"}, []string{"ask"}},
		{"whole", []string{"REQUEST"}, []string{"ask"}},
		{"whole and a half", []string{"REQUEST", "REQUEST_MOVIE"}, []string{"ask"}},
		{"movies only", []string{"REQUEST_MOVIE"}, []string{"ask_movies"}},
		{"shows only", []string{"REQUEST_TV"}, []string{"ask_shows"}},
		{"shows only, approved without waiting", []string{"REQUEST_TV", "AUTO_APPROVE_TV"}, []string{"ask_shows", "auto_approve_shows"}},
		{"admin who comes over as a member", []string{"ADMIN"}, []string{"ask"}},
		{"admin with one half", []string{"ADMIN", "REQUEST_MOVIE"}, []string{"ask"}},
		{"none", nil, []string{}},
	} {
		p := BuildPlan([]Input{{ID: 1, Snap: &Snapshot{Kind: Seerr, Users: []User{{SourceID: 5, Name: "Bo", Permissions: c.has}}}}}, Choices{})
		if got := item(t, p, GroupPeople, "person:seerr:5").Person.Perms; !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if n, ok := notMoved(p, "seerr users[0].permissions"); ok {
			t.Errorf("%s: listed %+v", c.name, n)
		}
	}
	p := BuildPlan([]Input{{ID: 1, Snap: &Snapshot{Kind: Seerr, Users: []User{{SourceID: 1, Name: "Al", Owner: true}}}}}, Choices{})
	if al := item(t, p, GroupPeople, "person:seerr:1").Person; al.Role != "member" || !slices.Contains(al.Perms, "ask") {
		t.Errorf("the old owner without This is me: %+v", al)
	}
}
