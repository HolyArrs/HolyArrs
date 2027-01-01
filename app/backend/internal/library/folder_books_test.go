package library

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// anyRules is the id of some Pick rules that judge video.
func anyRules(t *testing.T, s *database.Store) *int64 {
	t.Helper()
	var id int64
	if err := s.Read().QueryRow(`SELECT id FROM pick_rules WHERE kinds LIKE '%"movie"%' ORDER BY id LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return &id
}

// A books folder is checked like any other when it is added, and takes
// nothing that is only for video or music.
func TestBooksFolder(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	s := open(t)
	ctx := context.Background()
	svc := &Service{Store: s}
	dir, video := filepath.Join(t.TempDir(), "books"), anyRules(t, s)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := AddFolder(ctx, s, FolderInput{Path: dir, Kind: "audiobook"}, nil, domain.System); !errors.Is(err, ErrFolderKind) || !strings.Contains(err.Error(), "book") {
		t.Fatalf("another kind: %v", err)
	}
	if _, err := AddFolder(ctx, s, FolderInput{Path: filepath.Join(dir, "gone"), Kind: "book"}, nil, domain.System); !errors.Is(err, ErrFolderAbsent) {
		t.Fatalf("a path that is not there: %v", err)
	}
	if _, err := AddFolder(ctx, s, FolderInput{Path: dir, Kind: "book", DefaultPickRules: video}, nil, domain.System); !errors.Is(err, ErrNoRulesForKind) {
		t.Fatalf("video Pick rules: %v", err)
	}
	if _, err := AddFolder(ctx, s, FolderInput{Path: dir, Kind: "book", NewTitleAudio: []string{"it"}}, nil, domain.System); !errors.Is(err, ErrCopyChoice) {
		t.Fatalf("audio languages: %v", err)
	}
	lf, err := AddFolder(ctx, s, FolderInput{Path: dir, Kind: "book", Label: "Books", Flat: true, NewTitleTags: []string{"calibre"}}, nil, domain.System)
	if err != nil || lf.Health != "ok" || lf.HealthCheckedAt == nil || lf.Flat || len(lf.NewTitleTags) != 1 {
		t.Fatalf("added %+v %v", lf, err)
	}
	if _, err := AddFolder(ctx, s, FolderInput{Path: filepath.Dir(dir), Kind: "movie"}, nil, domain.System); !errors.Is(err, ErrFolderTaken) {
		t.Fatalf("a movie folder around it: %v", err)
	}
	if _, err := UpdateFolder(ctx, s, lf.ID, FolderChange{DefaultPickRules: video}, domain.System); !errors.Is(err, ErrNoRulesForKind) {
		t.Fatalf("video Pick rules on an edit: %v", err)
	}
	if _, err := folderRecipe("book", mediafiles.ProcessRecipe{KeepAudio: true}); !errors.Is(err, ErrCopyChoice) {
		t.Fatalf("audio tracks dropped after import: %v", err)
	}

	// Nothing reads books yet, so their folder is never read as movies.
	if _, err := svc.ScanFolder(ctx, lf.ID, "", domain.System); !errors.Is(err, ErrBookImport) {
		t.Fatalf("scan: %v", err)
	}
	choice := []AdoptChoice{{Folder: "Some Author", TMDB: "1"}}
	if _, err := svc.AdoptLater(ctx, lf.ID, choice, false, domain.System); !errors.Is(err, ErrBookImport) {
		t.Fatalf("bring in: %v", err)
	}
	if _, err := svc.Adopt(ctx, lf.ID, choice, domain.System); !errors.Is(err, ErrBookImport) {
		t.Fatalf("bring in now: %v", err)
	}
	name, ids := "All", []int64{lf.ID}
	if _, err := AddStorageGroup(ctx, s, StorageGroupInput{Name: &name, FolderIDs: &ids}, domain.System); !errors.Is(err, ErrGroupFolder) {
		t.Fatalf("storage group: %v", err)
	}
	if _, err := CheckVersionFolder(ctx, s.Read(), lf.ID, "movie", nil); !errors.Is(err, ErrNotMovieFolder) {
		t.Fatalf("a movie in it: %v", err)
	}
	if _, err := CheckVersionFolder(ctx, s.Read(), lf.ID, "book", nil); err != nil {
		t.Fatalf("a book in it: %v", err)
	}
	films, err := AddFolder(ctx, s, FolderInput{Path: t.TempDir(), Kind: "movie"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CheckVersionFolder(ctx, s.Read(), films.ID, "book", nil); !errors.Is(err, ErrNotBookFolder) {
		t.Fatalf("a book in a movie folder: %v", err)
	}
}

// With the books switch off no books folder can be added, and one added while
// it was on is gone from every answer and left exactly as it was, until the
// switch is on again.
func TestBooksFolderHiddenWhileOff(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	s := open(t)
	ctx := context.Background()
	svc, q := folderCheckQueue(t, s, "")
	m := http.NewServeMux()
	(&FolderHandlers{Store: s, DownloadPaths: func(*http.Request) []string { return nil }, Actor: func(*http.Request) domain.Actor { return domain.System }, Fail: WriteError}).Routes(m)
	(&OrganiseHandlers{OrganiseDeps{Store: s, Lib: svc, Queue: q, Fail: WriteError}}).Routes(m)
	call := func(method, path, body string) (int, string) {
		t.Helper()
		rr := httptest.NewRecorder()
		m.ServeHTTP(rr, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rr.Code, rr.Body.String()
	}
	dir, other := t.TempDir(), t.TempDir()
	add := func(path string) (int, string) {
		return call("POST", "/api/v1/library-folders", fmt.Sprintf(`{"path": %q, "kind": "book", "label": "My books"}`, path))
	}
	if code, body := add(dir); code != http.StatusCreated {
		t.Fatalf("add: %d %s", code, body)
	}
	if _, body := call("GET", "/api/v1/library-folders", ""); !strings.Contains(body, "My books") {
		t.Fatalf("not listed while on: %s", body)
	}
	if err := os.WriteFile(filepath.Join(dir, "book.epub"), []byte("words"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker, err := mediafiles.FolderMarker(ctx, s.Read(), 1)
	if err != nil || marker == "" {
		t.Fatalf("marker %q %v", marker, err)
	}
	if err := os.Rename(filepath.Join(dir, marker), filepath.Join(other, marker)); err != nil {
		t.Fatal(err)
	}
	// An old time shows any write to the row or the folder below.
	was := storedFolder(t, s, 1)
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOLYARRS_FLAGS", "")
	if code, body := add(other); code != http.StatusBadRequest || strings.Contains(body, "book") {
		t.Fatalf("add while off: %d %s", code, body)
	}
	if code, body := call("GET", "/api/v1/library-folders", ""); code != http.StatusOK || strings.TrimSpace(body) != `{"library_folders":[]}` {
		t.Fatalf("listed while off: %d %s", code, body)
	}
	for _, c := range [][3]string{
		{"PUT", "", `{"label": "Mine"}`}, {"PUT", "/path", fmt.Sprintf(`{"path": %q}`, other)}, {"POST", "/check", ""},
		{"GET", "/tidy", ""}, {"POST", "/tidy", `{"hash": "x"}`}, {"POST", "/tidy/undo", ""},
		{"POST", "/scan", ""}, {"POST", "/adopt", `{"folders": [{"folder": "a", "tmdb_id": "1"}]}`},
		{"GET", "/disk-check", ""}, {"POST", "/disk-check", `{"missing": [1]}`}, {"DELETE", "", ""},
	} {
		if code, body := call(c[0], "/api/v1/library-folders/1"+c[1], c[2]); code != http.StatusNotFound {
			t.Errorf("%s %s while off: %d %s", c[0], c[1], code, body)
		}
	}
	if err := svc.MarkFolders(ctx); err != nil {
		t.Fatal(err)
	}
	runFolderCheck(t, s, q, map[string]any{"by_hand": true})
	if _, err := svc.Rescan(ctx, domain.System); err != nil {
		t.Fatal(err)
	}
	if got := storedFolder(t, s, 1); !reflect.DeepEqual(got, was) {
		t.Fatalf("the row changed while off:\n%+v\n%+v", got, was)
	}
	if got := modTime(t, dir); !got.Equal(old) {
		t.Fatalf("the folder was written to while off: %v", got)
	}
	// The path is still taken, so nothing else can move into the hidden folder.
	if _, err := AddFolder(ctx, s, FolderInput{Path: dir, Kind: "movie"}, nil, domain.System); !errors.Is(err, ErrFolderTaken) {
		t.Fatalf("a movie folder on the same path: %v", err)
	}

	if err := os.Rename(filepath.Join(other, marker), filepath.Join(dir, marker)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOLYARRS_FLAGS", "books")
	if _, body := call("GET", "/api/v1/library-folders", ""); !strings.Contains(body, "My books") {
		t.Fatalf("not back when on again: %s", body)
	}
	if code, body := call("POST", "/api/v1/library-folders/1/check", ""); code != http.StatusOK || !strings.Contains(body, `"health":"ok"`) {
		t.Fatalf("check when on again: %d %s", code, body)
	}
}
