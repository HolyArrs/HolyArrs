package mediafiles

import (
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// artistPunctuation is what release names drop from an artist's name by
// running its letters together ("ACDC" for AC/DC, "Blink182").
var artistPunctuation = strings.NewReplacer("/", "", "⚡", "", "-", "", "‐", "")

// artistForms are the clean forms of an artist's name, its punctuation
// dropped as well as written apart.
func artistForms(name string) []string {
	forms := releasename.NameForms(name)
	if !strings.ContainsAny(name, "/⚡-‐+") {
		return forms
	}
	// "+" is written "and" ("Florence + The Machine").
	for _, other := range []string{artistPunctuation.Replace(name), strings.ReplaceAll(name, "+", " and ")} {
		if other == name {
			continue
		}
		if c := releasename.CleanName(other); len([]rune(c)) > 2 && !slices.Contains(forms, c) {
			forms = append(slices.Clone(forms), c)
		}
	}
	return forms
}

// artistNamed finds the library artist a clean name calls, by name or alias,
// and the alias used ("" for the name). A name as written wins over one with
// its punctuation dropped ("Ingrid" before "In-Grid"), and a discography, with
// no album to check, takes only the name as written.
func artistNamed(lib []TitleRef, want string, discography bool) (*TitleRef, string) {
	passes := []func(string, string) bool{releasename.SameName, sameArtist}
	if discography {
		passes = passes[:1]
	}
	for _, same := range passes {
		for i := range lib {
			t := &lib[i]
			if t.Kind != "artist" {
				continue
			}
			if same(t.Name, want) {
				return t, ""
			}
			for _, a := range t.Aliases {
				if same(a, want) {
					return t, a
				}
			}
		}
	}
	return nil, ""
}

// sameArtist is releasename.SameName for an artist's name.
func sameArtist(name, want string) bool {
	return releasename.SameName(name, want) || slices.Contains(artistForms(name), want)
}

// guessReadings are the clean readings of a name with no clear split.
func guessReadings(m *releasename.MusicInfo) []string {
	out := []string{releasename.CleanName(m.Artist)}
	for _, a := range m.Alts {
		if a.Album == "" {
			out = append(out, releasename.CleanName(a.Artist))
		}
	}
	return out
}

// artistAtStart finds the artist whose name starts a name with no clear
// split, the longest name first ("Bad Company" before "Bad"). A discography
// names no album to check the rest against, so nothing but the word
// "discography" may follow the artist.
func artistAtStart(p releasename.Result, lib []TitleRef) *TitleRef {
	var best *TitleRef
	longest := 0
	for _, whole := range guessReadings(p.Music) {
		for i := range lib {
			t := &lib[i]
			if t.Kind != "artist" {
				continue
			}
			for _, n := range artistForms(t.Name) {
				rest, ok := strings.CutPrefix(whole+" ", n+" ")
				// Of two equally long, the name as written wins.
				shorter := len(n) < longest || len(n) == longest && !slices.Contains(releasename.NameForms(t.Name), n)
				if n == "" || !ok || shorter || p.Kind.Value == releasename.KindDiscography && !onlyDiscographyWords(rest) {
					continue
				}
				best, longest = t, len(n)
			}
		}
	}
	return best
}

func onlyDiscographyWords(s string) bool {
	for _, w := range strings.Fields(s) {
		switch w {
		case "discography", "discografia", "diskografie", "complete", "completa", "the", "full", "studio", "albums", "collection":
		default:
			return false
		}
	}
	return true
}
