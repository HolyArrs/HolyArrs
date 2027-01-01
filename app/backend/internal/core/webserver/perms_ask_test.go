package webserver

import (
	"slices"
	"testing"
)

// Asking for every kind covers both parts; a part covers only itself. The
// list of what someone holds never says a part beside the whole.
func TestAskCoversItsParts(t *testing.T) {
	for name, c := range map[string]struct {
		perms []Perm
		holds []Perm
		lacks []Perm
		says  []Perm
	}{
		"every kind":  {[]Perm{PermAsk}, []Perm{PermAsk, PermAskMovies, PermAskShows, NeedAsk}, nil, []Perm{PermAsk}},
		"movies only": {[]Perm{PermAskMovies}, []Perm{PermAskMovies, NeedAsk}, []Perm{PermAsk, PermAskShows}, []Perm{PermAskMovies}},
		"shows only":  {[]Perm{PermAskShows}, []Perm{PermAskShows, NeedAsk}, []Perm{PermAsk, PermAskMovies}, []Perm{PermAskShows}},
		"nothing":     {nil, nil, []Perm{PermAsk, PermAskMovies, PermAskShows, NeedAsk}, []Perm{}},
	} {
		who := Caller{Role: RoleMember, Perms: c.perms}
		for _, p := range c.holds {
			if !who.Has(p) {
				t.Errorf("%s: lacks %s", name, p)
			}
		}
		for _, p := range c.lacks {
			if who.Has(p) {
				t.Errorf("%s: holds %s", name, p)
			}
		}
		if got := who.Effective(); !slices.Equal(got, c.says) {
			t.Errorf("%s: says %v, want %v", name, got, c.says)
		}
	}
}
