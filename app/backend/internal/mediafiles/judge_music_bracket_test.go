package mediafiles

import (
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// "Artist-Album" with no spaces at the hyphen: a tag in brackets on the album
// is no part of its title.
func TestMusicBracketTagOnHyphenatedName(t *testing.T) {
	const artist, album = "Coheed and Cambria", "Year of the Black Rainbow"
	for _, c := range []struct{ name, format string }{
		{artist + "-" + album + "[2010/FLAC/1000]", "flac"},
		{artist + "-" + album + " [2010/FLAC/1000]", "flac"},
		{artist + "-" + album + " [2010/FLAC]", "flac"},
		{artist + "-" + album + " [FLAC/1000]", "flac"},
		{artist + "-" + album + "[2010]", ""},
		{artist + "-" + album + "[FLAC]", "flac"},
		{artist + "-" + album + " [2010]", ""},
		{artist + "-" + album + " [FLAC]", "flac"},
		{artist + "-" + album + " [2010] [FLAC]", "flac"},
		{artist + " - " + album + "[2010/FLAC/1000]", "flac"},
		{artist + " - " + album + " [2010/FLAC/1000]", "flac"},
		{artist + " - " + album + "[2010]", ""},
		{artist + "-" + album + "[24-96]", ""},
		{artist + "-" + album + "[FLAC][16Bit-44.1kHz]", "flac"},
		{artist + "-" + album + " [Vinyl] (FLAC)", "flac"},
		{artist + "-" + album + "[2010/FLAC]-GRP", "flac"},
	} {
		if got := readMusic(c.name, artist, album); got != album {
			t.Errorf("%q: album %q, want a match", c.name, got)
		}
		p := releasename.Parse(c.name, releasename.Hints{Music: true})
		if p.Music.Format != c.format {
			t.Errorf("%q: format %q, want %q", c.name, p.Music.Format, c.format)
		}
		if y := p.Year.Value; strings.Contains(c.name, "2010") && y != 2010 {
			t.Errorf("%q: year %d, want 2010", c.name, y)
		}
	}
	for _, c := range []struct{ name, artist, album string }{
		{"Jay-Z-The Blueprint[2001/FLAC]", "Jay-Z", "The Blueprint"},
		{"a-ha-Hunting High and Low[FLAC]", "a-ha", "Hunting High and Low"},
		// Brackets that are part of the title stay usable.
		{"Artist-Album (Part One)[FLAC]", "Artist", "Album (Part One)"},
		{"Artist-Album [Deluxe Edition]", "Artist", "Album (Deluxe Edition)"},
		{"Artist-Album [Deluxe Edition]", "Artist", "Album"},
		{"Artist-MTV Unplugged (Live)", "Artist", "MTV Unplugged (Live)"},
		{"Artist-Album (CAT123)", "Artist", "Album (CAT123)"},
		{"Artist-Album-WEB-2010-GRP", "Artist", "Album"},
	} {
		if got := readMusic(c.name, c.artist, c.album); got != c.album {
			t.Errorf("%q: album %q, want %q", c.name, got, c.album)
		}
	}
	// Words after a bracket keep it in the title.
	if got := readMusic("Artist-Album (Live) at Wembley", "Artist", "Album"); got != "" {
		t.Errorf("a longer title matched %q", got)
	}
}
