package library

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// rcloneWorld is a remote "mv:" in an rclone.conf, an alias of a temp
// folder, so the tests read through rclone without a server. They need the
// rclone program on PATH and are skipped without it.
func rcloneWorld(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "movies")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(dir, "rclone.conf")
	if err := os.WriteFile(conf, []byte("[mv]\ntype = alias\nremote = "+src+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UseRcloneConfig(conf); err != nil {
		t.Skip("no rclone program:", err)
	}
	forgetListings()
	return src
}

func forgetListings() {
	listMu.Lock()
	clear(listCache)
	listMu.Unlock()
}

// An rclone folder is look-only and holds no music. A scan finds its movies,
// a second folder of a movie becomes an extra copy, media facts come from
// ranged reads, a remote that went away marks nothing missing, and remove
// with delete files changes nothing on the remote.
func TestRcloneFolder(t *testing.T) {
	src := rcloneWorld(t)
	s := open(t)
	ctx := context.Background()
	if _, err := AddFolder(ctx, s, FolderInput{Path: "remote:mv:", Kind: "music"}, nil, domain.System); err == nil {
		t.Fatal("an rclone music folder was added")
	}
	// Only a plain remote name reaches rclone: no flags, conf overrides or local paths.
	for _, bad := range []string{"remote:--config=/tmp/x:", "remote:mv,remote='/':", "remote:/etc:", "remote:-mv:"} {
		if _, err := AddFolder(ctx, s, FolderInput{Path: bad, Kind: "movie"}, nil, domain.System); err == nil {
			t.Fatalf("%s was added", bad)
		}
	}
	// A remote missing from rclone.conf is refused with rclone's own reason.
	if _, err := AddFolder(ctx, s, FolderInput{Path: "remote:nosuch:", Kind: "movie"}, nil, domain.System); !errors.Is(err, ErrFolderAbsent) || !strings.Contains(err.Error(), `didn't find section in config file ("nosuch")`) {
		t.Fatalf("missing remote: %v", err)
	}
	lf, err := AddFolder(ctx, s, FolderInput{Path: "remote:mv:", Kind: "movie"}, nil, domain.System)
	if err != nil || !lf.LookOnly || lf.Health != "ok" {
		t.Fatalf("folder %+v %v", lf, err)
	}
	off := false
	if _, err := UpdateFolder(ctx, s, lf.ID, FolderChange{LookOnly: &off}, domain.System); !errors.Is(err, mediafiles.ErrLookOnly) {
		t.Fatalf("look-only turned off on an rclone folder: %v", err)
	}
	writeInspectionMP4(t, filepath.Join(src, "Heat (1995)", "Heat.1995.1080p.BluRay.mkv"))
	writeFile(t, filepath.Join(src, "Heat.1995.2160p.REMUX", "Heat.1995.2160p.REMUX.mkv"), "c")
	before := snapshot(t, src)
	forgetListings()

	svc := &Service{Store: s, Metadata: adoptTMDB, Now: func() time.Time { return now }}
	plan, err := PlanAdopt(ctx, s.Read(), adoptTMDB, lf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c := byFolder(plan)["Heat (1995)"]; c.Match == nil || c.Status != "matched" {
		t.Fatalf("scan %+v", plan.Folders)
	}
	res, _ := svc.Adopt(ctx, lf.ID, []AdoptChoice{{Folder: "Heat (1995)", TMDB: "949"}, {Folder: "Heat.1995.2160p.REMUX", TMDB: "949"}}, domain.System)
	id := res[0].TitleID
	if id == 0 || !strings.Contains(res[1].Error, "extra copies") {
		t.Fatalf("adopt %+v", res)
	}
	found := foundByName(t, s, id)
	extra, ok := found["Heat.1995.2160p.REMUX.mkv"]
	if vs := versionsOf(t, s, id); !ok || reasonOf(extra) != "movie_more_than_one" || len(vs) != 1 || extra.VersionID != vs[0].ID {
		t.Fatalf("found %+v versions %+v", found, vs)
	}
	main, err := database.Select[mediafiles.File](ctx, s.Read(), "files", "origin = 'adopted'")
	if err != nil || len(main) != 1 || main[0].MediaInfo["video_codec"] != "hevc" {
		t.Fatalf("adopted file %+v %v", main, err)
	}

	// The remote's folder goes away: a rescan keeps every file present.
	if err := os.Rename(src, src+".gone"); err != nil {
		t.Fatal(err)
	}
	forgetListings()
	if _, err := svc.RescanTitle(ctx, id, domain.System); err != nil {
		t.Fatal(err)
	}
	if gone, _ := database.Select[mediafiles.File](ctx, s.Read(), "files", "state != 'present'"); len(gone) != 0 {
		t.Fatalf("files marked gone while the remote was away: %+v", gone)
	}
	if err := os.Rename(src+".gone", src); err != nil {
		t.Fatal(err)
	}
	forgetListings()

	if _, err := svc.Remove(ctx, id, RemoveChoice{DeleteFiles: true}, true, domain.System); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, src); !maps.Equal(before, after) {
		t.Fatalf("files changed on the remote:\nbefore %v\nafter  %v", before, after)
	}
}

// Ranged reads give the same bytes as the file, across block edges and at
// its end.
func TestRcloneReaderAt(t *testing.T) {
	src := rcloneWorld(t)
	body := make([]byte, rcloneBlock+100)
	for i := range body {
		body[i] = byte(i % 251)
	}
	if err := os.WriteFile(filepath.Join(src, "a.mkv"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	r, size, err := openAt("remote:mv:a.mkv")
	if err != nil || size != int64(len(body)) {
		t.Fatalf("open %d %v", size, err)
	}
	// One file's size is asked for alone: listing its folder would list the whole remote.
	listMu.Lock()
	listed := len(listCache)
	listMu.Unlock()
	if listed != 0 {
		t.Fatalf("a stat listed %d folders", listed)
	}
	b := make([]byte, 200)
	if n, err := r.ReadAt(b, rcloneBlock-100); n != 200 || err != nil || string(b) != string(body[rcloneBlock-100:rcloneBlock+100]) {
		t.Fatalf("across blocks: %d %v", n, err)
	}
	if n, err := r.ReadAt(b, int64(len(body))-50); n != 50 || err != io.EOF || string(b[:50]) != string(body[len(body)-50:]) {
		t.Fatalf("at the end: %d %v", n, err)
	}
	if _, err := folderStat("remote:mv:missing.mkv"); !os.IsNotExist(err) {
		t.Fatalf("missing file: %v", err)
	}
}

// Listings older than rcloneListKeep are dropped when a new tree comes in.
func TestRcloneListingsExpire(t *testing.T) {
	src := rcloneWorld(t)
	writeFile(t, filepath.Join(src, "A", "a.mkv"), "a")
	listMu.Lock()
	listCache["gone:old"] = listing{at: time.Now().Add(-rcloneListKeep)}
	listMu.Unlock()
	if _, err := folderReadDir("remote:mv:"); err != nil {
		t.Fatal(err)
	}
	listMu.Lock()
	_, kept := listCache["gone:old"]
	_, listed := listCache["mv:A"]
	listMu.Unlock()
	if kept || !listed {
		t.Fatalf("old kept %v, new listed %v", kept, listed)
	}
}
