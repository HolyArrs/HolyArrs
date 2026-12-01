package releasename

import "strings"

// hasFrenchSubsTag reports whether a release name says French subtitles come
// with it (VOSTFR, SUBFRENCH, "French subs"): the video is not French, and
// the release is no English-subtitled one. "Multi Subs" releases carry every
// subtitle track, English among them, so a French tag next to it does not
// count. line is the lowercased, space-padded name; has tests its tag words.
func hasFrenchSubsTag(line string, has func(words ...string) bool) bool {
	for _, w := range []string{" multi sub", " multisub", " multi-sub", " multi subtitle"} {
		if strings.Contains(line, w) {
			return false
		}
	}
	if has("vostfr", "subfrench", "subfr", "frsub", "frsubs") {
		return true
	}
	for _, w := range []string{" french sub ", " french subs ", " french subtitle ", " french subtitles "} {
		if strings.Contains(line, w) {
			return true
		}
	}
	return false
}
