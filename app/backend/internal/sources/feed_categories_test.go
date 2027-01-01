package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestCategoriesIn(t *testing.T) {
	t.Parallel()
	const rss = "https://nzb.example/rss"
	for _, tc := range []struct {
		name, base, query string
		want              []int
	}{
		{"t with a list", rss, "t=5040,5045&dl=1&num=100&i=1234&r=abc", []int{5040, 5045}},
		{"cat with a list", rss, "cat=2040%2C2045&apikey=abc", []int{2040, 2045}},
		{"a search address", rss, "t=search&cat=5000&apikey=abc", []int{5000}},
		{"both, one number once", rss, "t=5040&cat=5040,2000", []int{5040, 2000}},
		{"a site's own number", rss, "t=5040,100012&r=abc", []int{5040, 100012}},
		{"spaces and a last comma", rss, "t=5040,+5045,&r=abc", []int{5040, 5045}},
		{"a category page", "https://nzb.example/rss/category", "id=5030&api_token=abc", []int{5030}},
		{"a broken escape beside it", rss, "t=5040&r=%zz", []int{5040}},
		{"no categories", rss, "r=abc", nil},
		{"the cart", rss, "t=-2&r=abc", nil},
		{"nothing", rss, "", nil},

		// Nothing below may show, or a key would.
		{"a key of digits", rss, "r=5040&i=2040&apikey=5045", nil},
		{"a bare key of digits", rss, "5040", nil},
		{"names that look alike", rss, "token=5040&T=5040&cats=5040&category=5040&catkey=5040&tt=5040&xt=5040", nil},
		{"id on another page", rss, "id=5040&r=abc", nil},
		{"id on a page named alike", "https://nzb.example/rss/mycategory", "id=5040", nil},
		{"a long number", rss, "t=12345678901234567890&cat=1234567", nil},
		{"five digits", rss, "t=12345", nil},
		{"a key in the category's place", rss, "t=5040abc&cat=0f3a9c2b", nil},
		{"a key behind a category", rss, "t=5040,0f3a9c2b", nil},
		{"digits behind a category", rss, "t=5040,12345678", nil},
		{"signs and zeros", rss, "t=%2B5040&cat=05040", nil},
		{"digits of another script", rss, "t=٥٠٤٠", nil},
		{"small numbers", rss, "cat=1,23", nil},
	} {
		if got := categoriesIn(tc.base, tc.query); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

type fixedSecret struct {
	plain string
	err   error
}

func (f fixedSecret) Get(context.Context, int64) (string, error) { return f.plain, f.err }

func TestFeedCategoriesOnlyForUsenetRSS(t *testing.T) {
	t.Parallel()
	ref := int64(1)
	src := func(format, protocol string) domain.Source {
		return domain.Source{Format: format, Protocol: protocol, URL: "https://nzb.example/rss", SecretRef: &ref}
	}
	sec := fixedSecret{plain: "t=5040"}
	for _, tc := range []struct {
		name string
		src  domain.Source
		sec  SecretReader
		want []int
	}{
		{"usenet rss", src("rss", "usenet"), sec, []int{5040}},
		{"torrent rss", src("rss", "torrent"), sec, nil},
		{"newznab", src("newznab", "usenet"), sec, nil},
		{"no query saved", domain.Source{Format: "rss", Protocol: "usenet"}, sec, nil},
		{"no vault", src("rss", "usenet"), nil, nil},
		{"a secret that does not open", src("rss", "usenet"), fixedSecret{"t=5040", errors.New("sealed")}, nil},
	} {
		if got := feedCategories(t.Context(), tc.src, tc.sec); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Every answer that shows a Usenet rss Source names its categories, and none
// holds the key, the user id or any other part of the query.
func TestSourceFeedCategoriesShown(t *testing.T) {
	t.Parallel()
	srv, _ := sourceServer(t)
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>t</title></channel></rss>`))
	}))
	t.Cleanup(feed.Close)
	const key, user = "90817263544536271809", "7391824"
	query := "?t=5040,5045&dl=1&i=" + user + "&r=" + key

	add := func(name, protocol string) (SourceView, []byte) {
		raw, _ := json.Marshal(map[string]any{"name": name, "format": "rss", "protocol": protocol, "url": feed.URL + "/rss" + query, "allow_local_network": true})
		b := do(t, "POST", srv.URL+"/api/v1/sources", string(raw), 201)
		var x SourceView
		_ = json.Unmarshal(b, &x)
		return x, b
	}
	x, added := add("NZB feed", "usenet")
	one := srv.URL + "/api/v1/sources/" + fmt.Sprint(x.ID)
	rename, _ := json.Marshal(map[string]any{"name": "NZB feed 2", "url": x.URL, "api_key": x.APIKey})
	for name, b := range map[string][]byte{
		"added":   added,
		"list":    do(t, "GET", srv.URL+"/api/v1/sources", "", 200),
		"renamed": do(t, "PUT", one, string(rename), 200),
		"paused":  do(t, "POST", one+"/pause", "", 200),
		"stats":   do(t, "GET", one+"/stats", "", 200),
	} {
		if !strings.Contains(string(b), `"feed_categories":[5040,5045]`) {
			t.Errorf("%s names no categories: %s", name, b)
		}
		for _, part := range []string{key, user, "t=5040", "dl=1"} {
			if strings.Contains(string(b), part) {
				t.Errorf("%s holds %q: %s", name, part, b)
			}
		}
	}

	if _, b := add("Torrent feed", "torrent"); strings.Contains(string(b), "feed_categories") {
		t.Errorf("a torrent feed names categories: %s", b)
	}
}
