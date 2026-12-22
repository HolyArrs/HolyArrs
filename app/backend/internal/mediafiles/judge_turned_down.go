package mediafiles

import (
	"strings"
)

// fileExtensions are what a blocklist or an indexer may leave on a release
// name that the other writes without (a file name against a torrent title).
// There is no ".ts": a name ending in TS is a telesync, not a stream file,
// and stripping it would make that release the one without the tag.
var fileExtensions = []string{".mkv", ".mp4", ".m4v", ".avi", ".wmv", ".nzb", ".torrent"}

// turnedDownKey is a name as turned down releases are compared: separators
// and case do not count, but a plus does, since it names another release
// (HDR10+ is not HDR10, DD+ is not DD).
func turnedDownKey(name string) string {
	return releaseKey(strings.ReplaceAll(withoutExtension(name), "+", "plus"))
}

// withoutExtension drops a trailing video, NZB or torrent extension.
func withoutExtension(name string) string {
	lower := strings.ToLower(name)
	for _, e := range fileExtensions {
		if strings.HasSuffix(lower, e) {
			return name[:len(name)-len(e)]
		}
	}
	return name
}

// turnedDownBefore says a Release is one the Slot was turned down for. The
// list holds names and info hashes. A name counts as the same when only its
// case, separators or a file extension differ: another indexer posts one
// release under a title written with dots or spaces, and the old apps keep
// the name of the file they grabbed. A plus is no separator. An info hash is
// the same whatever its case.
func turnedDownBefore(turnedDown []string, name, infoHash string) bool {
	key := turnedDownKey(name)
	for _, t := range turnedDown {
		if t == name || infoHash != "" && strings.EqualFold(t, infoHash) {
			return true
		}
		if key != "" && turnedDownKey(t) == key {
			return true
		}
	}
	return false
}
