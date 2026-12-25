package importer

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// matchByHand finds the Title of a file read as p: by the file's name, else by
// its folder's, else by a season's name in the file's name, else by the show
// folder further up, below roots. named is the season a name gave, 0 for the
// others.
func matchByHand(f *ByHandFile, p releasename.Result, refs []mediafiles.TitleRef, roots []string) (m mediafiles.Match, named int) {
	if m = mediafiles.MatchTitle(p, refs); m.Title != nil {
		return m, 0
	}
	if fp := releasename.Parse(filepath.Base(filepath.Dir(f.Path)), releasename.Hints{Size: f.Size}); fp.Title.Value != "" {
		if fm := mediafiles.MatchTitle(fp, refs); fm.Title != nil {
			return fm, 0
		}
	}
	if sm, season := bySeasonName(f, refs); sm.Title != nil {
		return sm, season
	}
	if sm := byShowFolder(f, refs, roots); sm.Title != nil {
		return sm, 0
	}
	return m, 0
}

// reFolderYears is a year range with no parentheses around it, which would
// otherwise stay in the show's name ("Show.2005-2017.HDRip").
var reFolderYears = regexp.MustCompile(`([\s._]((?:19|20)\d\d))\s?[-–]\s?(?:19|20)\d\d\b`)

// byShowFolder matches a file named by its numbers alone ("s01e04_Flood.avi")
// to the show its folders name, past season folders ("Season_01"). The nearest
// folder that gives a name decides, so a folder of another show is never
// skipped. The import places themselves (roots) name no show.
func byShowFolder(f *ByHandFile, refs []mediafiles.TitleRef, roots []string) mediafiles.Match {
	own := releasename.Parse(filepath.Base(f.Path), releasename.Hints{Size: f.Size})
	if own.Title.Value != "" || own.Show == nil || len(own.Show.Episodes) == 0 {
		return mediafiles.Match{}
	}
	for dir := filepath.Dir(f.Path); dir != filepath.Dir(dir) && !slices.Contains(roots, dir); dir = filepath.Dir(dir) {
		name := reFolderYears.ReplaceAllString(filepath.Base(dir), "$1")
		if fp := releasename.Parse(name, releasename.Hints{Size: f.Size, Show: true}); fp.Title.Value != "" {
			// The file is the episode, the folder only names its show: without
			// a season the folder alone would read as a movie. A year in it must
			// be the show's, as watched folders import this with nobody looking.
			own.Title, own.Year = fp.Title, fp.Year
			return mediafiles.MatchRelease(own, refs)
		}
	}
	return mediafiles.Match{}
}

// bySeasonName matches a file that names its show with a season's name
// ("Show Rising - 03") to the show. Only a name that needs the season's name
// to match counts, and one with a year or with no clear episode number ("Show
// Rising 3 1080p") may well be a movie, so it matches nothing.
func bySeasonName(f *ByHandFile, refs []mediafiles.TitleRef) (mediafiles.Match, int) {
	name, h := filepath.Base(f.Path), releasename.Hints{Size: f.Size, Show: true}
	plain, p := releasename.Parse(name, h), mediafiles.ParseForLibrary(name, h, refs)
	if !p.IsShow() || mediafiles.IsPack(p) || p.Year.Value > 0 || plain.Year.Value > 0 || !plain.IsShow() && p.Fix == 0 ||
		mediafiles.MatchTitle(plain, refs).Title != nil || p.Show == nil || len(p.Show.Seasons) != 1 {
		return mediafiles.Match{}, 0
	}
	return mediafiles.MatchTitle(p, refs), p.Show.Seasons[0]
}

// EpisodeFileNames is the names of the videos among files that are episodes,
// not samples, previews or other extras.
func EpisodeFileNames(files []Candidate) []string {
	var out []string
	for _, c := range files {
		name := filepath.Base(filepath.FromSlash(c.Path))
		if videoExt[candidateExt(c.Path)] && !extraName(c.Path) && !strings.Contains(strings.ToLower(name), "preview") &&
			!isSample(c.Path, releasename.Parse(name, releasename.Hints{Size: c.Size, Show: true})) {
			out = append(out, name)
		}
	}
	return out
}
