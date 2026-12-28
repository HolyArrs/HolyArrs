package releasename

import (
	"regexp"
	"strings"
)

// reIDTag is a media ID tag as Plex, Jellyfin and the old apps write it:
// "{tmdb-78}", "[imdbid-tt0083658]", "[tvdbid=12345]", "[tt0083658]".
var reIDTag = regexp.MustCompile(`(?i)\s*[\[{(]\s*(?:(?:tmdb|tvdb|imdb|tvmaze)(?:id)?[-_=: ]?[a-z]*\d+|tt\d{7,8})\s*[\]})]`)

// reIDTagGroup is what HolyArrs before 1.4.18 ("78}", "tmdbid-78") and Sonarr
// ("tt0083658") read as the group of a name ending in an ID tag.
var reIDTagGroup = regexp.MustCompile(`(?i)^(?:(?:tmdb|tvdb|imdb|tvmaze)(?:id)?[-_=:]?[a-z]*\d+|tt\d{7,8}|(?:tt)?\d+\})$`)

// CutIDTags takes the media ID tags out of a name.
func CutIDTags(name string) string {
	if !strings.ContainsAny(name, "{[(") || !reIDTag.MatchString(name) {
		return name // nearly every name
	}
	return cutTags(reIDTag, name)
}

// cutTags takes what re matches out of name, and leaves a space where the next
// part had none: "(1982) {tmdb-78}[Bluray-1080p]" is "(1982) [Bluray-1080p]".
func cutTags(re *regexp.Regexp, name string) string {
	var b strings.Builder
	at := 0
	for _, m := range re.FindAllStringIndex(name, -1) {
		b.WriteString(name[at:m[0]])
		at = m[1]
		if at < len(name) && !strings.ContainsRune(" -", rune(name[at])) {
			b.WriteByte(' ')
		}
	}
	return b.String() + name[at:]
}

// IsIDTagGroup says g is the rest of an ID tag, not a group.
func IsIDTagGroup(g string) bool { return reIDTagGroup.MatchString(g) }
