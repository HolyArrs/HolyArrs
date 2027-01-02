package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func (lampShelf) Author(_ context.Context, id string, _ int) (metadata.BookAuthor, error) {
	out := metadata.BookAuthor{ID: id}
	out.Books = []metadata.BookRow{{ID: "bk-1", Title: "Zephyrine Lamp"}, {ID: "bk-2", Title: "Zephyrine Harbour", FirstPublished: "2020"}, {ID: "bk-9", Title: "Zephyrine Shoal"}}
	return out, nil
}

func (lampShelf) Series(context.Context, string) (metadata.BookSeries, error) {
	return metadata.BookSeries{}, metadata.ErrNotFound
}

// setPages checks an author's page for client c, by the author's number as the
// Library's list gives it and by the metadata server's id, and answers its
// address.
func (e *booksEnv) setPages(c t10Client, book int64) string {
	e.t.Helper()
	_, b := e.call(c, "GET", fmt.Sprintf("/api/v1/titles/%d", book), "")
	var title struct {
		Book struct{ Authors []struct{ ID int64 } }
	}
	if err := json.Unmarshal(b, &title); err != nil || len(title.Book.Authors) != 1 {
		e.t.Fatalf("authors %v %s", err, b)
	}
	author := fmt.Sprintf("/api/v1/books/authors/%d", title.Book.Authors[0].ID)
	for _, p := range []string{author, "/api/v1/books/authors/holyarrs:au-1"} {
		var set struct {
			ID, Name string
			Groups   []struct {
				Name  string
				Books []struct {
					Name    string
					TitleID int64 `json:"title_id"`
					Copies  []struct {
						State string
						Parts int
					}
				}
			}
		}
		st, b := e.call(c, "GET", p, "")
		if err := json.Unmarshal(b, &set); err != nil || st != 200 || set.ID != "holyarrs:au-1" || set.Name != "Zephyrine Pell" || len(set.Groups) != 1 || len(set.Groups[0].Books) != 3 {
			e.t.Fatalf("%s: %d %v %s", p, st, err, b)
		}
		mine := set.Groups[0].Books[0]
		if mine.Name != "Zephyrine Lamp" || mine.TitleID != book || len(mine.Copies) != 2 || mine.Copies[0].State != "missing" || mine.Copies[1].State != "here" || mine.Copies[1].Parts != 3 {
			e.t.Errorf("%s: %+v", p, mine)
		}
		if strings.Contains(string(b), ".mp3") {
			e.t.Errorf("%s names files: %s", p, b)
		}
	}
	for _, p := range []string{"/api/v1/books/series/holyarrs:se-1", "/api/v1/books/authors/99999", "/api/v1/books/authors/au-1", "/api/v1/books/authors/holyarrs:.."} {
		if st, b := e.call(c, "GET", p, ""); st != 404 {
			e.t.Errorf("%s: %d %s", p, st, b)
		}
	}
	return author
}

// route: GET /api/v1/books/authors/{id}
// route: GET /api/v1/books/series/{id}
// route: GET /api/v1/titles/{id}/book
// route: GET /api/v1/titles/{id}/book/shelves
// route: GET /api/v1/books/lookup
// A book's page: the parts of an audiobook in order, file names only for who
// manages the Library, and nothing at all for a movie.
func TestBookPageRoutes(t *testing.T) {
	e := newBooksEnv(t)
	if st, _ := e.call(e.owner, "GET", "/api/v1/books/lookup?term=lamp", ""); st != 404 {
		t.Errorf("looking a book up while off answered %d", st)
	}
	e.books(true)
	if st, b := e.call(e.owner, "POST", "/api/v1/library-folders", fmt.Sprintf(`{"path":%q,"kind":"book"}`, e.root)); st != 201 {
		t.Fatalf("folder %d %s", st, b)
	}
	st, b := e.call(e.owner, "POST", "/api/v1/books", `{"id":"holyarrs:bk-1","forms":[{"format":"ebook"},{"format":"audiobook"}]}`)
	var got struct{ Title struct{ ID int64 } }
	if json.Unmarshal(b, &got); st != 201 {
		t.Fatalf("add %d %s", st, b)
	}
	book := got.Title.ID
	if st, b := e.call(e.owner, "POST", "/api/v1/books", `{"id":"holyarrs:bk-slow","forms":[{"format":"ebook"}]}`); st != 503 || !strings.Contains(string(b), "still fetching") {
		t.Errorf("a book the server is still fetching: %d %s", st, b)
	}
	// Part 10 sorts before part 2 by name, a cover is no part, and part 3 is
	// not on disk.
	err := e.store.Write(t.Context(), func(tx *sql.Tx) error {
		var slot, version, first int64
		if err := tx.QueryRow("SELECT s.id, v.id FROM slots s JOIN versions v ON v.id = s.version_id WHERE v.title_id = ? AND v.book_format = 'audiobook'", book).Scan(&slot, &version); err != nil {
			return err
		}
		for _, f := range []struct {
			name, role, state string
			part              int
		}{{"part 1.mp3", "main", "present", 1}, {"part 10.mp3", "main", "present", 10}, {"part 2.mp3", "main", "present", 2}, {"part 3.mp3", "main", "missing", 3}, {"cover.jpg", "artwork", "present", 0}} {
			var parent any
			if first != 0 {
				parent = first
			}
			res, err := tx.Exec("INSERT INTO files"+meta+"slot_ids, version_id, relative_path, size, added_at, origin, placed_by, role, state, parent_file_id, media_info) "+vals+"json_array(?), ?, ?, 100, '2026-01-01T00:00:00Z', 'found', 'none', ?, ?, ?, json_object('part', ?, 'length_ms', 60000))",
				slot, version, "Lamp/"+f.name, f.role, f.state, parent, f.part)
			if err != nil {
				return err
			}
			if first == 0 {
				first, _ = res.LastInsertId()
			}
		}
		_, err := tx.Exec("UPDATE slots SET state = 'in_library', file_id = ? WHERE id = ?", first, slot)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/titles/%d/book", book)
	files := func(c t10Client) (out []string) {
		t.Helper()
		st, b := e.call(c, "GET", path, "")
		var p struct {
			Copies []struct {
				Format string
				Files  []struct {
					Name, State string
					Part        int
				}
			}
		}
		if err := json.Unmarshal(b, &p); st != 200 || err != nil || len(p.Copies) != 2 || p.Copies[0].Format != "ebook" || len(p.Copies[0].Files) != 0 {
			t.Fatalf("%d %v %s", st, err, b)
		}
		for _, f := range p.Copies[1].Files {
			out = append(out, fmt.Sprintf("%d %s %s", f.Part, f.Name, f.State))
		}
		return out
	}
	if got := strings.Join(files(e.owner), "|"); got != "1 part 1.mp3 present|2 part 2.mp3 present|3 part 3.mp3 missing|10 part 10.mp3 present" {
		t.Errorf("parts %s", got)
	}
	_, b = e.call(e.owner, "POST", "/api/v1/users/invites", `{}`)
	var link struct{ Path string }
	_ = json.Unmarshal(b, &link)
	viewer := t10Client{c: t10NewClient()}
	st, b = e.call(viewer, "POST", "/api/v1/auth/invites/"+strings.TrimPrefix(link.Path, "/invite/"), `{"name":"ana","password":"a long test passphrase"}`)
	var in struct{ CSRF string }
	if json.Unmarshal(b, &in); st != 201 {
		t.Fatalf("member %d %s", st, b)
	}
	viewer.csrf = in.CSRF
	if got := strings.Join(files(viewer), "|"); strings.Contains(got, ".mp3") || !strings.HasPrefix(got, "1  present|2  present") {
		t.Errorf("a member sees %s", got)
	}
	if st, _ := e.call(viewer, "GET", "/api/v1/books/lookup?term=holyarrs:bk-1", ""); st != 403 {
		t.Errorf("a member looks a book up: %d", st)
	}
	if st, b := e.call(e.owner, "GET", "/api/v1/books/lookup?term=holyarrs:bk-1", ""); st != 200 || !strings.Contains(string(b), fmt.Sprintf(`"title_id":%d`, book)) {
		t.Errorf("lookup %d %s", st, b)
	}
	if st, b := e.call(viewer, "GET", path+"/shelves", ""); st != 200 || strings.Contains(string(b), "Zephyrine Lamp") || !strings.Contains(string(b), "Zephyrine Shoal") {
		t.Errorf("shelves %d %s", st, b)
	}
	for _, p := range []string{"", "/shelves"} {
		if st, _ := e.call(e.owner, "GET", fmt.Sprintf("/api/v1/titles/%d/book%s", e.show, p), ""); st != 404 {
			t.Errorf("a show has a book page: %d", st)
		}
	}
	author := e.setPages(viewer, book)
	e.books(false)
	for _, p := range []string{path, path + "/shelves", author, "/api/v1/books/series/holyarrs:se-1"} {
		if st, _ := e.call(e.owner, "GET", p, ""); st != 404 {
			t.Errorf("%s while off: %d", p, st)
		}
	}
}
