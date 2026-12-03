package sources

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const aliasCapsMovieIMDb = `<caps><searching><search available="yes" supportedParams="q"/><movie-search available="yes" supportedParams="q,imdbid"/></searching></caps>`

// #1327: the id answer holds only releases tagged with the id; the dubbed
// release under the wanted German name is found by words and added, and a
// release both searches return is kept once.
func TestIDAnswerAlsoAsksWantedNames(t *testing.T) {
	t.Parallel()
	for _, wanted := range []bool{true, false} {
		srv := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			v := r.URL.Query()
			if v.Get("t") == "caps" {
				_, _ = w.Write([]byte(aliasCapsMovieIMDb))
				return
			}
			rel := []string{"The.Martian.2015.1080p.BluRay.x264-GRP"}
			if v.Get("imdbid") == "" && strings.Contains(strings.ToLower(v.Get("q")), "marsianer") {
				rel = append(rel, "Der.Marsianer.Rettet.Mark.Watney.2015.German.DL.1080p.BluRay.x264-GRP")
			}
			fmt.Fprint(w, `<rss><channel>`)
			for i, r := range rel {
				fmt.Fprintf(w, `<item><title>%s</title><guid>g%d</guid><link>http://x/%d</link></item>`, r, i, i)
			}
			fmt.Fprint(w, `</channel></rss>`)
		}))
		c := New(Config{URL: srv.URL, Protocol: "usenet", AllowLocal: true})
		q := Query{Title: "The Martian", Year: 2015, IMDb: "tt3659388"}
		if wanted {
			withWanted(&q, []string{"Der Marsianer Rettet Mark Watney"})
		}
		items, _, err := c.searchNamed(context.Background(), q, maxNameSearches)
		if err != nil {
			t.Fatal(err)
		}
		want := 1
		if wanted {
			want = 2
		}
		if len(items) != want {
			t.Fatalf("wanted=%v: want %d items, got %+v", wanted, want, items)
		}
	}
}
