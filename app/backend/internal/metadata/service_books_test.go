package metadata

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
)

// bookFixture is an answer of the browser tests' fake metadata server.
func bookFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/books/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// bookServer answers every request with body and records what was asked.
func bookServer(t *testing.T, status int, body string) (*Service, *[]string) {
	t.Helper()
	var asked []string
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-installation" {
			t.Error("asked without the credential")
		}
		asked = append(asked, strings.TrimSuffix(r.URL.RequestURI(), "?"))
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
	return s, &asked
}

func TestBookReadsEveryRoute(t *testing.T) {
	ctx := context.Background()
	asks := func(asked *[]string, want ...string) {
		t.Helper()
		if !slices.Equal(*asked, want) {
			t.Fatalf("asked %q, want %q", *asked, want)
		}
	}

	s, asked := bookServer(t, 200, bookFixture(t, "book"))
	b, err := s.Book(ctx, "bk-salt-lantern", "en")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.BookBy(ctx, "isbn", "978-0-00-110001-5", "pt-BR"); err != nil {
		t.Fatal(err)
	}
	asks(asked, "/metadata/v1/books/bk-salt-lantern?lang=en", "/metadata/v1/books/by/isbn/9780001100015?lang=pt-BR")
	if b.ID != "bk-salt-lantern" || b.Title != "The Salt Lantern" || b.Subtitle != "A Novel" || !slices.Contains(b.OtherNames, "Die Salzlaterne") ||
		!strings.Contains(b.Overview, "century, Wren Adair rows out to light it and finds the keeper gone.\n\nThe tide") || b.Language != "en" || b.FirstPublished != "2015-03-10" ||
		b.Adult || b.IDs["goodreads"] != "900011" || b.Cover == nil || b.Rating == nil || *b.Rating != (BookRating{Value: 4.2, Max: 5, Votes: 1830}) {
		t.Fatalf("book %+v", b)
	}
	if !slices.Equal(b.Authors, []BookAuthorName{{"au-mara-ellwood", "Mara Ellwood"}}) || !slices.Equal(b.Genres, []string{"Fantasy", "Adventure"}) {
		t.Fatalf("authors %v genres %v", b.Authors, b.Genres)
	}
	if len(b.Series) != 2 || b.Series[0].Position != "1" || *b.Series[0].Sort != 1 || !b.Series[0].Main || b.Series[1].Main {
		t.Fatalf("series %+v", b.Series)
	}
	if !b.EditionsComplete || len(b.Editions) != 5 || b.PreferredEbook != "ed-salt-lantern-ebook" || b.PreferredAudiobook != "ed-salt-lantern-audio" {
		t.Fatalf("editions %+v", b.Editions)
	}
	// Each edition has its own date, narrators and length.
	ebook, audio, cast := b.Editions[0], b.Editions[1], b.Editions[2]
	if ebook.Format != BookEbook || ebook.Published != "2015-03-10" || !slices.Equal(ebook.ISBNs, []string{"9780001100015"}) || ebook.Pages != 412 || ebook.Publisher == "" {
		t.Fatalf("ebook %+v", ebook)
	}
	if audio.Format != BookAudiobook || audio.Published != "2015-09-01" || !slices.Equal(audio.ASINs, []string{"B0FAKE0002", "B0FAKE0022"}) || !slices.Equal(audio.Narrators, []string{"Imogen Vale"}) || audio.LengthMS != 48_060_000 ||
		audio.Abridged == nil || *audio.Abridged || audio.Production != BookOneReader {
		t.Fatalf("audiobook %+v", audio)
	}
	if cast.Published != "2021-11" || cast.Abridged != nil || cast.Production != BookFullCast || len(cast.Narrators) != 2 || cast.Title != "The Salt Lantern (Full Cast)" {
		t.Fatalf("second narration %+v", cast)
	}

	s, asked = bookServer(t, 200, bookFixture(t, "search"))
	found, err := s.SearchBooks(ctx, BookQuery{Text: " salt lantern ", Author: "Ellwood", Language: "en"})
	if err != nil || found.TotalResults != 1 || len(found.Books) != 1 || !found.Books[0].HasEbook || !found.Books[0].HasAudiobook || found.Books[0].Authors[0].Name != "Mara Ellwood" {
		t.Fatalf("search %+v %v", found, err)
	}
	if _, err := s.SearchBooks(ctx, BookQuery{ASIN: "B0FAKE0001"}); err != nil {
		t.Fatal(err)
	}
	asks(asked, "/metadata/v1/books/search?author=Ellwood&lang=en&limit=20&page=1&q=salt+lantern", "/metadata/v1/books/search?asin=B0FAKE0001&limit=20&page=1")

	s, asked = bookServer(t, 200, bookFixture(t, "author"))
	a, err := s.BookAuthor(ctx, "au-tobias-renn", 0)
	if err != nil || a.Name != "Tobias Renn" || a.SortName != "Renn, Tobias" || a.Born != "1984" || a.Photo == nil || !a.BooksComplete || a.TotalResults != 3 || len(a.Books) != 3 {
		t.Fatalf("author %+v %v", a, err)
	}
	asks(asked, "/metadata/v1/books/authors/au-tobias-renn?limit=100&page=1")

	s, asked = bookServer(t, 200, bookFixture(t, "authors"))
	as, err := s.SearchBookAuthors(ctx, "ellwood")
	if err != nil || len(as) != 1 || as[0].ID != "au-mara-ellwood" || as[0].BookCount != 5 {
		t.Fatalf("authors %+v %v", as, err)
	}
	asks(asked, "/metadata/v1/books/authors/search?q=ellwood")

	s, asked = bookServer(t, 200, bookFixture(t, "series"))
	r, err := s.BookSeries(ctx, "se-northern-shores")
	if err != nil || r.Name != "Tales of the Northern Shores" || !r.BooksComplete || len(r.Books) != 2 || r.Books[1].Series[1].Position != "2" || len(r.Authors) != 2 {
		t.Fatalf("series %+v %v", r, err)
	}
	asks(asked, "/metadata/v1/books/series/se-northern-shores")
}

// A value that cannot be an id is never sent.
func TestBookIDsAreCheckedBeforeAsking(t *testing.T) {
	s, asked := bookServer(t, 200, `{}`)
	ctx := context.Background()
	for _, id := range []string{"", "search", "a/b", "..", "a b", "a_b", "a%2fb", strings.Repeat("a", 41)} {
		_, e1 := s.Book(ctx, id, "en")
		_, e2 := s.BookAuthor(ctx, id, 1)
		_, e3 := s.BookSeries(ctx, id)
		if !errors.Is(e1, ErrNotFound) || !errors.Is(e2, ErrNotFound) || !errors.Is(e3, ErrNotFound) {
			t.Errorf("%q: %v, %v, %v", id, e1, e2, e3)
		}
	}
	for _, by := range [][2]string{{"isbn", "9780001100018"}, {"asin", "b0fake0001"}, {"goodreads", "1/2"}, {"imdb", "tt1"}, {"openlibrary", ""}} {
		if _, err := s.BookBy(ctx, by[0], by[1], "en"); !errors.Is(err, ErrNotFound) {
			t.Errorf("%v: %v", by, err)
		}
	}
	for _, q := range []BookQuery{{}, {Text: strings.Repeat("a", 257)}, {ISBN: "123"}, {ASIN: "x"}} {
		if _, err := s.SearchBooks(ctx, q); err == nil {
			t.Errorf("%+v was asked", q)
		}
	}
	if len(*asked) != 0 {
		t.Fatalf("asked %q", *asked)
	}
}

func TestBookAnswersThatAreNotWholeAreRefused(t *testing.T) {
	const book = `{"schema_version":%d,"id":"%s","merged_from":[%s],"title":"%s","authors":[],"editions":%s}`
	for name, c := range map[string]struct {
		body string
		ok   bool
	}{
		"a small book":           {fmt.Sprintf(book, 1, "b1", "", "T", "[]"), true},
		"a merged id":            {fmt.Sprintf(book, 1, "b2", `"b0","b1"`, "T", "[]"), true},
		"another book":           {fmt.Sprintf(book, 1, "b2", `"b0"`, "T", "[]"), false},
		"a newer schema":         {fmt.Sprintf(book, 2, "b1", "", "T", "[]"), false},
		"no title":               {fmt.Sprintf(book, 1, "b1", "", " ", "[]"), false},
		"no list of editions":    {fmt.Sprintf(book, 1, "b1", "", "T", "null"), false},
		"a wrong type":           {`{"schema_version":1,"id":1,"title":"T","editions":[]}`, false},
		"a page that is not one": {`<html>`, false},
		"past the size limit":    {fmt.Sprintf(book, 1, "b1", "", strings.Repeat("T", 2<<20), "[]"), false},
	} {
		s, _ := bookServer(t, 200, c.body)
		got, err := s.Book(context.Background(), "b1", "")
		if c.ok != (err == nil) || !c.ok && !errors.Is(err, ErrServiceInvalid) {
			t.Errorf("%s: %+v %v", name, got.ID, err)
		}
	}
	for body, ask := range map[string]func(*Service) error{
		`{"schema_version":1,"page":2,"books":[]}`: func(s *Service) error {
			_, err := s.SearchBooks(context.Background(), BookQuery{Text: "x"})
			return err
		},
		`{"schema_version":1,"page":1}`: func(s *Service) error {
			_, err := s.SearchBooks(context.Background(), BookQuery{Text: "x"})
			return err
		},
		`{"schema_version":1}`: func(s *Service) error { _, err := s.SearchBookAuthors(context.Background(), "x"); return err },
		`{"schema_version":1,"id":"a2","name":"A","page":1,"books":[]}`: func(s *Service) error { _, err := s.BookAuthor(context.Background(), "a1", 1); return err },
		`{"schema_version":1,"id":"s1","name":"","books":[]}`:           func(s *Service) error { _, err := s.BookSeries(context.Background(), "s1"); return err },
	} {
		s, _ := bookServer(t, 200, body)
		if err := ask(s); !errors.Is(err, ErrServiceInvalid) {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// A bad row goes and an odd value is cleared; a list that lost a row is no
// longer complete, so nothing in the Library is dropped because of it.
func TestBookOddValuesAreCleared(t *testing.T) {
	s, _ := bookServer(t, 200, `{"schema_version":1,"id":"b1","title":"A\u0000 Book\nTitle","subtitle":"","overview":"One\r\nTwo\u0007","language":"english!",
		"first_published":"2020-13-01","authors":[{"id":"a1","name":"Ann"},{"id":"a1","name":"Twice"},{"id":"","name":"No id"},{"id":"a2","name":" "}],
		"series":[{"id":"s1","name":"One","position":"1.5","position_sort":1.5,"main":true},{"id":"s2","name":"Two","main":true}],
		"ids":{"goodreads":"1","Bad Site":"2","openlibrary":"../x"},"cover":{"v":"bad v","w":1,"h":1},"rating":{"value":9,"max":5,"votes":1},
		"preferred_ebook":"e2","preferred_audiobook":"e2","editions_complete":true,"editions":[
			{"id":"e1","format":"ebook","published":"soon","isbns":["978-0-00-110001-5","9780001100015","9780001100018"],"asins":["no","B0FAKE0001","B0FAKE0001","b0fake0002"],"pages":-1},
			{"id":"e2","format":"audiobook","title":"Read","published":"2021-02","narrators":["Vic","Vic",""],"length_ms":99999999999999,"abridged":true,"production":"opera"},
			{"id":"e3","format":"scroll"}]}`)
	b, err := s.Book(context.Background(), "b1", "")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "A Book Title" || b.Overview != "One\nTwo" || b.Language != "" || b.FirstPublished != "" || b.Cover != nil || b.Rating != nil {
		t.Errorf("book %+v", b)
	}
	if len(b.Authors) != 1 || b.Authors[0].Name != "Ann" || len(b.Series) != 2 || !b.Series[0].Main || b.Series[1].Main || *b.Series[0].Sort != 1.5 {
		t.Errorf("authors %+v series %+v", b.Authors, b.Series)
	}
	if len(b.IDs) != 1 || b.IDs["goodreads"] != "1" || b.PreferredEbook != "" || b.PreferredAudiobook != "e2" {
		t.Errorf("ids %v, preferred %q %q", b.IDs, b.PreferredEbook, b.PreferredAudiobook)
	}
	if len(b.Editions) != 2 || b.EditionsComplete {
		t.Fatalf("editions %+v complete %v", b.Editions, b.EditionsComplete)
	}
	if e := b.Editions[0]; e.Title != "A Book Title" || e.Published != "" || !slices.Equal(e.ISBNs, []string{"9780001100015"}) || !slices.Equal(e.ASINs, []string{"B0FAKE0001"}) || e.Abridged != nil || e.Pages != 0 {
		t.Errorf("ebook %+v", e)
	}
	if e := b.Editions[1]; e.Title != "Read" || e.Published != "2021-02" || !slices.Equal(e.Narrators, []string{"Vic"}) || e.LengthMS != 0 || e.Abridged == nil || !*e.Abridged || e.Production != "" {
		t.Errorf("audiobook %+v", e)
	}

	s, _ = bookServer(t, 200, `{"schema_version":1,"id":"a1","name":"Ann","page":1,"total_pages":1,"total_results":2,"books_complete":true,"books":[{"id":"b1","title":"Good"},{"id":"b2"}]}`)
	if a, err := s.BookAuthor(context.Background(), "a1", 1); err != nil || len(a.Books) != 1 || a.BooksComplete {
		t.Errorf("author %+v %v", a, err)
	}
	s, _ = bookServer(t, 200, `{"schema_version":1,"id":"s1","name":"One","books_complete":true,"books":[{"id":"b1","title":"Good"},{"id":"b 2","title":"Bad"}]}`)
	if r, err := s.BookSeries(context.Background(), "s1"); err != nil || len(r.Books) != 1 || r.BooksComplete {
		t.Errorf("series %+v %v", r, err)
	}
}

// What is past a limit is left out, and the list no longer counts as complete.
func TestBookListsAreCut(t *testing.T) {
	rows := func(n int, row string) string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf(row, i)
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct {
		sent     int
		complete bool
	}{{bookEditionsMax, true}, {bookEditionsMax + 1, false}} {
		s, _ := bookServer(t, 200, `{"schema_version":1,"id":"b1","title":"T","editions_complete":true,"editions":[`+rows(c.sent, `{"id":"e%d","format":"ebook"}`)+`]}`)
		if b, err := s.Book(context.Background(), "b1", ""); err != nil || len(b.Editions) != bookEditionsMax || b.EditionsComplete != c.complete {
			t.Errorf("%d editions sent: %d kept, complete %v, %v", c.sent, len(b.Editions), b.EditionsComplete, err)
		}
	}
}

// 202 is still being fetched, 404 is no such book and 429 is slow down.
func TestBookStatusMeanings(t *testing.T) {
	for status, want := range map[int]error{202: ErrServicePending, 404: ErrNotFound, 429: ErrServiceBusy, 401: ErrServiceAccess, 503: ErrServiceUnavailable} {
		s, asked := bookServer(t, status, `{"state":"queued","position":4,"message":"Soon"}`)
		_, err := s.Book(context.Background(), "b1", "")
		if !errors.Is(err, want) {
			t.Errorf("%d: %v", status, err)
		}
		var p *PendingError
		if status == 202 && (!errors.As(err, &p) || p.Position != 4 || len(*asked) != 1+pendingTries) {
			t.Errorf("202: %+v after %d asks", p, len(*asked))
		}
	}
}

func TestCleanISBN(t *testing.T) {
	for in, want := range map[string]string{"978-0-306-40615-7": "9780306406157", "0 306 40615 2": "0306406152", "0-8044-2957-x": "080442957X",
		"9780306406158": "", "0306406153": "", "X306406152": "", "978030640615X": "", "97803064061": "", "": "", "９７８０３": ""} {
		if got := CleanISBN(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestBookPictureAddress(t *testing.T) {
	s, _ := bookServer(t, 200, "")
	p := &PictureRecord{V: "c1", W: 800, H: 1200}
	if got, want := s.BookPicture(BookCoverPicture, "b1", p, 500), s.base+"/metadata/v1/img/book/b1/500.webp?v=c1"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got := s.BookPicture(AuthorPicture, "a1", nil, 500) + s.BookPicture(AuthorPicture, "a/1", p, 500); got != "" {
		t.Errorf("no picture gave %q", got)
	}
}
