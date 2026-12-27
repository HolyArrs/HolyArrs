package releasename

import (
	"regexp"
	"strings"
)

// Number forms read only when nothing plainer in the name gives one (#3078).

var (
	// reAct is "- Act 2" at the end of a [group] name, right before its tags.
	reAct = regexp.MustCompile(`(?i)\s-\s+Act\s?(\d{1,2})\s*(?:[\[(]|$)`)
	// reGluedNumber is the number of a dotted name with nothing but its
	// dashes around it: "Tales.Of.Eternia-13-The.Departure".
	reGluedNumber = regexp.MustCompile(`([\p{L}\p{N}])-(\d{2,3}(?:v\d)?)-(\p{L})`)
	// rePostCounter is the file counter of a Usenet subject: "[1/8]", "(01/13)".
	rePostCounter = regexp.MustCompile(`[\[(]\d{1,4}/\d{1,4}[\])]`)
	reQuotedFile  = regexp.MustCompile(`"([^"]+)\.([A-Za-z0-9]{2,4})"`)
)

// actNumber reads "Show - Act 2 [1080p]" as part 2 of a mini-series, as
// "Part 2" is. "Sister Act 2" has no dash before it and stays a title.
func actNumber(s string, ok bool) (showHit, int, int, bool) {
	m := reAct.FindStringSubmatchIndex(s)
	if !ok || m == nil || atoi(s[m[2]:m[3]]) == 0 {
		return showHit{}, 0, 0, false
	}
	return episodeHit(1, []int{atoi(s[m[2]:m[3]])}), m[0], m[3], true
}

// spaceGluedNumber sets such a number apart, so it reads as "- 13 -" does.
func spaceGluedNumber(s string) string {
	return reGluedNumber.ReplaceAllString(s, "$1 - $2 - $3")
}

// quotedFile is the video file a Usenet subject quotes next to its file
// counter ("[1/8] \"[Group] Show - 02 [1080p].mkv\""). The words around it
// win when they say anything themselves: a tag, a year or a number.
func quotedFile(name string) (string, bool) {
	c := rePostCounter.FindStringIndex(name)
	if c == nil || strings.Count(name, `"`) != 2 {
		return "", false
	}
	m := reQuotedFile.FindStringSubmatchIndex(name)
	if m == nil || c[0] > m[0] && c[0] < m[1] || !videoExt[strings.ToLower(name[m[4]:m[5]])] {
		return "", false
	}
	around := rePostCounter.ReplaceAllString(name[:m[0]]+" "+name[m[1]:], " ")
	if HasTag(around) || strings.ContainsAny(around, "0123456789") {
		return "", false
	}
	return name[m[2]:m[5]], true
}
