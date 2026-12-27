package releasename

import (
	"regexp"
	"slices"
	"strings"
)

// reDottedYear is a year set off by dots ("Album.2026.MP3"): in that word
// dots stand for spaces, although the rest of the name has real ones.
var reDottedYear = regexp.MustCompile(`\.(?:19|20)\d\d(?:\.|$)`)

// spaceDottedWords spaces out the words of a name that are written with dots
// around a year.
func spaceDottedWords(s string) string {
	if !reDottedYear.MatchString(s) {
		return s
	}
	words := strings.Fields(s)
	for i, w := range words {
		if reDottedYear.MatchString(w) {
			words[i] = dotsToSpaces(w)
		}
	}
	return strings.Join(strings.Fields(strings.Join(words, " ")), " ")
}

// headFormats are the format words that are never part of an artist's name
// ("Wave", "Ape" and "Opus" can be).
var headFormats = setOf("flac", "alac", "mp3", "aac", "m4a", "ogg", "wavpack", "dsd")

// sceneHeadHasTags says the first hyphen piece of a name is not a bare artist:
// it holds a format, or a year with words after it, so the hyphen belongs to
// "-GROUP" or "CD-Rip" and the name has no clear split. A discography keeps
// the split: it names no album to check a shortened artist against.
func sceneHeadHasTags(head string) bool {
	words := strings.Fields(strings.ToLower(head))
	if slices.ContainsFunc(words, func(w string) bool {
		return w == "discography" || w == "discografia" || w == "diskografie"
	}) {
		return false
	}
	for i, w := range words {
		w = strings.Trim(w, "()[]{},;:")
		if i == 0 {
			continue
		}
		if headFormats[strings.SplitN(w, "[", 2)[0]] {
			return true
		}
		if isYearWord(w) && i < len(words)-1 {
			return true
		}
	}
	return false
}

// longerArtistReading gives, for a name with two or more years, the words up
// to the last one: the first year may be part of the artist's name ("The 1975
// Notes On A Conditional Form 2020").
func longerArtistReading(s string) string {
	words := strings.Fields(s)
	var at []int
	for i, w := range words {
		if isYearWord(strings.Trim(w, "()[]{},;:")) {
			at = append(at, i)
		}
	}
	if len(at) < 2 {
		return ""
	}
	return strings.Join(words[:at[len(at)-1]], " ")
}

// sceneGroup is the last hyphen piece of a name when it reads as a group.
func sceneGroup(segs []string) string {
	if len(segs) < 2 {
		return ""
	}
	last := segs[len(segs)-1]
	// "CD-Rip", "WEB-DL" and "Hi-Res" are not a group.
	if l := strings.ToLower(last); l == "rip" || l == "dl" || l == "res" || strings.ContainsAny(last, " ()[]") || musicAllTags(last) {
		return ""
	}
	return last
}
