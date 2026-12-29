package releasename

import (
	"regexp"
	"strings"
)

var (
	// reBareEpEnd matches the tail of a seasonless episode range such as
	// "-E16", "-16", "~E16", ".to.E16", "-E16END", or "v2-E16v2".
	reBareEpEnd = regexp.MustCompile(`(?i)^([._\s]?)(?:[-~–]|to)[._\s]?(Episode` + sep + `?|[Ee]p?\.?)?(\d{1,4})(?:v(\d))?(END)?\b`)
	// reBareEndWord matches batch-ending words that follow a bare numeric
	// range ("E01-16.END", "E01-16.Batch").
	reBareEndWord = regexp.MustCompile(`(?i)^[\s._]*(?:END|Fin|Final|Complete|Batch)\b`)
)

// bareEpisodeMatch reads a seasonless episode ("E01", "EP01v2") or episode
// range ("E01-E16", "E01-16.END", "E01.to.E16", "E01~E16"). When the second
// number has no "E"/"Ep"/"Episode" prefix, it counts as a range only when it
// is not separated by a space, is not a channel count or tag/year number, and
// ends the name or is followed by a known tag or end word.
func bareEpisodeMatch(s string) (eps []int, fix int, start, end int, ok bool) {
	m := reBareEp.FindStringSubmatchIndex(s)
	if m == nil {
		return nil, 0, 0, 0, false
	}
	first := atoi(s[m[2]:m[3]])
	start, end = m[0], m[1]
	eps = []int{first}
	if m[4] >= 0 {
		fix = atoi(s[m[4]:m[5]]) - 1
	}
	tail := s[m[1]:]
	if em := reBareEpEnd.FindStringSubmatchIndex(tail); em != nil {
		sepBefore := tail[em[2]:em[3]]
		hasE := em[4] >= 0
		secondStr := tail[em[6]:em[7]]
		second := atoi(secondStr)
		hasGluedEnd := em[10] >= 0
		after := tail[em[1]:]
		valid := second > first &&
			!isYearNum(secondStr) &&
			!tagNumbers[second] &&
			(after == "" || !strings.ContainsAny(after[:1], "pPiI"))
		if valid && !hasE {
			valid = !strings.Contains(sepBefore, " ") &&
				!reListChannels.MatchString(after) &&
				(hasGluedEnd || knownNext(after) || reBareEndWord.MatchString(after))
		}
		if valid {
			if sp := span(first, second); sp != nil {
				eps = sp
				end = m[1] + em[1]
				if em[8] >= 0 {
					fix = max(fix, atoi(tail[em[8]:em[9]])-1)
				}
			}
		}
	}
	return eps, fix, start, end, true
}
