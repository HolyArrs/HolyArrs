package releasename

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// reEditionTag is the Plex edition tag HolyArrs and the old apps write,
// "{edition-Final Cut}".
var reEditionTag = regexp.MustCompile(`(?i) *\{edition-([^{}]*)\}`)

// CutEditionTags takes the "{edition-…}" tags out of a name and returns the
// text inside them, exactly as written.
func CutEditionTags(name string) (string, []string) {
	if !strings.Contains(name, "{") {
		return name, nil
	}
	var editions []string
	for _, m := range reEditionTag.FindAllStringSubmatch(name, -1) {
		if e := strings.TrimSpace(m[1]); e != "" && !slices.Contains(editions, e) {
			editions = append(editions, e)
		}
	}
	return reEditionTag.ReplaceAllString(name, ""), editions
}

// editionFiller are the words that only say "this is an edition".
var editionFiller = setOf("the", "edition", "version", "cut", "collection", "enhanced")

// NameWords returns the lower-case words of a name; "Director's" is one word.
func NameWords(name string) []string {
	return strings.FieldsFunc(strings.Map(func(r rune) rune {
		if strings.ContainsRune("'’‘´`", r) {
			return -1
		}
		return unicode.ToLower(r)
	}, name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// EditionKey returns a comparable key for an edition's name: the editions a
// release name can give and the other words in it, in one order, without
// filler. "The Extended Cut" is "Extended".
func EditionKey(name string) string {
	known, other := editionWords(name)
	if len(known)+len(other) == 0 {
		return strings.Join(NameWords(name), "")
	}
	return joinWords(append(known, other...))
}

// CutKey is the EditionKey an upgrade compares with the copy in place, here
// and when a Release is chosen. A remaster is the same cut restored, a
// Criterion release names who put the disc out, and a release that names no
// cut is most likely the theatrical one, so none of them names a cut there.
// Words beside a known cut ("4K Final Cut", "25th Anniversary Edition") are
// left out, as a release name gives only the cut.
func CutKey(name string) string {
	known, _ := editionWords(name)
	if len(known) == 0 {
		return EditionKey(name)
	}
	return joinWords(slices.DeleteFunc(known, func(w string) bool { return w == "remastered" || w == "theatrical" || w == "criterion" }))
}

// reCutWord finds the words that make other text a cut of its own.
var reCutWord = regexp.MustCompile(`(?i)\b(?:cut|edit|workprint|ultimate|despecialized)\b`)

// NamesCut says an edition tag's text names a cut, not a quality or a disc
// ("Rogue Cut", but not "4K Dolby Vision" or "2019 Remaster").
func NamesCut(name string) bool {
	known, _ := editionWords(name)
	return CutKey(name) != "" && (len(known) > 0 || reCutWord.MatchString(name))
}

// editionWords splits an edition's name into the editions a release name can
// give and its other words, without filler.
func editionWords(name string) (known, other []string) {
	line := " " + strings.Join(NameWords(name), " ") + " "
	for _, e := range editions {
		if strings.Contains(line, " "+e.words+" ") {
			known = append(known, strings.ReplaceAll(e.words, " ", ""))
			line = strings.ReplaceAll(line, " "+e.words+" ", " | ")
		}
	}
	for _, w := range strings.Fields(line) {
		if w != "|" && !editionFiller[w] {
			other = append(other, w)
		}
	}
	return known, other
}

func joinWords(words []string) string {
	slices.Sort(words)
	return strings.Join(slices.Compact(words), " ")
}
