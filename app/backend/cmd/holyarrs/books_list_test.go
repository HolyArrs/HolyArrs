package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// route: GET /api/v1/titles
// route: GET /api/v1/parts
// The Library list of books carries what the page draws, sorts and filters
// by, in the short list and in the full one, and a book's own answer agrees.
func TestBooksInTheLibraryList(t *testing.T) {
	e := newBooksEnv(t)
	if st, b := e.call(e.owner, "GET", "/api/v1/parts", ""); st != 200 || strings.Contains(string(b), "book") {
		t.Fatalf("parts while off %d %s", st, b)
	}
	if st, _ := e.call(e.owner, "GET", "/api/v1/titles?grid=1&kind=book", ""); st != 400 {
		t.Fatalf("books while off %d", st)
	}
	e.books(true)
	if st, b := e.call(e.owner, "GET", "/api/v1/parts", ""); st != 200 || !strings.Contains(string(b), `"books":true`) {
		t.Fatalf("parts while on %d %s", st, b)
	}
	if st, b := e.call(e.owner, "GET", "/api/v1/titles?grid=1&kind=book", ""); st != 200 || strings.TrimSpace(string(b)) != `{"titles":[]}` {
		t.Fatalf("no books %d %s", st, b)
	}
	if st, b := e.call(e.owner, "POST", "/api/v1/library-folders", fmt.Sprintf(`{"path":%q,"kind":"book"}`, e.root)); st != 201 {
		t.Fatalf("folder %d %s", st, b)
	}
	add := func(id, forms string) int64 {
		st, b := e.call(e.owner, "POST", "/api/v1/books", `{"id":"holyarrs:`+id+`","forms":[`+forms+`]}`)
		var got struct{ Title struct{ ID int64 } }
		if json.Unmarshal(b, &got); st != 201 {
			t.Fatalf("add %d %s", st, b)
		}
		return got.Title.ID
	}
	both, one := add("bk-1", `{"format":"ebook"},{"format":"audiobook"}`), add("bk-2", `{"format":"ebook"}`)
	// Two authors, two places of which one is used in names, a picked
	// narration beside the one the source shows, and the ebook on disk.
	err := e.store.Write(t.Context(), func(tx *sql.Tx) error {
		for _, q := range []string{
			"INSERT INTO book_authors" + meta + "name, sort_name) " + vals + "'Ines Quarrel', 'Quarrel, Ines')",
			"INSERT INTO book_author_titles(author_id, title_id, position) VALUES ((SELECT max(id) FROM book_authors), ?1, 2)",
			"INSERT INTO book_series" + meta + "name) " + vals + "'Side Lamps'), ('2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', 'The Tide Lamps')",
			"INSERT INTO book_series_titles(series_id, title_id, position, sort_position, is_main) SELECT id, ?1, '9', 9, 0 FROM book_series WHERE name = 'Side Lamps'",
			"INSERT INTO book_series_titles(series_id, title_id, position, sort_position, is_main) SELECT id, ?1, '1.5', 1.5, 1 FROM book_series WHERE name = 'The Tide Lamps'",
			"UPDATE book_editions SET narrators = '[\"Shown Reader\"]', length_ms = 100, preferred = 1 WHERE title_id = ?1 AND format = 'audiobook'",
			"INSERT INTO book_editions" + meta + "title_id, format, name, narrators, length_ms) " + vals + "?1, 'audiobook', 'Lamp', '[\"Picked Reader\",\"Second Reader\"]', 7200000)",
			"UPDATE versions SET book_edition_id = (SELECT max(id) FROM book_editions) WHERE title_id = ?1 AND book_format = 'audiobook'",
			"INSERT INTO files" + meta + "slot_ids, version_id, relative_path, size, added_at, origin, placed_by) SELECT '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', json_array(s.id), v.id, 'a.epub', 500, '2026-01-01T00:00:00Z', 'imported', 'hardlink' FROM slots s JOIN versions v ON v.id = s.version_id WHERE v.title_id = ?1 AND v.book_format = 'ebook'",
			"UPDATE slots SET state = 'in_library', file_id = (SELECT max(id) FROM files) WHERE version_id = (SELECT id FROM versions WHERE title_id = ?1 AND book_format = 'ebook')",
		} {
			args := []any{both}
			if !strings.Contains(q, "?1") {
				args = nil
			}
			if _, err := tx.Exec(q, args...); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"authors":[{"id":1,"name":"Zephyrine Pell","sort_name":"Pell, Zephyrine"},{"id":2,"name":"Ines Quarrel","sort_name":"Quarrel, Ines"}],` +
		`"series":{"id":2,"name":"The Tide Lamps","position":"1.5","order":1.5},"narrators":["Picked Reader","Second Reader"],"length_ms":7200000}`
	type row struct {
		ID        int64
		SizeBytes int64 `json:"size_bytes"`
		Book      json.RawMessage
		Versions  []struct {
			ID     int64
			Format string `json:"book_format"`
		}
		Slots []struct {
			VersionID int64 `json:"version_id"`
			State     string
			File      *struct{ ID int64 }
		}
	}
	check := func(how string, r row) {
		t.Helper()
		if r.ID == one {
			if len(r.Versions) != 1 || r.Versions[0].Format != "ebook" || !strings.Contains(string(r.Book), `"narrators":[]`) {
				t.Errorf("%s: an ebook alone: %+v %s", how, r, r.Book)
			}
			return
		}
		if string(r.Book) != want {
			t.Errorf("%s: book %s\nwant %s", how, r.Book, want)
		}
		if len(r.Versions) != 2 || r.Versions[0].Format != "ebook" || r.Versions[1].Format != "audiobook" || r.SizeBytes != 500 {
			t.Errorf("%s: %+v", how, r)
		}
		if len(r.Slots) != 2 || r.Slots[0].File == nil || r.Slots[0].State != "in_library" || r.Slots[1].File != nil || r.Slots[1].State != "not_out_yet" {
			t.Errorf("%s: slots %+v", how, r.Slots)
		}
	}
	for _, p := range []string{"/api/v1/titles?grid=1&kind=book", "/api/v1/titles?kind=book", "/api/v1/titles?kind=book&q=zephyrine"} {
		st, b := e.call(e.owner, "GET", p, "")
		var got struct{ Titles []row }
		if err := json.Unmarshal(b, &got); st != 200 || err != nil || len(got.Titles) != 2 {
			t.Fatalf("%s: %d %v %s", p, st, err, b)
		}
		for _, r := range got.Titles {
			check(p, r)
		}
	}
	st, b := e.call(e.owner, "GET", fmt.Sprintf("/api/v1/titles/%d", both), "")
	var r row
	if err := json.Unmarshal(b, &r); st != 200 || err != nil {
		t.Fatalf("%d %v %s", st, err, b)
	}
	check("one title", r)
	// Movies keep to themselves, and their list says nothing of books.
	if st, b := e.call(e.owner, "GET", "/api/v1/titles?grid=1&kind=movie", ""); st != 200 || strings.Contains(string(b), "book") {
		t.Errorf("movies %d %s", st, b)
	}
}
