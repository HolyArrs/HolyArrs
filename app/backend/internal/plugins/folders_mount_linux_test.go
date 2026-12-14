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
	f, err := openFolder(dir, dev, ino, "")
	if err != nil {
		t.Fatal(err)
	}
	mount := mountOf(f, dir)
	f.Close()
	if mount != "fuse.shfs shfs "+root {
		t.Fatalf("mount = %q", mount)
	}
	moved := ino + 1
	if f, err = openFolder(dir, dev, moved, mount); err != nil {
		t.Fatalf("same mount, new inode: %v", err)
	}
	f.Close()

	refused := func(what string, d, i uint64, m string) {
		t.Helper()
		if f, err := openFolder(dir, d, i, m); err == nil {
			f.Close()
			t.Errorf("%s was accepted", what)
		}
	}
	refused("a grant without a mount", dev, moved, "")
	refused("another device", dev+1, moved, mount)
	for what, m := range map[string][4]string{
		"another host folder":         {point, "fuse.shfs", "shfs", "/private"},
		"a sibling host folder":       {point, "fuse.shfs", "shfs", root + "2"},
		"another source":              {point, "fuse.shfs", "other", root},
		"another filesystem":          {point, "fuse.mergerfs", "shfs", root},
		"a removed folder":            {point, "fuse.shfs", "shfs", root + "//deleted"},
		"a folder inside the mount":   {filepath.Dir(dir), "fuse.shfs", "shfs", root},
		"a disk filesystem":           {point, "xfs", "/dev/md1", root},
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
