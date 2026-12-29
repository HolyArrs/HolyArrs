package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A movie collection's name shows in each person's language: in the Library's
// collection list and headings, on the collection and on the title page.
func TestCollectionNamesInPersonsLanguage(t *testing.T) {
	t.Parallel()
	var spanish atomic.Int32
	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lang := r.URL.Query().Get("language")
		switch r.URL.Path {
		case "/3/genre/movie/list", "/3/genre/tv/list":
			_, _ = w.Write([]byte(`{"genres":[{"id":18,"name":"Drama"}]}`))
		case "/3/movie/11":
			_, _ = w.Write([]byte(`{"id":11,"title":"Eleven","release_date":"2024-05-01","belongs_to_collection":{"id":77,"name":"Eleven Collection"},"translations":{"translations":[]}}`))
		case "/3/collection/77":
			switch lang {
			case "es-ES":
				spanish.Add(1)
				_, _ = w.Write([]byte(`{"id":77,"name":"Once - Colección","original_name":"Eleven Collection","original_language":"en","parts":[]}`))
			default:
				_, _ = w.Write([]byte(`{"id":77,"name":"Eleven Collection","original_name":"Eleven Collection","original_language":"en","parts":[{"id":11,"title":"Eleven","release_date":"2024-05-01"},{"id":12,"title":"Twelve","release_date":"2025-05-01"}]}`))
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(tmdbSrv.Close)
	p := &metadata.TMDB{BaseURL: tmdbSrv.URL + "/3", Access: func(context.Context) (string, error) { return "fake", nil }, Gap: time.Millisecond}
	srv, s := discoverRig(t, p)
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO movie_collections(id, source_id, name) VALUES (1, 'tmdb:77', 'Eleven Collection')`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO movie_collection_titles(collection_id, title_id) SELECT 1, id FROM titles WHERE kind = 'movie'`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	es := map[string]string{"X-HolyArrs-Language": "es"}
	read := func(path string, header map[string]string, out any) {
		t.Helper()
		b, _ := askIn(t, srv.URL+path, header)
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatal(err)
		}
	}
	listed := func(header map[string]string) string {
		t.Helper()
		var a struct {
			Collections []struct{ Name string } `json:"collections"`
		}
		read("/api/v1/collections", header, &a)
		if len(a.Collections) != 1 {
			t.Fatalf("collections %+v", a)
		}
		return a.Collections[0].Name
	}

	// The name is read behind the first view.
	for end := time.Now().Add(10 * time.Second); listed(es) != "Once - Colección"; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("Spanish list still %q", listed(es))
		}
	}
	var one struct{ Name string }
	if read("/api/v1/collections/1", es, &one); one.Name != "Once - Colección" {
		t.Errorf("Spanish collection %q", one.Name)
	}
	var grid struct{ Entries []struct{ Type, Name string } }
	read("/api/v1/library/grid?kind=movie&group=series", es, &grid)
	if len(grid.Entries) == 0 || grid.Entries[0].Name != "Once - Colección" {
		t.Errorf("Spanish headings %+v", grid.Entries)
	}
	var page struct {
		Collection struct{ Name string }
	}
	if read("/api/v1/metadata/movie/11", es, &page); page.Collection.Name != "Once - Colección" {
		t.Errorf("Spanish title page %q", page.Collection.Name)
	}
	if got := listed(nil); got != "Eleven Collection" {
		t.Errorf("English list %q", got)
	}
	if read("/api/v1/metadata/movie/11", nil, &page); page.Collection.Name != "Eleven Collection" {
		t.Errorf("English title page %q", page.Collection.Name)
	}
	if n := spanish.Load(); n != 1 {
		t.Errorf("Spanish name read %d times", n)
	}
	var stored string
	if err := s.Read().QueryRowContext(context.Background(), "SELECT name FROM movie_collections WHERE id = 1").Scan(&stored); err != nil || stored != "Eleven Collection" {
		t.Errorf("stored name %q %v", stored, err)
	}
}

func TestCollectionNameWithoutTranslationStaysEnglish(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write([]byte(`{"id":88,"name":"八十八","original_name":"八十八","original_language":"ja"}`))
	}))
	t.Cleanup(tmdbSrv.Close)
	p := &metadata.TMDB{BaseURL: tmdbSrv.URL + "/3", Access: func(context.Context) (string, error) { return "fake", nil }, Gap: time.Millisecond}
	for range 100 {
		if got := metadata.CollectionNames(context.Background(), p, []string{"88"}, "de"); len(got) != 0 {
			t.Fatalf("German name %v", got)
		}
		time.Sleep(2 * time.Millisecond)
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("asked %d times", n)
	}
	if got := metadata.CollectionNames(context.Background(), p, []string{"88"}, "ceb"); len(got) != 0 || asked.Load() != 1 {
		t.Errorf("a language TMDB has no code for asked: %v", got)
	}
}
