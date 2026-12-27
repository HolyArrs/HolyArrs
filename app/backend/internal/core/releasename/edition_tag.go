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
	var editions []string
	for _, m := range reEditionTag.FindAllStringSubmatch(name, -1) {
		if e := strings.TrimSpace(m[1]); e != "" && !slices.Contains(editions, e) {
			editions = append(editions, e)
		}
	}
	return reEditionTag.ReplaceAllString(name, ""), editions
}

// longEditions are a tag's longer wordings of the cuts a release name gives
// as one word ("Extended Edition" is "Extended").
var longEditions = map[string]string{
	"extendedcut": "extended", "extendededition": "extended", "theatricalcut": "theatrical", "theatricaledition": "theatrical",
	"remasterededition": "remastered", "unratedcut": "unrated", "unratededition": "unrated", "uncutedition": "uncut",
	"imaxedition": "imax", "anniversaryedition": "anniversary", "criterioncollection": "criterion", "criterionedition": "criterion",
}

// EditionKey returns a comparable key for an edition's name.
func EditionKey(name string) string {
	key := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
	if short, ok := longEditions[key]; ok {
		return short
	}
	return key
}
