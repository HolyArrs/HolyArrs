package releasename

import (
	"regexp"
	"slices"
	"strings"
)

// Number forms read only when nothing plainer in the name gives one.

var (
	// reAct is "- Act 2" at the end of a [group] name, right before its tags.
	reAct = regexp.MustCompile(`(?i)\s-\s+Act\s?(\d{1,2})\s*(?:[\[(]|$)`)
	// reGluedNumber is the number of a dotted name with nothing but its
	// dashes around it: "Tales.Of.Eternia-13-The.Departure".
	reGluedNumber = regexp.MustCompile(`(\p{L})-(\d{2,3})(v\d)?-(\p{L})`)
	// rePostCounter is the file counter of a Usenet subject: "[1/8]", "(01/13)".
	rePostCounter = regexp.MustCompile(`[\[(]\d{1,4}/\d{1,4}[\])]`)
	// reYearNext is a year right after a number: "Act 2 (1993)" is a movie.
	reYearNext = regexp.MustCompile(`^[\s\[(]*(?:19|20)\d\d\b`)
	// reExtraEnd is a name that ends in a kind of extra, or in a season: the
	// number after it is not an episode of the show's first season.
	reExtraEnd   = regexp.MustCompile(`(?i)\b(?:OVA|OAD|SP|Specials?|Movie|(?:NC)?OP|(?:NC)?ED|PV|CM|Menu|II|III|IV|(?:\d(?:st|nd|rd|th)|Second|Third|Fourth|Final)[\s._]+Season)[\s._]*$`)
	reQuotedFile = regexp.MustCompile(`"([^"]+)\.([A-Za-z0-9]{2,4})"`)
)

// actNumber reads "Show - Act 2 [1080p]" as part 2 of a mini-series, as
// "Part 2" is. "Sister Act 2" has no dash before it and stays a title.
func actNumber(s string, ok bool) (showHit, int, int, bool) {
	m := reAct.FindStringSubmatchIndex(s)
	if !ok || m == nil || atoi(s[m[2]:m[3]]) == 0 || reYearNext.MatchString(s[m[3]:]) || reExtraEnd.MatchString(s[:m[0]]) {
		return showHit{}, 0, 0, false
	}
	return episodeHit(1, []int{atoi(s[m[2]:m[3]])}), m[0], m[3], true
}

// spaceGluedNumber sets such a number in the title apart, so it reads as
// "- 13 -" does. The tags are left alone: "x265-10-bit" holds no episode.
func spaceGluedNumber(s string) string {
	title := s
	if i := strings.IndexAny(s, "[("); i >= 0 {
		title = s[:i]
	}
	m := reGluedNumber.FindStringSubmatchIndex(title)
	if m == nil || tagNumbers[atoi(title[m[4]:m[5]])] || HasTag(title[:m[3]]) || reExtraEnd.MatchString(title[:m[3]]) || strings.HasPrefix(strings.ToLower(title[m[8]:]), "bit") {
		return s
	}
	end := m[5]
	if m[7] > 0 {
		end = m[7]
	}
	return s[:m[3]] + " - " + s[m[4]:end] + " - " + s[m[8]:]
}

// QuotedFile is the video file a Usenet subject quotes next to its file
// counter ("[1/8] \"[Group] Show - 02 [1080p].mkv\""). The words around it
// win when they say anything the file's name does not ("Second Season").
func QuotedFile(name string) (string, bool) {
	c := rePostCounter.FindStringIndex(name)
	if c == nil || strings.Count(name, `"`) != 2 {
		return "", false
	}
	m := reQuotedFile.FindStringSubmatchIndex(name)
	if m == nil || c[0] > m[0] && c[0] < m[1] || !videoExt[strings.ToLower(name[m[4]:m[5]])] {
		return "", false
	}
	file := name[m[2]:m[5]]
	known := strings.Fields(CleanName("x " + file))
	for _, w := range strings.Fields(CleanName("x " + rePostCounter.ReplaceAllString(name[:m[0]]+" "+name[m[1]:], " "))) {
		if w != "yenc" && !slices.Contains(known, w) {
			return "", false
		}
	}
	return file, true
}
