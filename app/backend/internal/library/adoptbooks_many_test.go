package library

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// countingShelf counts what the metadata server is asked.
type countingShelf struct {
	bookShelf
	byTitle       map[string]metadata.Book
	searches, ids int
}

func (c *countingShelf) Book(ctx context.Context, id, lang string) (metadata.Book, error) {
	c.ids++
	return c.bookShelf.Book(ctx, id, lang)
}

func (c *countingShelf) Search(_ context.Context, q metadata.BookQuery) (metadata.BookPage, error) {
	c.searches++
	x, ok := c.byTitle[q.Text]
	if !ok {
		return metadata.BookPage{}, nil
	}
	return metadata.BookPage{Books: []metadata.BookRow{{ID: x.ID, Title: x.Title, Authors: x.Authors}}}, nil
}

// A large folder costs the metadata server one search and one read for each
// book, a second scan costs it nothing, and a rescan writes nothing.
func TestAdoptManyBooks(t *testing.T) {
	n := 400
	if testing.Short() {
		n = 40
	}
	if v := os.Getenv("HOLYARRS_MANY_BOOKS"); v != "" {
		_, _ = fmt.Sscan(v, &n)
	}
	r := books(t)
	shelf := &countingShelf{bookShelf: r.shelf, byTitle: map[string]metadata.Book{}}
	r.Service.Books = shelf
	var files []bookfiles.File
	for i := range n {
		b := bookfiles.Book{Title: fmt.Sprintf("Harbour Number %d Lights", i), Authors: []string{fmt.Sprintf("Writer Name%d", i%50)}, Language: "en"}
		x := metadata.Book{ID: fmt.Sprintf("bk-%d", i), Title: b.Title, Language: "en", Authors: []metadata.BookAuthorName{{ID: fmt.Sprintf("au-%d", i%50), Name: b.Authors[0]}},
			Editions: []metadata.BookEdition{{ID: fmt.Sprintf("ed-%d", i), Format: "ebook", Title: b.Title, Language: "en"}}, EditionsComplete: true}
		shelf.bookShelf[x.ID], shelf.byTitle[x.Title] = x, x
		files = append(files, bookfiles.File{Path: filepath.Join(b.Authors[0], b.Title, "book.epub"), Data: bookfiles.Make("epub", b)})
	}
	if err := bookfiles.Write(r.root, files); err != nil {
		t.Fatal(err)
	}
	r.settle(r.clock.Add(-time.Hour))
	took := func(what string, from time.Time) { t.Logf("%s of %d books: %s", what, n, time.Since(from)) }

	at := time.Now()
	p := r.scan()
	took("scan", at)
	if p.Counts["matched"] != n || shelf.searches != n || shelf.ids != n {
		t.Fatalf("%v, %d searches, %d reads", p.Counts, shelf.searches, shelf.ids)
	}
	var choices []AdoptChoice
	for _, c := range p.Folders {
		choices = append(choices, AdoptChoice{Folder: c.Folder, ID: c.Match.ID})
	}
	at = time.Now()
	for _, got := range r.adopt(choices...) {
		if got.Error != "" {
			t.Fatalf("%+v", got)
		}
	}
	took("import", at)
	shelf.searches, shelf.ids = 0, 0
	at = time.Now()
	if p = r.scan(); p.Counts["in_library"] != n || shelf.searches+shelf.ids != 0 {
		t.Errorf("again: %v, %d searches, %d reads", p.Counts, shelf.searches, shelf.ids)
	}
	took("second scan", at)
	at = time.Now()
	if got, err := r.Rescan(r.ctx, domain.System); err != nil || got != (RescanResult{Folders: 1}) {
		t.Errorf("rescan: %+v, %v", got, err)
	}
	took("rescan", at)
}
