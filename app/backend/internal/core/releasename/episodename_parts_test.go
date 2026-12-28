package releasename

import "testing"

// Part numbers as sources and files write them (#2967). same also says the
// one name may place a file, or a download, by itself.
func TestNameFormParts(t *testing.T) {
	for _, c := range []struct {
		file, source string
		agrees, same bool
	}{
		{"Imaginationland (2)", "Imaginationland, Episode II", true, true},
		{"Imaginationland (3)", "Imaginationland: Episode Three", true, true},
		{"Imaginationland (1)", "Imaginationland, Episode II", false, false},
		{"Imaginationland (2)", "Imaginationland (Episode 2)", true, true},
		{"Dreamland (2)", "Dreamland II (2)", true, true},
		{"Dreamland (1)", "Dreamland II (2)", false, false},
		{"Henry V (2)", "Henry (2)", false, false},
		{"The Lost (2)", "The Lost Episode 2", false, false},
		{"If...", "If...", true, true},
		{"If...", "If There's Anything I Can't Stand", false, false},
		{"Part 2", "Episode 2", false, false},
	} {
		f, e := FormOf(c.file), SourceForm(c.source)
		if f.Agrees(e) != c.agrees || f.Same(e) != c.same {
			t.Errorf("%q, %q: agrees %v same %v, want %v %v", c.file, c.source, f.Agrees(e), f.Same(e), c.agrees, c.same)
		}
	}
}
