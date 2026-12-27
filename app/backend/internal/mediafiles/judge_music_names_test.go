package mediafiles

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// readMusic matches a release name against one artist and one album, as a
// search does, and gives the album it holds ("" when refused).
func readMusic(name, artist, album string) string {
	p := releasename.Parse(name, releasename.Hints{Music: true})
	if MatchRelease(p, []TitleRef{{ID: 1, Kind: "artist", Name: artist}}).Title == nil {
		return ""
	}
	a, _, _ := MatchAlbum(p, artist, []AlbumRef{{PartID: 1, Name: album}})
	if a == nil {
		return ""
	}
	return a.Name
}

func TestMusicNamesWithDotsAndCodes(t *testing.T) {
	for _, c := range []struct{ name, artist, album string }{
		{"ACDC.Rock.or.Bust.2014.FLAC[16bit.44.1kHz]-RmKv", "AC/DC", "Rock or Bust"},
		{"The.White.Stripes.Elephant.2003.CD-Rip.FLAC.[16bit.44.1kHz]-NOTAG", "The White Stripes", "Elephant"},
		{"Ang&egrave;le - Instinct.2026.MP3.[320kbps]-EICHBAUM", "Angèle", "Instinct"},
		{"ACDC - Rock or Bust (2014) FLAC", "AC/DC", "Rock or Bust"},
		{"AC.DC.Rock.or.Bust.2014.FLAC-GRP", "AC/DC", "Rock or Bust"},
		{"Simon &amp; Garfunkel - Bookends (1968) FLAC", "Simon & Garfunkel", "Bookends"},
		{"Simon &#38; Garfunkel - Bookends (1968) FLAC", "Simon & Garfunkel", "Bookends"},
		{"Florence.and.the.Machine.Lungs.2009.FLAC-GRP", "Florence + The Machine", "Lungs"},
		{"The.1975.Notes.On.A.Conditional.Form.2020.FLAC-GRP", "The 1975", "Notes on a Conditional Form"},
		{"Metallica.72.Seasons.2023.WEB.FLAC-GRP", "Metallica", "72 Seasons"},
		{"Blink.182.Enema.Of.The.State.1999.FLAC-GRP", "blink-182", "Enema of the State"},
		{"Blink182.Enema.Of.The.State.1999.FLAC-GRP", "blink-182", "Enema of the State"},
		{"Taylor.Swift.1989.2014.FLAC-GRP", "Taylor Swift", "1989"},
		{"Adele.25.2015.FLAC-GRP", "Adele", "25"},
		{"The_1975-Being_Funny-WEB-2022-GRP", "The 1975", "Being Funny"},
		{"Adele-25-WEB-2015-GRP", "Adele", "25"},
		{"Jay-Z-The_Blueprint-CD-FLAC-2001-GRP", "Jay-Z", "The Blueprint"},
	} {
		if got := readMusic(c.name, c.artist, c.album); got != c.album {
			t.Errorf("%s: got %q, want %q", c.name, got, c.album)
		}
	}
}

// A looser reading must not take another artist's or album's release.
func TestMusicNamesStillRefused(t *testing.T) {
	for _, c := range []struct{ name, artist, album string }{
		{"Air.Supply.Lost.In.Love.1980.FLAC-GRP", "Air", "Lost in Love"},
		{"Air.Supply.Discography.1976-2010.FLAC-GRP", "Air", "Moon Safari"},
		{"ACDC.Back.In.Black.1980.FLAC-GRP", "AC/DC", "Rock or Bust"},
		{"ACDC.Rock.or.Bust.Live.2014.FLAC-GRP", "AC/DC", "Rock"},
		{"Me&not - Album (2020) FLAC", "Me", "Album"},
	} {
		if got := readMusic(c.name, c.artist, c.album); got != "" {
			t.Errorf("%s as %s - %s: taken as %q", c.name, c.artist, c.album, got)
		}
	}
}

func TestLongestArtistAtTheStartWins(t *testing.T) {
	p := releasename.Parse("Bad.Company.Straight.Shooter.1975.FLAC-GRP", releasename.Hints{Music: true})
	m := MatchRelease(p, []TitleRef{{ID: 1, Kind: "artist", Name: "Bad"}, {ID: 2, Kind: "artist", Name: "Bad Company"}})
	if m.Title == nil || m.Title.ID != 2 {
		t.Fatalf("matched %+v", m)
	}
}

func TestHTMLCodesInShowAndMovieNames(t *testing.T) {
	p := releasename.Parse("Am&eacute;lie.2001.1080p.BluRay.x264-GRP", releasename.Hints{})
	if p.Title.Value != "Amélie" {
		t.Fatalf("title %q", p.Title.Value)
	}
}
