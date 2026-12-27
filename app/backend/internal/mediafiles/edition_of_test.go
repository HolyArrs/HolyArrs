package mediafiles

import "testing"

// #3007: which edition a Library file has.
func TestEditionOf(t *testing.T) {
	info := func(edition, source string) map[string]any {
		return map[string]any{"edition": edition, "edition_source": source}
	}
	for _, c := range []struct {
		path string
		info map[string]any
		want string
	}{
		{"M (2010)/M (2010) {edition-Final Cut}.mkv", nil, "Final Cut"},
		{"M (2010)/M (2010) {edition-Final Cut}.mkv", info("", "unknown"), "Final Cut"},
		{"M (2010)/M (2010) {edition-Final Cut}.mkv", info("Workprint", "confirmed"), "Workprint"},
		{"M (2010)/M (2010) {edition-Final Cut}.mkv", info("", "confirmed"), ""},
		{"M (2010)/M (2010) {edition-A} {edition-B}.mkv", info("", "unknown"), ""},
		{"M (2010)/M (2010).mkv", info("Extended", "name"), "Extended"},
		// The tag on the movie folder alone, as Plex allows.
		{"M (2010) {edition-Final Cut}/M (2010).mkv", info("", "unknown"), "Final Cut"},
		{"M (2010) {edition-Final Cut}/M (2010).mkv", info("Extended", "name"), "Extended"},
		{"M (2010) {edition-Final Cut}/M (2010) Extended 1080p.mkv", nil, ""},
		{"M (2010) {edition-Final Cut}/M (2010) {edition-Workprint}.mkv", nil, "Workprint"},
		{"Show (2019) {edition-Remastered}/Show - S01E02.mkv", nil, ""},
		{"M (2010).mkv", nil, ""}, {"", nil, ""},
	} {
		if got := EditionOf(c.path, c.info); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.path, c.info, got, c.want)
		}
	}
}

// #3007: a tag that names no cut never holds back a better file, but an
// edition a person confirmed does, as before.
func TestCopyCut(t *testing.T) {
	const p = "M (2010)/M (2010) {edition-4K}.mkv"
	if got := CopyCut(p, map[string]any{"edition": ""}); got != "" {
		t.Errorf("a quality tag is the cut %q", got)
	}
	if got := CopyCut(p, map[string]any{"edition": "Black & Chrome", "edition_source": "confirmed"}); got != "Black & Chrome" {
		t.Errorf("confirmed: %q", got)
	}
	if got := CopyCut("M (2010)/M (2010) {edition-The Final Cut}.mkv", nil); got != "The Final Cut" {
		t.Errorf("a cut: %q", got)
	}
}
