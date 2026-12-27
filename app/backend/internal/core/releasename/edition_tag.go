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

// EditionKey returns a comparable key for an edition's name.
func EditionKey(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// KnownEdition is the edition of the list release names are read by that a
// tag's text holds: "Extended" for "Ultimate Extended Edition", "" for
// "Workprint" or "4K". Of several the last one counts, and one that names
// another cut goes before Remastered, Theatrical and Criterion.
func KnownEdition(text string) string {
	line := " " + strings.Join(strings.FieldsFunc(strings.NewReplacer("'", "", "’", "").Replace(strings.ToLower(text)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ") + " "
	found, at, cut := "", -1, false
	for _, e := range editions {
		i := strings.LastIndex(line, " "+e.words+" ")
		isCut := e.name != "Remastered" && e.name != "Theatrical" && e.name != "Criterion"
		if i >= 0 && (isCut && !cut || isCut == cut && i > at) {
			found, at, cut = e.name, i, isCut
		}
	}
	return found
}

// IsEdition says a file's or Release's edition is the asked one: the same
// words, or a tag's longer wording of it ("The Final Cut").
func IsEdition(edition, asked string) bool {
	known := KnownEdition(edition)
	return EditionKey(edition) == EditionKey(asked) || known != "" && EditionKey(known) == EditionKey(asked)
}
