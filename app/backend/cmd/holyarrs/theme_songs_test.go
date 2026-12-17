package main

import (
	"bytes"
	"context"
	"database/sql"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func themeSongServer(t *testing.T) *httptest.Server {
	t.Helper()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	q := jobs.New(s, jobs.Options{Workers: 1, PollInterval: 5 * time.Millisecond})
	lib := &library.Service{Store: s, Queue: q, Themes: &library.ThemeSongs{Store: s, Queue: q}}
	srv := httptest.NewServer(buildHandlers(services{Store: s, Queue: q, Library: lib, Metadata: metadata.Lab(), Version: "test"}).Handler())
	t.Cleanup(srv.Close)
	return srv
}

var themeSongRoutes = [][2]string{
	{"GET", "/api/v1/settings/theme-songs"},
	{"PUT", "/api/v1/settings/theme-songs"},
	{"GET", "/api/v1/titles/1/theme-song"},
	{"POST", "/api/v1/titles/1/theme-song"},
	{"POST", "/api/v1/titles/1/theme-song/choose"},
	{"GET", "/api/v1/titles/1/theme-song/candidates/c1/preview"},
	{"PUT", "/api/v1/titles/1/theme-song/file"},
	{"POST", "/api/v1/theme-songs/fill"},
}

// The theme song routes exist only while the theme_songs switch is on;
// while it is held back none of them is there.
func TestThemeSongRoutesFollowTheSwitch(t *testing.T) {
	srv := themeSongServer(t)
	resp, err := http.Get(srv.URL + "/api/v1/settings/theme-songs")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("switch on: %d", resp.StatusCode)
	}
	req, _ := http.NewRequest("PUT", srv.URL+"/api/v1/settings/theme-songs", strings.NewReader(`{"movies": true}`))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save: %d", resp.StatusCode)
	}
	t.Setenv("HOLYARRS_FLAGS", "")
	held := themeSongServer(t)
	for _, r := range themeSongRoutes {
		req, _ := http.NewRequest(r[0], held.URL+r[1], strings.NewReader(`{}`))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s %s while held: %d", r[0], r[1], resp.StatusCode)
		}
	}
}

// themeMP3 is a valid MP3 of about size bytes: MPEG-1 Layer III frames at
// 128 kb/s and 44.1 kHz, 417 bytes each.
func themeMP3(size int) []byte {
	frame := make([]byte, 417)
	frame[0], frame[1], frame[2], frame[3] = 0xff, 0xfb, 0x90, 0x00
	out := make([]byte, 0, size+len(frame))
	for len(out) < size {
		out = append(out, frame...)
	}
	return out
}

// A theme song file larger than the app-wide body limit reaches its own
// handler through the whole served chain (routes, with limitBodies), which
// keeps its own 20 MB limit to the byte; the routes beside it keep the
// app-wide limit.
func TestThemeSongFileThroughTheBodyLimit(t *testing.T) {
	ctx := context.Background()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	q := jobs.New(s, jobs.Options{Workers: 1, PollInterval: 5 * time.Millisecond})
	lib := &library.Service{Store: s, Queue: q, Themes: &library.ThemeSongs{Store: s, Queue: q}}
	srv := httptest.NewServer(routes(buildHandlers(services{Store: s, Queue: q, Library: lib, Metadata: metadata.Lab(), Version: "test"}), config{}))
	t.Cleanup(srv.Close)
	yes := true
	if _, err := library.SaveThemeSongSettings(ctx, s, library.ThemeSongChange{Movies: &yes}, domain.System); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dirs := []string{"Sample Movie (2001)", "Sample Movie Two (2002)"}
	var ids []int64
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		now := database.FormatTime(time.Now().UTC())
		r, err := tx.Exec(`INSERT INTO library_folders (kind, label, path, look_only, created_at, created_by, updated_at, updated_by)
			VALUES ('movie', 'Movies', ?, 0, ?, '{"kind":"system"}', ?, '{"kind":"system"}')`, root, now, now)
		if err != nil {
			return err
		}
		folder, _ := r.LastInsertId()
		var pick int64
		if err := tx.QueryRow(`SELECT id FROM pick_rules LIMIT 1`).Scan(&pick); err != nil {
			return err
		}
		for i, d := range dirs {
			r, err := tx.Exec(`INSERT INTO titles (kind, name, sort_name, year, state, metadata_source, why_added, new_parts_policy, pack_window, status, source_ids, aliases, genres, people, created_at, created_by, updated_at, updated_by)
				VALUES ('movie', ?, ?, ?, 'active', 'tmdb', 'by_hand', 'all', 0, 'running', '{}', '[]', '[]', '[]', ?, '{"kind":"system"}', ?, '{"kind":"system"}')`, d, strings.ToLower(d), 2001+i, now, now)
			if err != nil {
				return err
			}
			id, _ := r.LastInsertId()
			ids = append(ids, id)
			if _, err := tx.Exec(`INSERT INTO versions (title_id, label, is_main, four_k, pick_rules_id, library_folder_id, folder_name, shared_folder, created_at, created_by, updated_at, updated_by)
				VALUES (?, 'Main', 1, 0, ?, ?, ?, 0, ?, '{"kind":"system"}', ?, '{"kind":"system"}')`, id, pick, folder, d, now, now); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	send := func(method, path string, body []byte) int {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	put := func(path string, body []byte) int { return send(http.MethodPut, path, body) }
	file := func(id int64) string { return "/api/v1/titles/" + strconv.FormatInt(id, 10) + "/theme-song/file" }

	big := themeMP3(3 << 20)
	if code := put(file(ids[0]), big); code != http.StatusOK {
		t.Fatalf("a 3 MB theme: %d", code)
	}
	if got, err := os.ReadFile(filepath.Join(root, dirs[0], "theme.mp3")); err != nil || !bytes.Equal(got, big) {
		t.Fatalf("saved %d bytes: %v", len(got), err)
	}
	// At the limit the handler reads it all, and refuses it as not MP3.
	if code := put(file(ids[1]), make([]byte, library.ThemeSongFileLimit)); code != http.StatusUnsupportedMediaType {
		t.Fatalf("a body at the limit: %d, want 415", code)
	}
	if code := put(file(ids[1]), make([]byte, library.ThemeSongFileLimit+1)); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("a body one byte over the limit: %d, want 413", code)
	}
	if _, err := os.Stat(filepath.Join(root, dirs[1], "theme.mp3")); !os.IsNotExist(err) {
		t.Fatalf("a refused body left a theme: %v", err)
	}
	title := "/api/v1/titles/" + strconv.FormatInt(ids[1], 10) + "/theme-song"
	for _, r := range [][2]string{
		{http.MethodPost, title},
		{http.MethodPost, title + "/choose"},
		{http.MethodPut, title + "/file/extra"},
		{http.MethodPut, "/api/v1/settings/theme-songs"},
		{http.MethodPost, "/api/v1/theme-songs/fill"},
	} {
		if code := send(r[0], r[1], big); code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s %s with a 3 MB body: %d, want 413", r[0], r[1], code)
		}
	}
	if _, err := os.Stat(filepath.Join(root, dirs[1], "theme.mp3")); !os.IsNotExist(err) {
		t.Fatalf("a refused body left a theme: %v", err)
	}
}
