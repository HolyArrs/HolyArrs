package plugins

import (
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
	if p := st.Plugins["p"]; !slices.Equal(p.Pinned, []string{"a"}) || len(p.Pages) != 0 {
		t.Errorf("pinned %v, access %v", p.Pinned, p.Pages)
	}
}
