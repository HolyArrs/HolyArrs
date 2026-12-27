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
// filler. "The Extended Cut" is "Extended", but "Ultimate Extended Edition"
// is a cut of its own.
func EditionKey(name string) string {
	line := " " + strings.Join(NameWords(name), " ") + " "
	raw := strings.ReplaceAll(line, " ", "")
	var words []string
	for _, e := range editions {
		if strings.Contains(line, " "+e.words+" ") {
			words = append(words, strings.ReplaceAll(e.words, " ", ""))
			line = strings.ReplaceAll(line, " "+e.words+" ", " | ")
		}
	}
	for _, w := range strings.Fields(line) {
		if w != "|" && !editionFiller[w] {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return raw
	}
	slices.Sort(words)
	return strings.Join(slices.Compact(words), " ")
}
