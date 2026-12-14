//go:build linux

package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeMounts gives every open file mount ID 7 and returns a setter for the
// mount table.
func fakeMounts(t *testing.T) func(point, fstype, source, root string) {
	t.Helper()
	proc := t.TempDir()
	os.Mkdir(filepath.Join(proc, "fdinfo"), 0o700)
	for fd := range 1024 {
		if err := os.WriteFile(fmt.Sprintf("%s/fdinfo/%d", proc, fd), []byte("pos:\t0\nmnt_id:\t7\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := procRoot
	procRoot = proc
	t.Cleanup(func() { procRoot = old })
	return func(point, fstype, source, root string) {
		line := fmt.Sprintf("1 0 0:1 / / rw - overlay overlay rw\n7 1 0:59 %s %s rw,nosuid shared:1 - %s %s rw\n", root, point, fstype, source)
		if err := os.WriteFile(proc+"/mountinfo", []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Unraid's mover gives a user-share folder a new inode (#2165): the folder
// stays approved only while the very same mount is at its path.
func TestOpenFolderNewInodeSameMount(t *testing.T) {
	set := fakeMounts(t)
	dir := filepath.Join(t.TempDir(), "my downloads")
	os.Mkdir(dir, 0o700)
	dev, ino, err := folderID(dir)
	if err != nil {
		t.Fatal(err)
	}
	point := filepath.Dir(dir) + `/my\040downloads`
	const root = "/downloads/slskd/complete"
	set(point, "fuse.shfs", "shfs", root)
	f, err := openFolder(dir, dev, ino, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	mount := mountOf(f, dir)
	f.Close()
	if mount != "fuse.shfs shfs "+root {
		t.Fatalf("mount = %q", mount)
	}
	moved := ino + 1
	if f, err = openFolder(dir, dev, moved, mount, nil); err != nil {
		t.Fatalf("same mount, new inode: %v", err)
	}
	f.Close()

	refused := func(what string, d, i uint64, m string) {
		t.Helper()
		if f, err := openFolder(dir, d, i, m, nil); err == nil {
			f.Close()
			t.Errorf("%s was accepted", what)
		}
	}
	refused("a grant without a mount", dev, moved, "")
	refused("another device without a mount", dev+1, ino, "")
	if f, err = openFolder(dir, dev+1, ino, mount, nil); err != nil {
		t.Fatalf("same mount, new device after a restart: %v", err)
	}
	f.Close()
	for what, m := range map[string][4]string{
		"another host folder":         {point, "fuse.shfs", "shfs", "/private"},
		"a sibling host folder":       {point, "fuse.shfs", "shfs", root + "2"},
		"another source":              {point, "fuse.shfs", "other", root},
		"another filesystem":          {point, "fuse.mergerfs", "shfs", root},
		"a removed folder":            {point, "fuse.shfs", "shfs", root + "//deleted"},
		"a folder inside the mount":   {filepath.Dir(dir), "fuse.shfs", "shfs", root},
		"a disk filesystem":           {point, "xfs", "/dev/md1", root},
		"another FUSE filesystem":     {point, "fuse.rclone", "shfs", root},
		"nothing mounted at the path": {"/elsewhere", "fuse.shfs", "shfs", root},
	} {
		set(m[0], m[1], m[2], m[3])
		refused(what, dev, moved, mount)
	}
	// Even a matching mount table never lets a link through.
	set(point, "fuse.shfs", "shfs", root)
	os.Rename(dir, dir+".old")
	os.Symlink(dir+".old", dir)
	refused("a link", dev, ino, mount)
}

// A plugin that can write above the mounted folder could have renamed
// another one into its place, so then only the inode counts.
func TestWritableAbove(t *testing.T) {
	proc := t.TempDir()
	old := procRoot
	procRoot = proc
	t.Cleanup(func() { procRoot = old })
	table := "1 0 0:1 / / rw - overlay overlay rw\n" +
		"7 1 0:59 /data/downloads /downloads rw - fuse.shfs shfs rw\n" +
		"11 1 8:2 /data /mnt/disk1data rw - xfs /dev/md1 rw\n" +
		"12 1 0:70 /inner /set rw - zfs cache/data rw\n" +
		"8 1 0:59 /data /data rw - fuse.shfs shfs rw\n" +
		"9 1 0:59 /media /media rw - fuse.shfs shfs rw\n" +
		"10 1 8:1 / /disk rw - xfs /dev/sda1 rw\n"
	if err := os.WriteFile(proc+"/mountinfo", []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	const mount = "fuse.shfs shfs /data/downloads"
	for w, want := range map[string]bool{
		"/data":             true,  // its parent, by another mount
		"/downloads":        false, // the folder itself
		"/downloads/inner":  false,
		"/data/downloads2":  false,
		"/mnt/disk1data":    true, // the same folder on a disk under the pool
		"/set":              true, // a dataset of its own, whose paths start lower
		"/data/other":       false,
		"/media":            false,
		"/disk":             true, // another filesystem may lie under the pool
		"/config/elsewhere": true,
	} {
		if got := writableAbove(mount, []string{w}); got != want {
			t.Errorf("write access to %s: %v, want %v", w, got, want)
		}
	}
}

func TestMountOfWholeFilesystem(t *testing.T) {
	set := fakeMounts(t)
	dir := t.TempDir()
	set(dir, "fuse.mergerfs", "pool", "/")
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if m := mountOf(f, dir); m != "" {
		t.Errorf("a whole filesystem names no folder, got %q", m)
	}
}

func TestSetGrantMountsOnlyFillsTheSameGrant(t *testing.T) {
	sha := strings.Repeat("a", 64)
	s := &Store{dir: t.TempDir()}
	st, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	st.Plugins["p"] = &Installed{ID: "p", Version: "1.0.0", SHA256: sha, Dir: versionDir("1.0.0", sha), Approval: &Approval{Grants: map[string]FolderGrant{
		"same":    {Path: "/a", Dev: 1, Ino: 2},
		"chosen":  {Path: "/new", Dev: 1, Ino: 3},
		"already": {Path: "/c", Dev: 1, Ino: 4, Mount: "kept"},
	}}}
	if err := s.save(st); err != nil {
		t.Fatal(err)
	}
	err = s.SetGrantMounts("p", map[string]FolderGrant{
		"same":    {Path: "/a", Dev: 1, Ino: 2, Mount: "m"},
		"chosen":  {Path: "/old", Dev: 1, Ino: 9, Mount: "m"},
		"already": {Path: "/c", Dev: 1, Ino: 4, Mount: "m"},
		"gone":    {Path: "/d", Mount: "m"},
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err = s.Load()
	if err != nil {
		t.Fatal(err)
	}
	g := st.Plugins["p"].Approval.Grants
	if g["same"].Mount != "m" || g["chosen"].Mount != "" || g["already"].Mount != "kept" || len(g) != 3 {
		t.Errorf("grants = %+v", g)
	}
}

// Once a plugin may write above a folder, its mount is forgotten for good.
func TestForgetMountsUnderWriter(t *testing.T) {
	proc := t.TempDir()
	old := procRoot
	procRoot = proc
	t.Cleanup(func() { procRoot = old })
	table := "8 1 0:59 /data /data rw - fuse.shfs shfs rw\n"
	if err := os.WriteFile(proc+"/mountinfo", []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	e := &Engine{store: &Store{dir: t.TempDir()}}
	st, err := e.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 64)
	entry := func(id string, g FolderGrant) {
		st.Plugins[id] = &Installed{ID: id, Version: "1.0.0", SHA256: sha, Dir: versionDir("1.0.0", sha),
			Approval: &Approval{Grants: map[string]FolderGrant{"f": g}}}
	}
	entry("reader", FolderGrant{Path: "/downloads", Mode: FolderRead, Mount: "fuse.shfs shfs /data/downloads"})
	entry("other", FolderGrant{Path: "/films", Mode: FolderRead, Mount: "fuse.shfs shfs /films"})
	entry("writer", FolderGrant{Path: "/data", Mode: FolderReadWrite})
	if err := e.store.save(st); err != nil {
		t.Fatal(err)
	}
	if err := e.forgetMounts(); err != nil {
		t.Fatal(err)
	}
	if st, err = e.store.Load(); err != nil {
		t.Fatal(err)
	}
	if m := st.Plugins["reader"].Approval.Grants["f"].Mount; m != "" {
		t.Errorf("kept %q under a writer", m)
	}
	if st.Plugins["other"].Approval.Grants["f"].Mount == "" {
		t.Error("dropped a mount no plugin writes above")
	}
}
