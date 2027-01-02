package sites

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// A special numbered 0 is searched like any episode; one with no number is not.
func TestPodnapisiEpisodeNumbers(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Query().Get("episodes"))
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	s, _ := New("podnapisi", cfg(srv.URL))
	for _, n := range []int{-9, 0, 7} {
		if _, err := s.Search(context.Background(), Query{Kind: "episode", Title: "The Lantern", Season: 1, Episode: n, Languages: []string{"en"}}); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(asked, []string{"0", "7"}) {
		t.Fatalf("asked for episodes %v", asked)
	}
}
