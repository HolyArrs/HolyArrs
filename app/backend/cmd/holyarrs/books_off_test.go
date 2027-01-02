package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/backups"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/secrets"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// lampShelf is a metadata server that knows five made-up books.
type lampShelf struct{}

func (lampShelf) Book(_ context.Context, id, _ string) (metadata.Book, error) {
	names := map[string]string{"bk-1": "Zephyrine Lamp", "bk-2": "Zephyrine Harbour", "bk-3": "Zephyrine Quay", "bk-4": "Zephyrine Pier", "bk-5": "Zephyrine Mole"}
	if id == "bk-slow" {
		return metadata.Book{}, metadata.ErrServicePending
	}
	if names[id] == "" {
		return metadata.Book{}, metadata.ErrNotFound
	}
	return metadata.Book{ID: id, Title: names[id], Language: "en", FirstPublished: "2020-02-02",
		Authors: []metadata.BookAuthorName{{ID: "au-1", Name: "Zephyrine Pell"}},
		Editions: []metadata.BookEdition{{ID: id + "-e", Format: "ebook", Language: "en", Published: "2020-02-02"},
			{ID: id + "-a", Format: "audiobook", Language: "en", Published: "2090-02-02"}},
		EditionsComplete: true}, nil
}

func (s lampShelf) BookBy(ctx context.Context, _, value, lang string) (metadata.Book, error) {
	return s.Book(ctx, value, lang)
}
func (lampShelf) Search(context.Context, metadata.BookQuery) (metadata.BookPage, error) {
	return metadata.BookPage{}, nil
}
func (lampShelf) Cover(metadata.Book) string       { return "" }
func (lampShelf) Photo(metadata.BookAuthor) string { return "" }

// meta and vals start an INSERT of a row with the usual who and when.
const (
	meta = "(created_at, created_by, updated_at, updated_by, "
	vals = "VALUES ('2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', "
)

// bookMark is in every name of the made-up books and nowhere else.
const bookMark = "zephyrine"

// booksEnv is an app with a signed-in owner whose books switch a test turns.
type booksEnv struct {
	*t10Env
	pc   *parts.Control
	q    *jobs.Queue
	root string
	show int64
	app  services
}

func (e *booksEnv) books(on bool) {
	e.t.Helper()
	held := slices.DeleteFunc(startup.HeldFeatures(), func(f string) bool { return f == startup.Books && !on })
	e.t.Setenv("HOLYARRS_FLAGS", strings.Join(held, ","))
	if err := e.pc.Load(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

// serve starts the app anew, in safe mode or not.
func (e *booksEnv) serve(safe bool) {
	e.app.SafeMode, e.pc.SafeMode = safe, safe
	e.api = buildHandlers(e.app)
	e.srv = httptest.NewServer(routes(e.api, config{}))
	e.t.Cleanup(e.srv.Close)
}

func newBooksEnv(t *testing.T) *booksEnv {
	t.Helper()
	dir := t.TempDir()
	s, err := database.Open(dir, database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	v, err := secrets.Open(t.Context(), s, make([]byte, secrets.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	q := jobs.New(s, jobs.Options{})
	pc := &parts.Control{Store: s, Reg: jobs.NewRegistry(), Jobs: q, Drain: time.Second, Logf: func(string, ...any) {}}
	q.SetGate(pc)
	lib := &library.Service{Store: s, Queue: q, Artists: apiMusic(), Metadata: metadata.Lab(), Books: lampShelf{},
		Shows: metadata.ShowSources{"tmdb": &fakeShowSource{shows: map[string]metadata.Show{"tmdb:100": apiShow("tmdb", "100")}}}}
	e := &booksEnv{t10Env: &t10Env{t: t, store: s, lib: lib, owner: t10Client{c: t10NewClient()}}, pc: pc, q: q, root: t.TempDir()}
	e.app = services{Store: s, Queue: q, Library: lib, Metadata: &metadata.Static{}, Version: "test", Auth: accounts.New(s, accounts.Options{Vault: v}), Secrets: v,
		Parts: pc, Live: webserver.NewLiveHub(webserver.LiveOptions{}), Backups: &backups.Manager{Store: s, Dir: dir, Version: "test"}, Restart: func() {}}
	e.serve(false)
	e.books(false)
	st, b := e.call(e.owner, "POST", "/api/v1/auth/setup", `{"name":"luis","password":"a long test passphrase"}`)
	var in struct{ CSRF string }
	if json.Unmarshal(b, &in); st != 201 {
		t.Fatalf("setup %d %s", st, b)
	}
	e.owner.csrf = in.CSRF
	for _, kind := range []string{"movie", "show"} {
		if st, b = e.call(e.owner, "POST", "/api/v1/library-folders", fmt.Sprintf(`{"path":%q,"kind":%q,"label":%q}`, t.TempDir(), kind, kind)); st != 201 {
			t.Fatalf("folder %d %s", st, b)
		}
	}
	err = s.Write(t.Context(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO downloaders" + meta + "name, adapter, protocol, url) " + vals + "'Client', 'qbittorrent', 'torrent', 'http://127.0.0.1:1')"); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO sources" + meta + "name, protocol, format, url) " + vals + "'Feed', 'torrent', 'torznab', 'http://127.0.0.1:1')")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := library.AddMovie(t.Context(), s, metadata.Movie{Name: "Paper Harbour", Year: 2001, IDs: map[string]string{"tmdb": "120"}}, library.AddOptions{}, nil, time.Now().UTC(), domain.System); err != nil {
		t.Fatal(err)
	}
	if e.show, _, err = shows.New(lib).AddShow(t.Context(), "tmdb:100", shows.ShowAddOptions{Seasons: "all"}, domain.System); err != nil {
		t.Fatal(err)
	}
	return e
}

// others are requests about something else with a word that is also what a
// row of a book is called, and a number that is the id of one.
func (e *booksEnv) others(version int64) (out []string) {
	e.t.Helper()
	for _, c := range [][3]string{
		{"GET", fmt.Sprintf("/api/v1/titles/%d/episodes?files=1&points=1", e.show), ""},
		{"POST", "/api/v1/data-packs/validate", fmt.Sprintf(`{"version":%d}`, version)},
	} {
		st, b := e.call(e.owner, c[0], c[1], c[2])
		out = append(out, fmt.Sprintf("%s %s: %d %s", c[0], c[1], st, b))
	}
	return out
}

// addPart writes one more part of a copy whose first File is there.
func (e *booksEnv) addPart(tx *sql.Tx, slot, version, first int64, rel, root string) (int64, error) {
	if err := os.WriteFile(filepath.Join(root, rel), []byte(rel), 0o644); err != nil {
		return 0, err
	}
	res, err := tx.Exec("INSERT INTO files"+meta+"slot_ids, version_id, parent_file_id, relative_path, size, added_at, origin, placed_by) "+vals+"?, ?, ?, ?, 777, '2026-01-01T00:00:00Z', 'imported', 'hardlink')",
		fmt.Sprintf("[%d]", slot), version, first, rel)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// writeBooks adds books with files, a download, jobs and history, and deletes
// two of them, one so long ago that its files are gone for good, as a person
// with the switch on would.
func (e *booksEnv) writeBooks() (id int64) {
	e.t.Helper()
	st, b := e.call(e.owner, "POST", "/api/v1/library-folders", fmt.Sprintf(`{"path":%q,"kind":"book","label":"Zephyrine books"}`, e.root))
	if st != 201 {
		e.t.Fatalf("folder %d %s", st, b)
	}
	var ids []int64
	for _, bk := range []string{"bk-1", "bk-2", "bk-4", "bk-3"} {
		st, b = e.call(e.owner, "POST", "/api/v1/books", `{"id":"holyarrs:`+bk+`","forms":[{"format":"ebook"},{"format":"audiobook"}],"tags":["zephyrine-tag"]}`)
		var got struct{ Title struct{ ID int64 } }
		if json.Unmarshal(b, &got); st != 201 || got.Title.ID == 0 {
			e.t.Fatalf("add %d %s", st, b)
		}
		ids = append(ids, got.Title.ID)
	}
	err := e.store.Write(e.t.Context(), func(tx *sql.Tx) error {
		rows, err := tx.Query("SELECT s.id, v.id, v.folder_name, v.book_format, v.title_id FROM slots s JOIN versions v ON v.id = s.version_id WHERE v.book_format != '' ORDER BY s.id")
		if err != nil {
			return err
		}
		type copyRow struct {
			slot, version, title int64
			folder, format       string
		}
		var all []copyRow
		for rows.Next() {
			var c copyRow
			if err := rows.Scan(&c.slot, &c.version, &c.folder, &c.format, &c.title); err != nil {
				return err
			}
			all = append(all, c)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if len(all) != 8 {
			return fmt.Errorf("%d copies", len(all))
		}
		for _, c := range all {
			name := "Zephyrine " + c.format + ".bin"
			if err := os.MkdirAll(filepath.Join(e.root, c.folder), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(e.root, c.folder, name), []byte(name), 0o644); err != nil {
				return err
			}
			if c.format != "ebook" {
				continue
			}
			res, err := tx.Exec("INSERT INTO files"+meta+"slot_ids, version_id, relative_path, size, added_at, origin, placed_by) "+vals+"?, ?, ?, 777777, '2026-01-01T00:00:00Z', 'imported', 'hardlink')",
				fmt.Sprintf("[%d]", c.slot), c.version, c.folder+"/"+name)
			if err != nil {
				return err
			}
			file, _ := res.LastInsertId()
			if _, err := tx.Exec("UPDATE slots SET state = 'in_library', file_id = ? WHERE id = ?", file, c.slot); err != nil {
				return err
			}
			if _, err := e.addPart(tx, c.slot, c.version, file, c.folder+"/Zephyrine part 2.bin", e.root); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO files"+meta+"slot_ids, version_id, relative_path, size, added_at, origin, placed_by, leftover_reason) "+vals+"'[]', ?, ?, 777, '2026-01-01T00:00:00Z', 'found', 'none', 'not_matched')", c.version, c.folder+"/Zephyrine extra.bin"); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO downloads"+meta+"downloader_id, slot_ids, external_id, state, started_by, save_path) "+vals+"(SELECT max(id) FROM downloaders), ?, ?, 'downloading', '{}', '/data/zephyrine')",
				fmt.Sprintf("[%d]", c.slot), fmt.Sprintf("hash%d", c.slot)); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO releases"+meta+"name, matched_slot_ids, source_id, link_ref, protocol, found_by) "+vals+"'Zephyrine.Pell.Lamp.EPUB', ?, (SELECT max(id) FROM sources), ?, 'torrent', 'feed')",
				fmt.Sprintf("[%d]", c.slot), fmt.Sprintf("g%d", c.slot)); err != nil {
				return err
			}
			for _, q := range []string{
				"INSERT INTO subtitles" + meta + "file_id, language, place, origin, state) " + vals + "?2, 'en', 'wish', 'found', 'wanted')",
				"INSERT INTO reports" + meta + "title_id, version_id, file_id, kind, note, made_by) " + vals + "?1, ?3, ?2, 'other', 'Zephyrine note', 1)",
				"INSERT INTO messages(created_at, user_id, kind, text, title_id) VALUES ('2026-01-01T00:00:00Z', 1, 'arrived', 'Zephyrine arrived', ?1)",
				"INSERT INTO follows(user_id, title_id, created_at) VALUES (1, ?1, '2026-01-01T00:00:00Z')",
			} {
				if _, err := tx.Exec(q, c.title, file, c.version); err != nil {
					return fmt.Errorf("%s: %w", q, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	// One book waits for a decision on a turned down Release, and one is
	// deleted with its files, which wait in Recently deleted.
	err = e.store.Write(e.t.Context(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE slots SET state = 'needs_a_decision', last_reason = 'Zephyrine import', file_id = NULL WHERE state = 'in_library' AND item_id IN (SELECT id FROM items WHERE title_id = ?)`, ids[3]); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE downloads SET state = 'failed' WHERE id = (SELECT max(id) FROM downloads)`); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE releases SET state = 'turned_down' WHERE id = (SELECT max(id) FROM releases)`); err != nil {
			return err
		}
		// A book Release whose matched_slot_ids was cleared (e.g. after Change match)
		// must still stay hidden while books are off.
		_, err := tx.Exec("INSERT INTO releases"+meta+"name, matched_slot_ids, source_id, link_ref, protocol, found_by, state, verdict) "+vals+"'Zephyrine.Orphan.EPUB', '[]', (SELECT max(id) FROM sources), 'orphan-book', 'torrent', 'hand_search', 'turned_down', '{\"book\":true}')")
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
	remove := func(id int64) {
		if st, b := e.call(e.owner, "POST", fmt.Sprintf("/api/v1/titles/%d/delete", id), `{"delete_files":true,"apply":true}`); st != 200 {
			e.t.Fatalf("delete %d %s", st, b)
		}
	}
	remove(ids[2])
	e.lib.Now = func() time.Time { return time.Now().AddDate(1, 0, 0) }
	if n, err := e.lib.CleanHolding(e.t.Context(), domain.System); err != nil || n == 0 {
		e.t.Fatalf("emptied %d: %v", n, err)
	}
	e.lib.Now = nil
	remove(ids[1])
	return ids[0]
}

// leaveTraces adds a book in a folder of its own, takes one of its two copies
// away and then the rest with the folder. What is left names Slots and a
// Library folder that are gone; it returns the ids of the two Downloads and
// of the two turned down Releases.
func (e *booksEnv) leaveTraces() (downloads, releases []int64) {
	e.t.Helper()
	do := func(want int, method, path, body string) []byte {
		e.t.Helper()
		st, b := e.call(e.owner, method, path, body)
		if st != want {
			e.t.Fatalf("%s %s answered %d %s", method, path, st, b)
		}
		return b
	}
	var folder struct{ ID int64 }
	root := e.t.TempDir()
	if err := json.Unmarshal(do(201, "POST", "/api/v1/library-folders", fmt.Sprintf(`{"path":%q,"kind":"book","label":"Zephyrine attic"}`, root)), &folder); err != nil || folder.ID == 0 {
		e.t.Fatal("folder", folder, err)
	}
	var got struct{ Title struct{ ID int64 } }
	if err := json.Unmarshal(do(201, "POST", "/api/v1/books", fmt.Sprintf(`{"id":"holyarrs:bk-5","library_folder_id":%[1]d,"forms":[{"format":"ebook","library_folder_id":%[1]d},{"format":"audiobook","library_folder_id":%[1]d}]}`, folder.ID)), &got); err != nil {
		e.t.Fatal(err)
	}
	var audiobook, file, part int64
	err := e.store.Write(e.t.Context(), func(tx *sql.Tx) error {
		for _, format := range []string{"ebook", "audiobook"} {
			var version, slot, in int64
			var dir string
			if err := tx.QueryRow("SELECT v.id, s.id, v.library_folder_id, v.folder_name FROM versions v JOIN slots s ON s.version_id = v.id WHERE v.title_id = ? AND v.book_format = ?", got.Title.ID, format).Scan(&version, &slot, &in, &dir); err != nil {
				return err
			}
			if in != folder.ID {
				return fmt.Errorf("the %s is in folder %d", format, in)
			}
			res, err := tx.Exec("INSERT INTO downloads"+meta+"downloader_id, slot_ids, external_id, state, started_by, save_path) "+vals+"(SELECT max(id) FROM downloaders), ?, ?, 'failed', '{}', '/data/zephyrine')",
				fmt.Sprintf("[%d]", slot), fmt.Sprintf("gone%d", slot))
			if err != nil {
				return err
			}
			id, _ := res.LastInsertId()
			downloads = append(downloads, id)
			if res, err = tx.Exec("INSERT INTO releases"+meta+"name, matched_slot_ids, source_id, link_ref, protocol, found_by, state) "+vals+"'Zephyrine.Pell.Mole', ?, (SELECT max(id) FROM sources), ?, 'torrent', 'feed', 'turned_down')",
				fmt.Sprintf("[%d]", slot), fmt.Sprintf("gone%d", slot)); err != nil {
				return err
			}
			id, _ = res.LastInsertId()
			releases = append(releases, id)
			if format == "audiobook" {
				audiobook = version
				continue
			}
			rel := dir + "/Zephyrine mole.bin"
			if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(root, rel), []byte(rel), 0o644); err != nil {
				return err
			}
			if res, err = tx.Exec("INSERT INTO files"+meta+"slot_ids, version_id, relative_path, size, added_at, origin, placed_by) "+vals+"?, ?, ?, 777, '2026-01-01T00:00:00Z', 'imported', 'hardlink')",
				fmt.Sprintf("[%d]", slot), version, rel); err != nil {
				return err
			}
			file, _ = res.LastInsertId()
			if part, err = e.addPart(tx, slot, version, file, dir+"/Zephyrine mole 2.bin", root); err != nil {
				return err
			}
			if _, err := tx.Exec("UPDATE slots SET state = 'in_library', file_id = ? WHERE id = ?", file, slot); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	do(204, "DELETE", fmt.Sprintf("/api/v1/titles/%d/versions/%d", got.Title.ID, audiobook), "")
	do(200, "POST", fmt.Sprintf("/api/v1/titles/%d/delete", got.Title.ID), `{"delete_files":true,"apply":true}`)
	do(200, "POST", "/api/v1/holding/delete", fmt.Sprintf(`{"ids":[%d,%d]}`, file, part))
	do(204, "DELETE", fmt.Sprintf("/api/v1/library-folders/%d", folder.ID), "")
	return downloads, releases
}

// rowsOfBooks is every row of the made-up books and every file on disk.
func (e *booksEnv) rowsOfBooks() string {
	e.t.Helper()
	var out strings.Builder
	for _, q := range []string{
		"SELECT * FROM titles WHERE kind = 'book'",
		"SELECT * FROM items WHERE kind = 'book'",
		"SELECT * FROM versions WHERE book_format != ''",
		"SELECT * FROM slots WHERE version_id IN (SELECT id FROM versions WHERE book_format != '')",
		"SELECT * FROM files WHERE version_id IN (SELECT id FROM versions WHERE book_format != '')",
		"SELECT * FROM book_editions", "SELECT * FROM book_authors", "SELECT * FROM book_author_titles",
		"SELECT * FROM downloads", "SELECT * FROM releases",
		"SELECT * FROM library_folders WHERE kind = 'book'",
		"SELECT id, kind, state, subject FROM jobs WHERE json_extract(subject, '$.id') IN (SELECT id FROM titles WHERE kind = 'book')",
	} {
		rows, err := e.store.Read().Query(q)
		if err != nil {
			e.t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			for i := range vals {
				vals[i] = new(any)
			}
			if err := rows.Scan(vals...); err != nil {
				e.t.Fatal(err)
			}
			for i := range vals {
				fmt.Fprintf(&out, "%s=%v ", cols[i], *vals[i].(*any))
			}
			out.WriteString("\n")
		}
		_ = rows.Close()
	}
	_ = filepath.Walk(e.root, func(p string, _ os.FileInfo, err error) error { fmt.Fprintln(&out, p, err); return nil })
	return out.String()
}

// tableRoutes are the routes of the route table with method m (or not GET
// when m is empty) as "METHOD /path".
func tableRoutes(t *testing.T, get bool) []string {
	t.Helper()
	b, err := os.ReadFile("../../tools/structurecheck/testdata/route-table.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.Fields(l)
		if (f[0] == "GET") == get && strings.HasPrefix(f[1], "/api/v1/") {
			out = append(out, f[0]+" "+f[1])
		}
	}
	return out
}

var pathPart = regexp.MustCompile(`\{[^}]+\}`)

// getAll reads every GET route with id in place of a title and 1 in place of
// any other id.
func (e *booksEnv) getAll(id int64) map[string]string {
	out := map[string]string{}
	for _, r := range tableRoutes(e.t, true) {
		p := strings.TrimPrefix(r, "GET ")
		if p == "/api/v1/live" {
			continue
		}
		p = strings.Replace(p, "titles/{id}", fmt.Sprintf("titles/%d", id), 1)
		p = pathPart.ReplaceAllString(p, "1")
		for _, p := range append([]string{p}, askedPaths[p]...) {
			st, b := e.call(e.owner, "GET", p, "")
			out[p] = fmt.Sprintf("%d %s", st, b)
		}
	}
	return out
}

// askedPaths are the same routes with the words a person would send.
var askedPaths = map[string][]string{
	"/api/v1/search":            {"/api/v1/search?q=zephyrine"},
	"/api/v1/search/suggest":    {"/api/v1/search/suggest?q=zephyrine"},
	"/api/v1/library/search":    {"/api/v1/library/search?q=zephyrine", "/api/v1/library/search?term=zephyrine"},
	"/api/v1/titles":            {"/api/v1/titles?kind=book", "/api/v1/titles?q=zephyrine", "/api/v1/titles?state=removed"},
	"/api/v1/library/grid":      {"/api/v1/library/grid?kind=book", "/api/v1/library/grid?kind=movie"},
	"/api/v1/events":            {"/api/v1/events?limit=200"},
	"/api/v1/jobs":              {"/api/v1/jobs?state=queued", "/api/v1/jobs?limit=200"},
	"/api/v1/downloads":         {"/api/v1/downloads?asked=1", "/api/v1/downloads?view=all"},
	"/api/v1/calendar":          {"/api/v1/calendar?titles=all&start=2020-01-01&end=2020-03-01"},
	"/api/v1/subtitles/missing": {"/api/v1/subtitles/missing?limit=100"},
}

// noisy are routes whose answer differs from one call to the next, or that
// count calls, free space or the app's own history.
var noisy = regexp.MustCompile(`^/api/v1/(app/|support/|health(/disks|/checks|/states)?$|storage$|explore/|sources$|sources/|home$)`)

// asOff sends every changing route the ids of a book, in the address and in
// the body, and an empty body, as a page left open would.
func (e *booksEnv) asOff(book int64) {
	e.t.Helper()
	ids := map[string]int64{"titles": book}
	for name, q := range map[string]string{
		"downloads":       "SELECT min(id) FROM downloads",
		"releases":        "SELECT min(id) FROM releases",
		"release-files":   "SELECT min(id) FROM releases",
		"held":            "SELECT min(id) FROM releases",
		"turned-down":     "SELECT min(id) FROM releases WHERE state = 'turned_down'",
		"files":           "SELECT min(id) FROM files",
		"subtitles":       "SELECT min(id) FROM subtitles",
		"reports":         "SELECT min(id) FROM reports",
		"needs-decision":  "SELECT id FROM slots WHERE state = 'needs_a_decision'",
		"library-folders": "SELECT id FROM library_folders WHERE kind = 'book'",
	} {
		var id int64
		if err := e.store.Read().QueryRow(q).Scan(&id); err != nil {
			e.t.Fatal(name, err)
		}
		ids[name] = id
	}
	named := fmt.Sprintf(`{"ids":[%d],"title_ids":[%d],"title_id":%d,"file_ids":[%d],"release_id":%d}`, book, book, book, ids["files"], ids["releases"])
	bodies := map[string]string{
		"/api/v1/titles/delete":   fmt.Sprintf(`{"ids":[%d],"delete_files":true,"apply":true}`, book),
		"/api/v1/holding/restore": e.heldIDs(), "/api/v1/holding/delete": e.heldIDs(),
	}
	touch := regexp.MustCompile(`^/api/v1/(titles|downloads|releases|held|turned-down|files|subtitles|reports|needs-decision|library-folders|library|holding|rename|search|manual-import|messages|never-add|asks|hidden|books|collections|episodes)(/|$)`)
	for _, r := range tableRoutes(e.t, false) {
		method, p, _ := strings.Cut(r, " ")
		if !touch.MatchString(p) {
			continue
		}
		for name, id := range ids {
			if strings.HasPrefix(p, "/api/v1/"+name+"/{id}") {
				p = strings.Replace(p, "{id}", fmt.Sprint(id), 1)
			}
		}
		of := !strings.Contains(p, "{id}") && strings.Contains(r, "{id}") // the address names a book's row
		p = pathPart.ReplaceAllString(p, "1")
		for _, body := range []string{"{}", named, bodies[p]} {
			if body == "" {
				continue
			}
			if st, b := e.call(e.owner, method, p, body); st < 300 && (of || body != "{}") {
				e.t.Errorf("%s %s %s answered %d %.200s", method, p, body, st, b)
			}
		}
	}
}

// heldIDs names a held file that is a part, not the first of its copy.
func (e *booksEnv) heldIDs() string {
	e.t.Helper()
	var id int64
	if err := e.store.Read().QueryRow("SELECT id FROM files WHERE state = 'gone' AND parent_file_id IS NOT NULL LIMIT 1").Scan(&id); err != nil {
		e.t.Fatal("held files", err)
	}
	return fmt.Sprintf(`{"ids":[%d]}`, id)
}

// A book written while the switch was on is nowhere once it is off: no route
// shows it, counts it or changes it, no timed work touches it, and it is all
// there again when the switch is on.
func TestBooksStayHiddenWhileOff(t *testing.T) {
	e := newBooksEnv(t)
	before := e.getAll(1)
	e.books(true)
	book := e.writeBooks()
	goneDownloads, goneReleases := e.leaveTraces()
	shown := e.getAll(book)
	for _, folder := range []string{"books", "attic"} {
		if !strings.Contains(shown["/api/v1/events?limit=200"], "holding folder of Zephyrine "+folder) {
			t.Fatalf("History does not name the %s folder: %s", folder, shown["/api/v1/events?limit=200"])
		}
	}
	if !strings.Contains(shown["/api/v1/turned-down"], "Zephyrine.Pell.Mole") {
		t.Fatalf("the Release of a removed copy is not listed: %s", shown["/api/v1/turned-down"])
	}
	if !strings.Contains(shown["/api/v1/turned-down"], "Zephyrine.Orphan.EPUB") {
		t.Fatalf("the empty-slot book Release is not listed while on: %s", shown["/api/v1/turned-down"])
	}
	if !strings.Contains(shown["/api/v1/pick-rules"], "Ebook (EPUB first)") || !strings.Contains(shown["/api/v1/pick-rules"], "Audiobook (standard)") {
		t.Fatalf("book Pick rules not listed while on: %s", shown["/api/v1/pick-rules"])
	}
	var ebookRuleID, orphanRelID int64
	if err := e.store.Read().QueryRow(`SELECT id FROM pick_rules WHERE name = 'Ebook (EPUB first)'`).Scan(&ebookRuleID); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Read().QueryRow(`SELECT id FROM releases WHERE name = 'Zephyrine.Orphan.EPUB'`).Scan(&orphanRelID); err != nil {
		t.Fatal(err)
	}
	var version int64
	if err := e.store.Read().QueryRow("SELECT min(id) FROM versions WHERE book_format != ''").Scan(&version); err != nil {
		t.Fatal(err)
	}
	others := e.others(version)
	if !strings.Contains(others[0], ": 200 ") {
		t.Fatal(others[0])
	}
	if !strings.Contains(shown[fmt.Sprintf("/api/v1/titles/%d", book)], "Zephyrine Lamp") {
		t.Fatalf("the book has no page: %s", shown[fmt.Sprintf("/api/v1/titles/%d", book)])
	}
	rows := e.rowsOfBooks()

	hidden := func(how string) {
		t.Helper()
		for p, now := range e.getAll(1) {
			// The search word comes back in the answer to a search.
			if strings.Contains(strings.ReplaceAll(strings.ToLower(now), `"`+bookMark+`"`, ""), bookMark) {
				t.Errorf("%s: %s names a book: %.400s", how, p, now)
			} else if how == "off" && now != before[p] && !(now[:3] == "404" && before[p][:3] == "404") && !noisy.MatchString(p) {
				t.Errorf("%s: %s answers\n%.400s\nand without books\n%.400s", how, p, now, before[p])
			}
		}
		for p, now := range e.getAll(book) {
			if strings.HasPrefix(p, fmt.Sprintf("/api/v1/titles/%d", book)) && !strings.HasPrefix(now, "404") {
				t.Errorf("%s: %s: %.200s", how, p, now)
			}
		}
	}
	e.books(false)
	hidden("off")
	if now := e.others(version); !slices.Equal(now, others) {
		t.Errorf("off, other requests answer\n%s\nand while on\n%s", now, others)
	}
	e.asOff(book)
	for _, id := range goneDownloads {
		if st, b := e.call(e.owner, "GET", fmt.Sprintf("/api/v1/downloads/%d/detail", id), ""); st != 404 {
			t.Errorf("off, the Download %d of a removed copy answered %d %s", id, st, b)
		}
	}
	for _, id := range goneReleases {
		if st, b := e.call(e.owner, "DELETE", fmt.Sprintf("/api/v1/turned-down/%d", id), ""); st != 404 {
			t.Errorf("off, the Release %d of a removed copy answered %d %s", id, st, b)
		}
	}
	if st, b := e.call(e.owner, "DELETE", fmt.Sprintf("/api/v1/turned-down/%d", orphanRelID), ""); st != 404 {
		t.Errorf("off, empty-slot book Release %d answered %d %s", orphanRelID, st, b)
	}
	if st, b := e.call(e.owner, "GET", fmt.Sprintf("/api/v1/pick-rules/%d", ebookRuleID), ""); st != 404 {
		t.Errorf("off, book Pick rules %d answered %d %s", ebookRuleID, st, b)
	}
	// The routes take a key in any case, and the long s as an s.
	for _, key := range []string{"IDS", "Ids", "id\u017f"} {
		if st, b := e.call(e.owner, "POST", "/api/v1/titles/delete", fmt.Sprintf(`{%q:[%d],"delete_files":true,"apply":true}`, key, book)); st != 404 {
			t.Errorf("off, deleting a book as %s answered %d %s", key, st, b)
		}
	}
	if st, b := e.call(e.owner, "POST", "/api/v1/books", `{"id":"holyarrs:bk-1","forms":[{"format":"ebook"}]}`); st != 404 {
		t.Errorf("adding a book while off answered %d %s", st, b)
	}
	if st, b := e.call(e.owner, "GET", "/api/v1/books/lookup?term=lamp", ""); st != 404 {
		t.Errorf("looking a book up while off answered %d %s", st, b)
	}
	var folder int64
	if err := e.store.Read().QueryRow("SELECT id FROM library_folders WHERE kind = 'book'").Scan(&folder); err != nil {
		t.Fatal(err)
	}
	for route, body := range map[string]string{"scan": "{}", "adopt": `{"folders":[{"folder":"Mara Ellwood","id":"holyarrs:bk-1"}]}`} {
		if st, b := e.call(e.owner, "POST", fmt.Sprintf("/api/v1/library-folders/%d/%s", folder, route), body); st != 404 {
			t.Errorf("%s of a books folder while off answered %d %s", route, st, b)
		}
	}
	e.lib.Now = func() time.Time { return time.Now().AddDate(1, 0, 0) }
	for name, run := range map[string]func() error{
		"gates":      func() error { return e.lib.GatesPass(t.Context()) },
		"book gates": func() error { return e.lib.BookGatesPass(t.Context()) },
		"holding":    func() error { _, err := e.lib.CleanHolding(t.Context(), domain.System); return err },
		"rescan":     func() error { _, err := e.lib.Rescan(t.Context(), domain.System); return err },
		"schedules":  func() error { _, err := e.q.RunSchedules(t.Context(), time.Now()); return err },
	} {
		if err := run(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	e.lib.Now = nil
	if now := e.rowsOfBooks(); now != rows {
		t.Errorf("the books changed while off:\n%s\nwere\n%s", now, rows)
	}
	e.serve(true)
	hidden("safe mode")
	e.serve(false)

	e.books(true)
	if st, b := e.call(e.owner, "GET", "/api/v1/books/lookup?term=holyarrs:bk-1", ""); st != 200 || !strings.Contains(string(b), `"id":"holyarrs:bk-1"`) || !strings.Contains(string(b), `"editions"`) {
		t.Errorf("looking a book up answered %d %s", st, b)
	}
	for p, now := range e.getAll(book) {
		if was := shown[p]; strings.Contains(strings.ToLower(was), bookMark) != strings.Contains(strings.ToLower(now), bookMark) {
			t.Errorf("on again: %s answers\n%.400s\nand before\n%.400s", p, now, was)
		}
	}
}
