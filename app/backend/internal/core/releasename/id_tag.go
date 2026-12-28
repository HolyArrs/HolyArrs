package releasename

import (
	"regexp"
	"strings"
)

// reIDTag is a media ID tag as Plex, Jellyfin and the old apps write it:
// "{tmdb-78}", "[imdbid-tt0083658]", "[tvdbid=12345]".
var reIDTag = regexp.MustCompile(`(?i)\s*[\[{(]\s*(?:tmdb|tvdb|imdb|tvmaze)(?:id)?[-_=: ]?[a-z]*\d+\s*[\]})]`)

// reGluedIDTag is one with a word straight after it, which needs a space then.
var reGluedIDTag = regexp.MustCompile(reIDTag.String() + `\b`)

// reIDTagGroup is what HolyArrs before 1.4.18 ("78}", "tmdbid-78") and Sonarr
// ("tt0083658") read as the group of a name ending in an ID tag.
var reIDTagGroup = regexp.MustCompile(`(?i)^(?:(?:tmdb|tvdb|imdb|tvmaze)(?:id)?[-=:][a-z]*\d+|tt\d{7,8}|(?:tt)?\d+\})$`)

// CutIDTags takes the media ID tags out of a name.
func CutIDTags(name string) string {
	if !strings.ContainsAny(name, "{[(") || !reIDTag.MatchString(name) {
		return name // nearly every name
	}
	return reIDTag.ReplaceAllString(reGluedIDTag.ReplaceAllString(name, "$0 "), "")
}

// IsIDTagGroup says g is the rest of an ID tag, not a group.
func IsIDTagGroup(g string) bool { return reIDTagGroup.MatchString(g) }
