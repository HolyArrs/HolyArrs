package discover

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// A plugin with a folder grant learns the file linked to a track (path
// inside its folder, size); nobody else does, and a file outside its
// folders stays hidden.
func TestAddPluginTrackFiles(t *testing.T) {
	t.Parallel()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	lib := t.TempDir()
	if err := os.MkdirAll(filepath.Join(lib, "Artist", "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	const rel = "Artist/Album/01 One.flac"
	if err := os.WriteFile(filepath.Join(lib, filepath.FromSlash(rel)), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts, by := database.FormatTime(time.Now().UTC()), `{"kind":"system"}`
	var fid int64
	err = s.Write(context.Background(), func(tx *sql.Tx) error {
		ex := func(q string, args ...any) int64 {
			res, err := tx.Exec(q, args...)
			if err != nil {
				t.Fatalf("%s: %v", q, err)
			}
			id, _ := res.LastInsertId()
			return id
		}
		lf := ex(`INSERT INTO library_folders (created_at, created_by, updated_at, updated_by, path, kind, label, health, same_disk_as) VALUES (?, ?, ?, ?, ?, 'music', 'Music', 'ok', '[]')`, ts, by, ts, by, lib)
		var rules int64
		if err := tx.QueryRow("SELECT min(id) FROM pick_rules").Scan(&rules); err != nil {
			return err
		}
		title := ex(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, source_ids, metadata_source, why_added, state)
			VALUES (?, ?, ?, ?, 'artist', 'Artist', 'Artist', '{}', 'tmdb', 'by_hand', 'active')`, ts, by, ts, by)
		ver := ex(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main) VALUES (?, ?, ?, ?, ?, 'Main', ?, ?, 'Artist', 1)`, ts, by, ts, by, title, rules, lf)
		fid = ex(`INSERT INTO files (created_at, created_by, updated_at, updated_by, slot_ids, version_id, relative_path, size, added_at, origin, placed_by, state) VALUES (?, ?, ?, ?, '[]', ?, ?, 1234, ?, 'imported', 'copy', 'present')`,
			ts, by, ts, by, ver, rel, ts)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	plugin := webserver.Caller{Via: "plugin", PluginID: "checks"}
	cases := []struct {
		name    string
		who     *webserver.Caller
		granted []string
		want    string
	}{
		{"plugin with the library folder", &plugin, []string{lib}, rel},
		{"plugin with a parent folder", &plugin, []string{filepath.Dir(lib)}, filepath.Base(lib) + "/" + rel},
		{"plugin with another folder", &plugin, []string{t.TempDir()}, ""},
		{"plugin with no folder", &plugin, nil, ""},
		{"person", &webserver.Caller{Via: "session"}, []string{lib}, ""},
		{"no caller", nil, []string{lib}, ""},
	}
	for _, c := range cases {
		ctx := context.Background()
		if c.who != nil {
			ctx = webserver.ContextWith(ctx, *c.who)
		}
		sl := map[int64][]shows.EpisodeSlot{1: {{FileID: &fid}, {}}}
		AddPluginTrackFiles(ctx, s.Read(), sl, func(string) []string { return c.granted })
		f := sl[1][0].File
		switch {
		case c.want == "" && f != nil:
			t.Errorf("%s: got a file %+v; want none", c.name, f)
		case c.want != "" && (f == nil || f.RelativePath != c.want || f.Size != 1234):
			t.Errorf("%s: got %+v; want %s, 1234", c.name, f, c.want)
		}
		if sl[1][1].File != nil {
			t.Errorf("%s: an empty slot got a file", c.name)
		}
	}
}
