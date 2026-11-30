package sources

import (
	"slices"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestGameSearchIsATextSearch(t *testing.T) {
	v, ids, err := searchValues(Query{Title: "Baldur's Gate 3", Game: true, IMDb: "tt1", TMDb: 5}, Caps{Search: true, MovieSearch: true, Params: map[string][]string{"movie": {"q", "imdbid"}}}, true)
	if err != nil || ids || v.Get("t") != "search" || v.Get("q") != "Baldurs Gate 3" || v.Get("imdbid") != "" {
		t.Fatalf("%v %v %v", v, ids, err)
	}
	if _, _, err := searchValues(Query{Title: "Hades", Game: true}, Caps{MovieSearch: true}, true); err == nil {
		t.Fatal("a Source with only a movie search was asked for a game")
	}
}

func TestGameSources(t *testing.T) {
	on := domain.SourceUse{AutoSearch: true, HandSearch: true}
	for _, c := range []struct {
		src  domain.Source
		want bool
	}{
		{domain.Source{Format: "torznab", State: "enabled", UseFor: on}, true},
		{domain.Source{Format: "newznab", State: "paused", UseFor: on}, true},
		{domain.Source{Format: "torznab", State: "disabled", UseFor: on}, false},
		{domain.Source{Format: "rss", State: "enabled", UseFor: on}, false},
		{domain.Source{Format: "site", State: "enabled", UseFor: on}, false},
		{domain.Source{Format: "torznab", State: "enabled", URL: "plugin://x", UseFor: on}, false},
		{domain.Source{Format: "torznab", State: "enabled", UseFor: domain.SourceUse{HandSearch: true}}, false},
	} {
		if got := gameSource(c.src, false); got != c.want {
			t.Errorf("%+v: %v", c.src, got)
		}
	}
	if !gameSource(domain.Source{Format: "torznab", State: "enabled", UseFor: domain.SourceUse{HandSearch: true}}, true) {
		t.Error("a hand search left out a Source used by hand")
	}
	own := domain.Source{Categories: map[string][]int{"game": {100010}}}
	if got := gameCategories(own, []int{4000}); !slices.Equal(got, []int{100010}) {
		t.Errorf("own categories %v", got)
	}
	if got := gameCategories(domain.Source{}, []int{4000}); !slices.Equal(got, []int{4000}) {
		t.Errorf("asked categories %v", got)
	}
}
