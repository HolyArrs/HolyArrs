package shows

import (
	"regexp"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// A file's episode name can be the one of the episode its numbers give
// while neither matches the usual way (#2967): the details source holds a
// stand-in ("Episode 1", "100"), or writes the part another way. Both
// checks only confirm the numbered episode, they never move a file.

var (
	// rePartTail is a part number ending a name: "(2)", "(Part 2)", ", Part
	// II", ", Episode II".
	rePartTail = regexp.MustCompile(`(?i)^(.*?[^\s,:;(-])(?:\s*\(\s*(?:(?:part|pt\.?)\s*)?` + partToken + `\s*\)|[\s,:;-]+(?:part|pt\.?|episode)\s+` + partToken + `)$`)
	// reRomanTail is a Roman numeral ending a name: "Dreamland II".
	reRomanTail = regexp.MustCompile(`(?i)^(.*?[^\s,:;-])[\s,:;-]+([ivx]{1,5})$`)
)

const partToken = `([0-9]{1,2}|[ivx]{1,5}|one|two|three|four|five|six|seven|eight|nine|ten)`

// writtenPart is the name before the part number and that number; 0 when
// the name ends in none.
func writtenPart(name string) (string, int) {
	m := rePartTail.FindStringSubmatch(name)
	if m == nil {
		return "", 0
	}
	base, n := m[1], releasename.PartValue(m[2]+m[3])
	// "Dreamland II (2)" says the part twice.
	if r := reRomanTail.FindStringSubmatch(base); r != nil && releasename.PartValue(r[2]) == n {
		base = r[1]
	}
	return plainTitle(base), n
}

// samePart says the file's name and the one episode of set are one name
// with the same part number, written apart.
func (x *episodeIndex) samePart(set []int, names fileNames) bool {
	if len(set) != 1 {
		return false
	}
	base, n := writtenPart(names.text)
	other, m := writtenPart(x.eps[set[0]].Name)
	return n > 0 && n == m && base != "" && base == other
}

// sameStandIn says every episode of set has a stand-in for a name and the
// file carries those very stand-ins, one for each: they say nothing beyond
// the numbers, and nothing against them.
func (x *episodeIndex) sameStandIn(set []int, names fileNames) bool {
	titles := names.forCount(len(set))
	if len(set) == 0 || len(titles) != len(set) {
		return false
	}
	for j, i := range set {
		if x.names[i].Plain != "" || plainTitle(x.eps[i].Name) != titles[j].Plain {
			return false
		}
	}
	return true
}
