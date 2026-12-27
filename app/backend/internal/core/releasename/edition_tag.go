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

// reGluedTag is one with a word straight after it, which needs a space then.
var reGluedTag = regexp.MustCompile(reEditionTag.String() + `\b`)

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
	return reEditionTag.ReplaceAllString(reGluedTag.ReplaceAllString(name, "$0 "), ""), editions
}

// editionFiller are the words that only say "this is an edition".
var editionFiller = setOf("the", "edition", "version", "cut", "collection", "enhanced")

// nameWords returns the lower-case words of a name; "Director's" is one word.
func nameWords(name string) []string {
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
		return strings.Join(nameWords(name), "")
	}
	return joinWords(append(known, other...))
}

// CutKey is the EditionKey an upgrade compares with the copy in place, here
// and when a Release is chosen. A remaster is the same cut restored, a
// Criterion release names who put the disc out, and a release that names no
// cut is most likely the theatrical one, so none of them names a cut there.
func CutKey(name string) string {
	if _, other := editionWords(name); len(other) > 0 {
		return EditionKey(name)
	}
	return KnownCut(name)
}

// KnownCut is the CutKey of only the cuts a release name can give: "extended"
// for "Ultimate Extended Edition", "" for "4K Dolby Vision" or "Workprint".
func KnownCut(name string) string {
	known, _ := editionWords(name)
	return joinWords(slices.DeleteFunc(known, func(w string) bool { return w == "remastered" || w == "theatrical" || w == "criterion" }))
}

// SameEdition says two names are the same edition: the same words, or the
// same known cut in a tag's longer name.
func SameEdition(a, b string) bool {
	return EditionKey(a) == EditionKey(b) || KnownCut(a) != "" && KnownCut(a) == KnownCut(b)
}

// editionWords splits an edition's name into the editions a release name can
// give and its other words, without filler.
func editionWords(name string) (known, other []string) {
	line := " " + strings.Join(nameWords(name), " ") + " "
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
