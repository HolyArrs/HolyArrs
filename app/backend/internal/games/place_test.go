package games

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPlaceFolderEachWay(t *testing.T) {
	for _, mode := range []string{PlaceLink, PlaceCopy, PlaceMove} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			src := filepath.Join(root, "dl", "Game.Name-GROUP")
			write(t, filepath.Join(src, "setup.exe"), "setup")
			write(t, filepath.Join(src, "data", "part1.bin"), "data one")
			if err := os.Symlink("/etc/passwd", filepath.Join(src, "link")); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(root, "games", "PC", "Game Name (2020)")
			n, err := place(src, dest, mode)
			if err != nil || n != 2 {
				t.Fatalf("placed %d, %v", n, err)
			}
			if read(t, filepath.Join(dest, "setup.exe")) != "setup" || read(t, filepath.Join(dest, "data", "part1.bin")) != "data one" {
				t.Fatal("files differ")
			}
			if _, err := os.Lstat(filepath.Join(dest, "link")); !os.IsNotExist(err) {
				t.Fatalf("a link was followed or copied: %v", err)
			}
			_, err = os.Stat(filepath.Join(src, "setup.exe"))
			if mode == PlaceMove && !os.IsNotExist(err) {
				t.Fatalf("move left the source: %v", err)
			}
			if mode != PlaceMove && err != nil {
				t.Fatalf("%s took the source: %v", mode, err)
			}
			// Placing again finds the same files and changes nothing.
			if mode != PlaceMove {
				if n, err := place(src, dest, mode); err != nil || n != 2 {
					t.Fatalf("again: %d, %v", n, err)
				}
			}
		})
	}
}

func TestPlaceOneFileAndRefuseOverwrite(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "Game.iso")
	write(t, src, "disc")
	dest := filepath.Join(root, "out")
	if n, err := place(src, dest, PlaceCopy); err != nil || n != 1 || read(t, filepath.Join(dest, "Game.iso")) != "disc" {
		t.Fatalf("%d %v", n, err)
	}
	write(t, src, "another disc")
	if _, err := place(src, dest, PlaceCopy); err == nil || !strings.Contains(err.Error(), "another size") {
		t.Fatalf("overwrote: %v", err)
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"Halo: Combat Evolved (2001)": "Halo Combat Evolved (2001)",
		"../../etc":                   "etc",
		"..":                          "Game",
		"A/B\\C?":                     "A B C",
		"  spaced   out. ":            "spaced out",
	} {
		if got := safeName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
