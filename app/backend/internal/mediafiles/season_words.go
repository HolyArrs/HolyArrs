package mediafiles

import (
	"iter"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// MaxSeasonNameWords is the longest season name found in a Release name.
const MaxSeasonNameWords = 6

// NameSeasons gives the show its seasons' names from its parts: the details
// source's own ones without the show's name in front, and the other names a
// person added.
func (t *TitleRef) NameSeasons(parts []Part) {
	t.SeasonNames, t.SeasonWords = SeasonNamesOf(parts), nil
	if len(t.SeasonNames) > 0 {
		names := append([]string{t.Name}, t.Aliases...)
		for n, name := range t.SeasonNames {
			t.SeasonNames[n] = OwnSeasonName(name, names)
		}
	}
	for _, p := range parts {
		if p.Kind != "season" || p.Number == nil || *p.Number <= 0 || len(p.OtherNames) == 0 {
			continue
		}
		if t.SeasonWords == nil {
			t.SeasonWords = map[int][]string{}
		}
		t.SeasonWords[*p.Number] = p.OtherNames
	}
}

func (t *TitleRef) hasSeasonNames() bool { return len(t.SeasonNames)+len(t.SeasonWords) > 0 }

// HasSeasonNames says a season of the show can be given by its name.
func (t TitleRef) HasSeasonNames() bool { return t.hasSeasonNames() }

// namesOfSeasons goes through every name of every season.
func (t *TitleRef) namesOfSeasons() iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		for n, name := range t.SeasonNames {
			if !yield(n, name) {
				return
			}
		}
		for n, names := range t.SeasonWords {
			for _, name := range names {
				if !yield(n, name) {
					return
				}
			}
		}
	}
}

// OwnSeasonName is a season's name without the show's name in front of it:
// "Tethe'alla" for "Tales of Symphonia The Animation: Tethe'alla", as
// Releases put the show's name first themselves. The longest of the show's
// names counts. What is left must be a name of its own, not a number, a
// Roman numeral or a few letters; otherwise the name stays as it is.
func OwnSeasonName(name string, showNames []string) string {
	name = strings.TrimSpace(name)
	spans := nameWords.FindAllStringIndex(name, -1)
	for k := len(spans) - 1; k > 0; k-- {
		rest := name[spans[k][0]:]
		if !standsAlone(rest) || inWord.MatchString(name[:spans[k][0]]) {
			continue
		}
		front := releasename.CleanName(name[:spans[k][0]])
		if slices.ContainsFunc(showNames, func(s string) bool { return front != "" && slices.Contains(releasename.NameForms(s), front) }) {
			return rest
		}
	}
	return name
}

// inWord is a name cut after the apostrophe of one word: "Dragon'|s Rising".
var inWord = regexp.MustCompile("\\p{L}['’`]$")

func standsAlone(name string) bool {
	letters := 0
	for _, r := range name {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters >= 4 && RealSeasonName(name) && strings.Trim(strings.ToUpper(name), "IVX ") != ""
}

// CleanSeasonWords cleans the other names a person gives season number of a
// show, without the show's name in front. ok is false when there are too
// many, one can't be found in a Release name, or one says something else
// already: a number, the show itself or another season.
func CleanSeasonWords(in []string, number int, show TitleRef, parts []Part) (out []string, ok bool) {
	if number <= 0 {
		return nil, false
	}
	words, ok := CleanSearchWordsList(in)
	if !ok {
		return nil, false
	}
	names := append([]string{show.Name}, show.Aliases...)
	show.NameSeasons(parts)
	out = []string{}
	for _, w := range words {
		w = OwnSeasonName(w, names)
		c := releasename.CleanName(w)
		if !RealSeasonName(w) || strings.IndexFunc(w, unicode.IsLetter) < 0 || len(nameWords.FindAllString(w, -1)) > MaxSeasonNameWords || nameMatch(&show, c) {
			return nil, false
		}
		for n, other := range show.namesOfSeasons() {
			if n != number && releasename.CleanName(other) == c {
				return nil, false
			}
		}
		if !slices.ContainsFunc(out, func(o string) bool { return releasename.CleanName(o) == c }) {
			out = append(out, w)
		}
	}
	return out, true
}
