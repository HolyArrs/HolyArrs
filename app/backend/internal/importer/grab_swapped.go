package importer

import (
	"regexp"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// reTwoParts matches the colon or spaced dash between the two parts of a name.
var reTwoParts = regexp.MustCompile(`:\s+|\s+[-–—]\s+`)

// grabbedSwappedName takes the file of a grabbed download that writes the two
// parts of the movie's name the other way round ("Robby Muller Living The
// Light" for "Living the Light: Robby Müller"). The grab ties the release to
// the movie, so this needs the movie's own year and no other movie by that
// name, and is never surer than likely (#2969).
func grabbedSwappedName(c Candidate, p releasename.Result, t Target, names []string) (mediafiles.Match, bool) {
	rp := releasename.Parse(t.ReleaseName, releasename.Hints{})
	title, year := p.Title.Value, p.Year.Value
	if strings.TrimSpace(title) == "" {
		title = rp.Title.Value // the file names nothing: the release does
	}
	if year == 0 {
		year = rp.Year.Value
	}
	if t.Year == 0 || year != t.Year || !swappedName(title, names) || namesOther(c.Path, p, t.Others) {
		return mediafiles.Match{}, false
	}
	return mediafiles.Match{
		Title:  &mediafiles.TitleRef{ID: t.TitleID, Name: t.TitleName, Aliases: t.Aliases, Year: t.Year},
		Conf:   releasename.Likely,
		Detail: "the movie the download was grabbed for (" + t.TitleName + ", its name's parts swapped)",
	}, true
}

// swappedName reports a title that is one of the names with its two parts the
// other way round. A name with no such parts, or more than two, never does.
func swappedName(title string, names []string) bool {
	want := releasename.CleanName(title)
	if want == "" {
		return false
	}
	for _, n := range names {
		if parts := reTwoParts.Split(n, -1); len(parts) == 2 && releasename.SameName(parts[1]+" "+parts[0], want) {
			return true
		}
	}
	return false
}
