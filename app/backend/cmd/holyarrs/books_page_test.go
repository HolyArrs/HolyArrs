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
	e.books(false)
	for _, p := range []string{path, path + "/shelves"} {
		if st, _ := e.call(e.owner, "GET", p, ""); st != 404 {
			t.Errorf("%s while off: %d", p, st)
		}
	}
}
