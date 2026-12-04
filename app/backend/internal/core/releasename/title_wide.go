package releasename

import (
	"strconv"
	"strings"
)

// wideTitle reads "The.Italian.Job.2003.1080p": a language word inside the
// title ends the title early ("The"), and the year is lost behind plain
// title words. When the first tag is a language word and only plain words
// stand between it and a year, the words up to the year are a second
// reading of the title; matching tries it when the first reading names no
// Title of the library, like the old apps, which end the title at the year.
func wideTitle(toks []string, first int) (string, int) {
	if first < 1 || first >= len(toks) || !isLangWord(toks[first]) {
		return "", 0
	}
	for j := first + 1; j < len(toks)-1; j++ {
		t := strings.ToLower(toks[j])
		if reYear.MatchString(t) {
			y, _ := strconv.Atoi(t)
			if y > nextYear {
				return "", 0
			}
			return strings.Join(latinRun(toks[:j]), " "), y
		}
		if !plainWord(t) {
			return "", 0
		}
	}
	return "", 0
}
