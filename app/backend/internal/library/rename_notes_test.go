package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExistingMovedNotes(t *testing.T) {
	root := t.TempDir()
	newDir := filepath.Join(root, "New Movie (2024)", "Extras")
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "featurette.mkv"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	notes := map[int64]string{
		1: "Old Movie/Extras/featurette.mkv",
		2: "Old Movie/Extras/stayed.mkv",
		3: "Old Movie/../../escape.mkv",
	}
	got := existingMovedNotes(root, "Old Movie", "New Movie (2024)", notes)
	if len(got) != 1 || got[1] != "New Movie (2024)/Extras/featurette.mkv" {
		t.Fatalf("unexpected moved notes: %#v", got)
	}
	if missing := existingMovedNotes(filepath.Join(root, "no-such-dir"), "Old Movie", "New Movie (2024)", notes); missing != nil {
		t.Fatalf("expected nil for missing root, got %#v", missing)
	}
}
