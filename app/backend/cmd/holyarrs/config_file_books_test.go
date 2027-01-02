package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	setupmod "github.com/HolyArrs/holyarrs/app/backend/internal/setup"
)

func TestConfigFileBooksSetsUpIdempotentAndCheckConfig(t *testing.T) {
	clearEnvSetupVars(t)
	t.Setenv("HOLYARRS_FLAGS", "books")
	k := envSetupKey()
	t.Setenv("TEST_API_KEY", k)
	t.Setenv(accounts.EnvOwnerName, "river")
	t.Setenv(accounts.EnvOwnerPassword, envSetupFile(t, "a long enough phrase\n"))
	t.Setenv(accounts.EnvAPIKey, envSetupFile(t, k+"\n"))
	t.Setenv("TEST_QBIT_PASS_BOOKS", "qbit-books-secret")
	dir := t.TempDir()
	booksDir := filepath.ToSlash(t.TempDir())
	file := filepath.Join(t.TempDir(), "books-config.yaml")
	t.Setenv(setupmod.EnvConfigFile, file)

	body := `version: 1
parts:
  movies: true
  music: false
  books: true
library_folders:
  - path: ` + booksDir + `
    kind: book
    label: Bookshelf
pick_rules:
  - name: Custom Ebooks
    kinds: ["ebook"]
    body:
      steps:
        - {quality: epub, allowed: true}
        - {quality: azw3, allowed: true}
      good_enough_at: epub
      protocol: {prefer: either}
      order: quality_then_points
      proper_policy: {mode: take_any}
  - name: Custom Audiobooks
    kinds: ["audiobook"]
    body:
      steps:
        - {quality: audio_high, allowed: true}
        - {quality: audio_mid, allowed: true}
      good_enough_at: audio_high
      protocol: {prefer: either}
      order: quality_then_points
      proper_policy: {mode: take_any}
downloaders:
  - name: qbit-books
    kind: qbittorrent
    url: http://127.0.0.1:1
    username: admin
    secret: {from_env: TEST_QBIT_PASS_BOOKS}
    allow_local_network: true
    category_books: books
    category_after_import_books: books-seeded
sources:
  - name: book-feed
    format: torznab
    url: http://127.0.0.1:1/api
    api_key: {from_file: ` + filepath.ToSlash(envSetupFile(t, "book-source-key\n")) + `}
    allow_local_network: true
    kinds: ["book"]
    categories:
      ebook: [7020]
      audiobook: [3030]
settings:
  naming:
    book_series_folders: true
    book_folder_pattern: "{book_title}"
  asks:
    books_per_week: 3
    book_library_folder_id: {id_of_folder: ` + booksDir + `}
    ebook_pick_rules_id: {id_of_pick_rules: Custom Ebooks}
    audiobook_pick_rules_id: {id_of_pick_rules: Custom Audiobooks}
  search:
    missing_search_books: false
`
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	// check-config accepts the valid books config file.
	var out, errBuf bytes.Buffer
	if code := checkConfigCmd([]string{"-file", file}, &out, &errBuf); code != 0 {
		t.Fatalf("check-config valid failed (%d): out=%q err=%q", code, out.String(), errBuf.String())
	}

	verify := func(get func(string) string) {
		if got := get("/api/v1/auth/state"); strings.Contains(got, `"setup_open":true`) {
			t.Errorf("wizard still open: %s", got)
		}
		if got := get("/api/v1/parts"); !strings.Contains(got, `"books":true`) || !strings.Contains(got, `"part":"music","name":"Music","on":false`) {
			t.Errorf("parts mismatch: %s", got)
		}
		if got := get("/api/v1/library-folders"); !strings.Contains(got, `"kind":"book"`) || !strings.Contains(got, `"label":"Bookshelf"`) {
			t.Errorf("library-folders mismatch: %s", got)
		}
		if got := get("/api/v1/pick-rules"); !strings.Contains(got, `"Custom Ebooks"`) || !strings.Contains(got, `"Custom Audiobooks"`) {
			t.Errorf("pick-rules mismatch: %s", got)
		}
		if got := get("/api/v1/downloaders"); !strings.Contains(got, `"category_books":"books"`) || !strings.Contains(got, `"category_after_import_books":"books-seeded"`) {
			t.Errorf("downloaders mismatch: %s", got)
		}
		if got := get("/api/v1/sources"); !strings.Contains(got, `"name":"book-feed"`) || !strings.Contains(got, `7020`) || !strings.Contains(got, `3030`) {
			t.Errorf("sources mismatch: %s", got)
		}
		if got := get("/api/v1/settings/naming"); !strings.Contains(got, `"book_series_folders":true`) || !strings.Contains(got, `"book_folder_pattern":"{book_title}"`) {
			t.Errorf("naming mismatch: %s", got)
		}
		if got := get("/api/v1/settings/asks"); !strings.Contains(got, `"books_per_week":3`) || !strings.Contains(got, `"book_library_folder_id":1`) {
			t.Errorf("asks mismatch: %s", got)
		}
		if got := get("/api/v1/settings/search"); !strings.Contains(got, `"missing_search_books":false`) {
			t.Errorf("search mismatch: %s", got)
		}
	}

	first := startWithConfig(t, dir, verify)
	if !strings.Contains(first, "0 failed") {
		t.Fatalf("first start had failures: %s", first)
	}
	second := startWithConfig(t, dir, verify)
	if !strings.Contains(second, "0 added, 0 changed, ") || !strings.Contains(second, "0 failed") {
		t.Fatalf("second start was not idempotent: %s", second)
	}

	// check-config names wrong books values.
	badCases := []struct {
		name string
		yaml string
		want string
	}{
		{"bad folder kind", "version: 1\nlibrary_folders:\n  - path: /books\n    kind: books\n", "unknown kind"},
		{"mixed pick rules", "version: 1\npick_rules:\n  - name: Mixed\n    kinds: [\"ebook\", \"movie\"]\n", "stand alone"},
		{"bad book part pattern", "version: 1\nsettings:\n  naming:\n    book_part_pattern: \"{book_title}\"\n", "book part pattern"},
		{"bad books per week", "version: 1\nsettings:\n  asks:\n    books_per_week: -2\n", "books_per_week"},
		{"bad part bool", "version: 1\nparts:\n  books: \"yes\"\n", "parts.books"},
	}
	for _, tc := range badCases {
		p := filepath.Join(t.TempDir(), "bad.yaml")
		if err := os.WriteFile(p, []byte(tc.yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errBuf.Reset()
		code := checkConfigCmd([]string{"-file", p}, &out, &errBuf)
		if code == 0 || !strings.Contains(errBuf.String(), tc.want) {
			t.Errorf("%s: code=%d stderr=%q want %q", tc.name, code, errBuf.String(), tc.want)
		}
	}

	// With books switch off, check-config refuses the books config file.
	t.Setenv("HOLYARRS_FLAGS", "")
	out.Reset()
	errBuf.Reset()
	if code := checkConfigCmd([]string{"-file", file}, &out, &errBuf); code == 0 {
		t.Fatalf("expected check-config to refuse books config with switch off, got exit 0: %s", out.String())
	}
}
