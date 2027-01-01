package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// Categories a person adds are asked for after the site's own, in searches and
// in the one feed read that serves every kind.
func TestMoreCategoriesAreAskedFor(t *testing.T) {
	src := domain.Source{
		Kinds:      []string{"movie", "tv"},
		Categories: map[string][]int{"movie": {2000, 2040}, "tv": {5000, 5070}},
		Limits:     domain.SourceLimits{MoreCategories: &domain.SourceMoreCategories{Movie: []int{5070, 100012, 2040}}},
	}
	if got := movieCategories(src); !slices.Equal(got, []int{2000, 2040, 5070, 100012}) {
		t.Fatalf("movies %v", got)
	}
	if got := tvCategories(src); !slices.Equal(got, []int{5000, 5070}) {
		t.Fatalf("shows %v", got)
	}
	if got := feedCategories(src, true, true); !slices.Equal(got, []int{2000, 2040, 5070, 100012, 5000}) {
		t.Fatalf("feed %v", got)
	}
	if got := feedCategories(src, false, false); !slices.Equal(got, []int{2000, 2040, 5070, 100012}) {
		t.Fatalf("feed without shows %v", got)
	}
	// A site with no list of its own gets the standard ones first, and those stay as they were.
	src.Categories = nil
	if got := movieCategories(src); !slices.Equal(got, append(slices.Clone(DefaultCategories["movie"]), 5070, 100012, 2040)) {
		t.Fatalf("standard %v", got)
	}
}

func TestSetMoreCategories(t *testing.T) {
	stored := &domain.SourceMoreCategories{Movie: []int{5070}}
	many := make([]int, 51)
	for i := range many {
		many[i] = i + 1
	}
	movie := func(c ...int) *domain.SourceMoreCategories { return &domain.SourceMoreCategories{Movie: c} }
	cases := []struct {
		name   string
		format string
		in     *domain.SourceMoreCategories
		want   *domain.SourceMoreCategories
		err    error
	}{
		{"left out keeps them", "torznab", nil, stored, nil},
		{"empty clears them", "torznab", movie(), nil, nil},
		{"each number once", "newznab", &domain.SourceMoreCategories{Movie: []int{}, TV: []int{2000, 2000}}, &domain.SourceMoreCategories{TV: []int{2000}}, nil},
		{"a site's own number", "torznab", movie(100012), movie(100012), nil},
		{"zero", "torznab", movie(0), nil, ErrMoreCategories},
		{"too high", "torznab", movie(1000000), nil, ErrMoreCategories},
		{"too many", "torznab", &domain.SourceMoreCategories{TV: many}, nil, ErrMoreCategories},
		{"a feed has none", "rss", movie(5070), nil, nil},
	}
	for _, c := range cases {
		l := domain.SourceLimits{MoreCategories: c.in}
		err := setMoreCategories(&l, &domain.Source{Format: c.format, Limits: domain.SourceLimits{MoreCategories: stored}})
		if !errors.Is(err, c.err) {
			t.Errorf("%s: err %v", c.name, err)
		} else if err == nil && !reflect.DeepEqual(l.MoreCategories, c.want) {
			t.Errorf("%s: %+v", c.name, l.MoreCategories)
		}
	}
}

// Jackett's sync rewrites the site's own list and leaves the added ones.
func TestJackettCheckKeepsMoreCategories(t *testing.T) {
	ctx := context.Background()
	s, v := openStore(t)
	f := newFakeJackett(t, "alpha")
	svc := &BridgeService{Store: s, Vault: v}
	b, err := svc.Add(ctx, BridgeKindJackett, f.srv.URL, jackettKey, "", domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CheckJackett(ctx, b, domain.System); err != nil {
		t.Fatal(err)
	}
	srcs, _ := svc.sourcesOf(ctx, b)
	// The list here is out of date, so the next sync has something to write.
	in := Input{Name: srcs[0].Name, Categories: map[string][]int{"movie": {2000}}, Limits: &domain.SourceLimits{MoreCategories: &domain.SourceMoreCategories{Movie: []int{5070}}}}
	if _, err := Change(ctx, s, v, srcs[0].ID, in, domain.System); err != nil {
		t.Fatal(err)
	}
	b, _ = svc.Get(ctx, b.ID)
	if _, err := svc.CheckJackett(ctx, b, domain.System); err != nil {
		t.Fatal(err)
	}
	srcs, _ = svc.sourcesOf(ctx, b)
	if got := movieCategories(srcs[0]); !slices.Equal(got, []int{2000, 2040, 5070}) {
		t.Fatalf("after the sync %v", got)
	}
}

// The check on an Indexer asks what a search would.
func TestCheckAsksForMoreCategories(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			_, _ = w.Write([]byte(`<caps><searching><search available="yes"/></searching><categories><category id="2000"/></categories></caps>`))
			return
		}
		got = r.URL.Query().Get("cat")
		_, _ = w.Write([]byte(`<rss><channel></channel></rss>`))
	}))
	defer srv.Close()
	ctx := context.Background()
	s, v := openStore(t)
	yes := true
	src, err := Add(ctx, s, v, Input{Name: "Lab", Format: "torznab", URL: srv.URL, AllowLocal: &yes, Categories: map[string][]int{"movie": {2000}},
		Limits: &domain.SourceLimits{MoreCategories: &domain.SourceMoreCategories{Movie: []int{5070}}}}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var c SourceCheck
	checkOne(ctx, &Handlers{Store: s}, v, src, "Copper Valley", "movie", &c)
	if !c.Answered || got != "2000,5070" {
		t.Fatalf("cat %q, check %+v", got, c)
	}
}
