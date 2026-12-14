package plugins

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Pinning a page leaves who may open it alone, and the other way round.
func TestSetPagePinned(t *testing.T) {
	s := &Store{dir: t.TempDir()}
	sum := strings.Repeat("a", 64)
	p := &Installed{ID: "p", Version: "1.0.0", SHA256: sum, Dir: versionDir("1.0.0", sum)}
	if err := s.save(&State{Plugins: map[string]*Installed{"p": p}}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []func() error{
		func() error { return s.SetPageAccess("p", "a", PageAccess{For: "everyone"}) },
		func() error { return s.SetPagePinned("p", "a", true) },
		func() error { return s.SetPagePinned("p", "a", true) },
		func() error { return s.SetPageAccess("p", "a", PageAccess{For: "owner"}) },
		func() error { return s.SetPagePinned("p", "b", true) },
		func() error { return s.SetPagePinned("p", "b", false) },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	st, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if p, pins := st.Plugins["p"], s.pins()["p"]; !slices.Equal(pins, []string{"a"}) || len(p.Pages) != 0 {
		t.Errorf("pinned %v, access %v", pins, p.Pages)
	}
	// An older HolyArrs refuses unknown fields, so pins stay out of the state file.
	if raw, err := os.ReadFile(filepath.Join(s.dir, stateName)); err != nil || strings.Contains(string(raw), "pinned") {
		t.Errorf("state file: %v %s", err, raw)
	}
	// A hand-edited file holding null pins nothing and can be written again.
	if err := os.WriteFile(filepath.Join(s.dir, pinsName), []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPagePinned("p", "a", true); err != nil {
		t.Fatal(err)
	}
	// Removing the plugin forgets its pins.
	if err := s.Remove("p", RemoveDelete); err != nil || len(s.pins()) != 0 {
		t.Errorf("after remove: %v %v", err, s.pins())
	}
}
