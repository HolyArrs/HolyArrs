package importer

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// A movie ripped to two discs comes as CD1 and CD2 (or disc, part, pt). Each
// file alone plays far short of the movie, so it is not the wrong movie: the
// card says what the download holds instead.

// partToken is the part number in a file or folder name.
var partToken = regexp.MustCompile(`(?i)(^|[^a-z])(cd|disc|disk|part|pt)[ ._-]?([0-9]+)`)

// splitPartOf splits a video's path inside the download into the name its
// parts share and its own part number; 0 when it names no part.
func splitPartOf(root, file string) (key string, n int) {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return "", 0
	}
	rel = strings.ToLower(filepath.ToSlash(strings.TrimSuffix(rel, filepath.Ext(rel))))
	found := partToken.FindAllStringSubmatch(rel, -1)
	if len(found) == 0 {
		return "", 0
	}
	n, _ = strconv.Atoi(found[len(found)-1][3])
	return partToken.ReplaceAllString(rel, "${1}#"), n
}

// splitMovieWhy says that main is one of several numbered parts in the
// download that together play as long as the movie; "" when it is not. Every
// part's length must be known, so a short or broken file keeps its own reason.
func splitMovieWhy(root, main string, cands []Candidate, secs int, minutes int, inspect func(string) map[string]any) string {
	key, n := splitPartOf(root, main)
	if n == 0 || secs <= 0 {
		return ""
	}
	parts := map[int]int{n: secs}
	for _, c := range cands {
		if c.Path == main || !videoExt[candidateExt(c.Path)] {
			continue
		}
		k, m := splitPartOf(root, c.Path)
		if m == 0 || k != key || parts[m] != 0 {
			continue
		}
		s := factInt(inspect(c.Path), "runtime_seconds")
		if s <= 0 {
			return ""
		}
		parts[m] = s
	}
	total := 0
	for _, s := range parts {
		total += s
	}
	if len(parts) < 2 || LengthOff(map[string]any{"runtime_seconds": total}, minutes) != "" {
		return ""
	}
	return fmt.Sprintf("the movie is in %d files that play %d min together; HolyArrs keeps one file for a movie, so join them into one or pick another release", len(parts), (total+30)/60)
}
