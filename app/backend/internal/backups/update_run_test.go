package backups

import (
	"archive/zip"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// The first turn of the loop finishes what an update left to do; later turns
// do not make those backups again.
func TestRunFinishesTheUpdateBackupsOnce(t *testing.T) {
	m, _, _, _ := setup(t)
	ctx := context.Background()
	if err := m.AfterStart(ctx); err != nil {
		t.Fatal(err)
	}
	m.Version = "1.2.4"
	for range 2 {
		if err := m.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if kept(t, m, KindUpdate) != 1 || !m.Passed() {
		t.Fatalf("update backups %d, passed %v", kept(t, m, KindUpdate), m.Passed())
	}
}

// builtIn is one database's built-in steps plus extra ones (name: SQL).
func builtIn(t *testing.T, dir string, extra map[string]string) fstest.MapFS {
	t.Helper()
	ms, err := database.EmbeddedMigrations(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := fstest.MapFS{}
	for _, m := range ms {
		out[m.Name] = &fstest.MapFile{Data: []byte(m.SQL)}
	}
	for n, q := range extra {
		out[n] = &fstest.MapFile{Data: []byte(q)}
	}
	return out
}

func write(t *testing.T, s *database.Store, main, events string) {
	t.Helper()
	ctx := t.Context()
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(main); return err }); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteEvents(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(events); return err }); err != nil {
		t.Fatal(err)
	}
}

func rowsIn(t *testing.T, dir, file, table string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(dir, file))+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got sql.NullString
	if err := db.QueryRow("SELECT group_concat(v) FROM " + table).Scan(&got); err != nil {
		t.Fatalf("%s in %s: %v", table, file, err)
	}
	return got.String
}

// HolyArrs stops while the copies of an update are still being made into a
// backup, and the next start is a second update. Each update keeps its own
// way back: main and events from the same moment, with everything written up
// to it.
func TestKilledUpdateBackupThenASecondUpdate(t *testing.T) {
	first := map[string]string{"9001_mark.sql": "CREATE TABLE one(v)"}
	both := map[string]string{"9001_mark.sql": first["9001_mark.sql"], "9002_mark.sql": "CREATE TABLE two(v)"}
	for name, killed := range map[string]func(t *testing.T, m *Manager){
		"before it began": func(*testing.T, *Manager) {},
		"half way": func(t *testing.T, m *Manager) {
			p := filepath.Join(m.backupDir(), fileName(KindPreUpdate, m.now())+".part")
			if err := os.WriteFile(p, []byte("half a zip"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"zip done, copies not removed": func(t *testing.T, m *Manager) {
			raws, _ := filepath.Glob(filepath.Join(m.backupDir(), "*-pre-update-*.db*"))
			saved := map[string][]byte{}
			for _, p := range raws {
				saved[p], _ = os.ReadFile(p)
			}
			if _, err := m.AdoptMigrationCopies(); err != nil {
				t.Fatal(err)
			}
			for p, b := range saved {
				if err := os.WriteFile(p, b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			ctx := t.Context()
			open := func(v string, main, events map[string]string) (*Manager, *database.Store) {
				t.Helper()
				if _, err := CleanLeftovers(dir); err != nil {
					t.Fatal(err)
				}
				s, err := database.Open(dir, database.Options{
					MainMigrations:   builtIn(t, "migrations/main", main),
					EventsMigrations: builtIn(t, "migrations/events", events)})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = s.Close() })
				m := &Manager{Store: s, Dir: dir, Version: v}
				if err := m.Began(ctx); err != nil {
					t.Fatal(err)
				}
				return m, s
			}
			m, s := open("1.0.0", nil, nil)
			if err := m.Run(ctx); err != nil {
				t.Fatal(err)
			}
			write(t, s, "CREATE TABLE seen(v); INSERT INTO seen VALUES ('a')", "CREATE TABLE seen(v); INSERT INTO seen VALUES ('a')")
			_ = s.Close()

			// The first update changes both databases and serves for a while.
			m, s = open("1.1.0", first, first)
			write(t, s, "INSERT INTO seen VALUES ('b')", "INSERT INTO seen VALUES ('b')")
			killed(t, m)
			_ = s.Close()

			// The second one changes main only.
			m, s = open("1.2.0", both, first)
			write(t, s, "INSERT INTO seen VALUES ('c')", "INSERT INTO seen VALUES ('c')")
			if err := m.Run(ctx); err != nil {
				t.Fatal(err)
			}
			_ = s.Close()

			if raws, _ := filepath.Glob(filepath.Join(dir, "backups", "*.db*")); len(raws) != 0 {
				t.Fatalf("copies left: %v", raws)
			}
			all, err := m.List()
			if err != nil {
				t.Fatal(err)
			}
			want := map[int]string{}
			for _, b := range all {
				if b.Kind != KindPreUpdate {
					continue
				}
				out := t.TempDir()
				unzipTo(t, b.Path, out)
				meta, _ := readMeta(b.Path)
				got := "main " + rowsIn(t, out, database.MainFile, "seen")
				if fileExists(filepath.Join(out, database.EventsFile)) {
					got += ", events " + rowsIn(t, out, database.EventsFile, "seen")
				}
				want[meta.SchemaMain] = b.FromVersion + " to " + b.ToVersion + ": " + got
			}
			sm, _ := database.SchemaVersions()
			if want[sm] != "1.0.0 to 1.1.0: main a, events a" || want[9001] != "1.1.0 to 1.2.0: main a,b" {
				t.Fatalf("ways back %v", want)
			}
			if n := kept(t, m, KindUpdate); n != 1 {
				t.Fatalf("update backups %d", n)
			}
		})
	}
}

func unzipTo(t *testing.T, z, dir string) {
	t.Helper()
	r, err := zip.OpenReader(z)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := os.CopyFS(dir, r); err != nil {
		t.Fatal(err)
	}
}

// An update that fails at its first step leaves its copy behind. The older
// build then runs on the same data, so the next try takes a new copy.
func TestCopyFromAFailedUpdateIsNotReusedOnceTheAppRan(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	open := func(extra map[string]string) (*database.Store, error) {
		return database.Open(dir, database.Options{MainMigrations: builtIn(t, "migrations/main", extra)})
	}
	s, err := open(nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := open(map[string]string{"9001_bad.sql": "INSERT INTO nope VALUES (1)"}); err == nil {
		t.Fatal("the bad update ran")
	}
	if s, err = open(nil); err != nil {
		t.Fatal(err)
	}
	if err := (&Manager{Store: s, Dir: dir, Version: "1.0.0"}).Began(ctx); err != nil {
		t.Fatal(err)
	}
	write(t, s, "CREATE TABLE seen(v); INSERT INTO seen VALUES ('later')", "SELECT 1")
	_ = s.Close()
	if s, err = open(map[string]string{"9001_good.sql": "CREATE TABLE good(v)"}); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := s.CheckedUpdateCopies()
	if len(got) != 1 {
		t.Fatalf("copies %v", got)
	}
	if v := rowsIn(t, filepath.Dir(got[0]), filepath.Base(got[0]), "seen"); v != "later" {
		t.Fatalf("the copy holds %q", v)
	}
}

// The app serves while these backups are made, so they never fill its disk.
// The copy stays as it is and everything is made once there is room.
func TestRunWaitsForRoom(t *testing.T) {
	m, s, _, _ := setup(t)
	ctx := t.Context()
	if err := m.Run(ctx); err != nil {
		t.Fatal(err)
	}
	src, _, err := s.Snapshot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw := filepath.Join(m.backupDir(), "main-pre-update-0001-to-0002-20261023T030000.000Z.db")
	if err := os.Rename(src, raw); err != nil {
		t.Fatal(err)
	}
	m = &Manager{Store: s, Dir: m.Dir, Version: "1.2.4", FreeSpace: func(string) int64 { return 1024 }}
	if err := m.Run(ctx); err == nil {
		t.Fatal("no error without room")
	}
	if _, _, last, _ := m.State(ctx); !strings.Contains(last, "Not enough free space") {
		t.Fatalf("health is told %q", last)
	}
	if !fileExists(raw) || kept(t, m, KindPreUpdate)+kept(t, m, KindUpdate) != 0 {
		t.Fatal("the copy should wait as it is")
	}
	m.FreeSpace = nil
	if err := m.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if fileExists(raw) || kept(t, m, KindPreUpdate) != 1 || kept(t, m, KindUpdate) != 1 {
		t.Fatal("not made once there was room")
	}
}
