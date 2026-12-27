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

// strongFormat says a lower-case word starts with a format ("flac", "flac[16bit").
func strongFormat(w string) bool {
	w, _, _ = strings.Cut(strings.Trim(w, "()[]{},;:"), "[")
	return headFormats[w]
}

// sceneHeadHasTags says the first hyphen piece of a name is not a bare artist:
// it holds a format, or a year with words after it, so the hyphen belongs to
// "-GROUP" or "CD-Rip" and the name has no clear split.
func sceneHeadHasTags(head string) bool {
	words := strings.Fields(strings.ToLower(head))
	for i, w := range words {
		if i > 0 && (strongFormat(w) || isYearWord(strings.Trim(w, "()[]{},;:")) && i < len(words)-1) {
			return true
		}
	}
	return false
}

// tagsSetOff says a name without its group has its tags set off by dots or
// spaces, not hyphens ("Blink-182.Album.1999.FLAC"): its hyphens are part of
// its words and do not split artist from album.
func tagsSetOff(body string, dotted bool) bool {
	words := strings.Fields(strings.ToLower(body))
	for i, w := range words {
		if i > 0 && strongFormat(w) || dotted && i > 1 && isYearWord(w) && (i == len(words)-1 || musicAllTags(strings.Join(words[i+1:], " "))) {
			return true
		}
	}
	return false
}

// spaceHyphens turns hyphens into spaces; one between digits (24-96,
// 1975-2014) stays.
func spaceHyphens(s string) string {
	digit := func(i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	b := []byte(s)
	for i, c := range b {
		if c == '-' && !(digit(i-1) && digit(i+1)) {
			b[i] = ' '
		}
	}
	return string(b)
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

// maxMusicReadings bounds the readings of a name full of years.
const maxMusicReadings = 12

var readingBreaks = strings.NewReplacer("-", " ", "(", " ", ")", " ", "[", " ", "]", " ", "{", " ", "}", " ")

// musicReadings gives the words a name without a clear split may spend on its
// artist and album, the longest first: up to each year (and with it when only tags
// follow, "Taylor Swift 1989 2014"), up to an edition or a source, and up to
// the first format. The matcher knows the artists and
// their albums, so it can tell which one is meant.
func musicReadings(s, group string) []string {
	words := strings.Fields(readingBreaks.Replace(s))
	var out []string
	add := func(n int) {
		if n <= 0 {
			return
		}
		if r := strings.Join(words[:n], " "); !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	for i := 1; i < len(words) && len(out) < maxMusicReadings; i++ {
		w, next := musicWordAt(words, i), musicWordAt(words, i+1)
		if headFormats[w] || reMusicKbps.MatchString(w) || reMusicDepth.MatchString(w) || reMusicDiscCountWord.MatchString(w) || reMusicDiscWord.MatchString(w) {
			add(i)
			slices.Reverse(out)
			return out
		}
		if isYearWord(w) {
			add(i)
			if hardMusicTag(next) || editionStart(next, musicWordAt(words, i+2)) {
				add(i + 1)
			}
		} else if editionStart(w, next) || musicTagBefore(w, next) {
			add(i)
		}
	}
	if len(out) < maxMusicReadings {
		if group != "" {
			add(len(words) - 1)
		}
		add(len(words))
	}
	slices.Reverse(out)
	return out
}

func musicWordAt(words []string, i int) string {
	if i >= len(words) {
		return ""
	}
	return strings.ToLower(strings.Trim(words[i], ",;:"))
}

// musicTagBefore says w is a source or a format, going by the word after it:
// "Tape", "Wave" and "Opus" are also words of names.
func musicTagBefore(w, next string) bool {
	_, source := musicSources[w]
	_, format := musicFormats[w]
	return (source || format) && (next == "rip" || next == "dl" || hardMusicTag(next))
}

// hardMusicTag says a word is a year, a format, a source or a bit rate, or
// that the name ends here.
func hardMusicTag(w string) bool {
	_, source := musicSources[w]
	_, format := musicFormats[w]
	return w == "" || source || format || isYearWord(w) || reMusicKbps.MatchString(w) || reMusicDepth.MatchString(w)
}

// editionStart says an edition of the same album starts at w ("Deluxe
// Edition", "Remastered 2011"). Live, bonus and anniversary may name another
// recording and stay in the name.
func editionStart(w, next string) bool {
	switch w {
	case "super":
		return next == "deluxe"
	case "deluxe", "expanded", "remaster", "remastered", "reissue", "limited", "special", "collectors":
		return next == "edition" || next == "version" || hardMusicTag(next)
	}
	return false
}

// nameWord says a format word is written as part of a name: "Wave", "Ape" or
// "Opus" (not "OPUS" or "opus") at the end of the words before the year.
func nameWord(w, next string) bool {
	return (w == "Wave" || w == "Ape" || w == "Opus") && (next == "" || isYearWord(next))
}

// cutEdition takes an edition off the end of the words before the tags.
func cutEdition(s string) (name, edition string) {
	words := strings.Fields(s)
	for i := 1; i < len(words); i++ {
		if editionStart(musicWordAt(words, i), musicWordAt(words, i+1)) {
			return strings.Join(words[:i], " "), strings.Join(words[i:], " ")
		}
	}
	return s, ""
}

// cutDiscography gives the artist of a discography with no clear split: the
// words before "Discography" and before a "Complete" or "Full" in front of it.
func cutDiscography(reading string) (string, bool) {
	words := strings.Fields(reading)
	for i := 1; i < len(words); i++ {
		switch musicWordAt(words, i) {
		case "discography", "discografia", "diskografie":
			for i > 1 && slices.Contains([]string{"complete", "full", "studio", "the"}, musicWordAt(words, i-1)) {
				i--
			}
			return strings.Join(words[:i], " "), true
		}
	}
	return "", false
}
