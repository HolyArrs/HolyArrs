package importer

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

var trailingYearSpanRe = regexp.MustCompile(`\s+\(?((?:19|20)\d{2})(?:\s*[-–]\s*(?:19|20)\d{2})?\)?$`)

// matchByHand finds the Title of a file read as p: by the file's name, else by
// its folder's (and, inside a Season folder, the folder above it), else by a
// season's name in the file's name. named is that season, 0 for the other two.
func matchByHand(f *ByHandFile, p releasename.Result, refs []mediafiles.TitleRef) (m mediafiles.Match, named int) {
	if m = mediafiles.MatchTitle(p, refs); m.Title != nil {
		return m, 0
	}
	dir := filepath.Dir(f.Path)
	pastSeason := false
	for range 2 {
		base := filepath.Base(dir)
		if base == "." || base == string(filepath.Separator) || base == "" {
			break
		}
		if fp := releasename.Parse(base, releasename.Hints{Size: f.Size, Show: p.IsShow() || pastSeason}); fp.Title.Value != "" {
			if fp.Show == nil && p.Show != nil {
				fp.Show = p.Show
			}
			if fm := mediafiles.MatchTitle(fp, refs); fm.Title != nil {
				return fm, 0
			}
			if fp.Year.Value == 0 {
				if ym := trailingYearSpanRe.FindStringSubmatchIndex(fp.Title.Value); ym != nil {
					y, _ := strconv.Atoi(fp.Title.Value[ym[2]:ym[3]])
					fp.Title.Value = strings.TrimSpace(fp.Title.Value[:ym[0]])
					fp.Year.Value = y
					if fm := mediafiles.MatchTitle(fp, refs); fm.Title != nil {
						return fm, 0
					}
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir || !seasonDirRe.MatchString(base) {
			break
		}
		dir = parent
		pastSeason = true
	}
	if sm, season := bySeasonName(f, refs); sm.Title != nil {
		return sm, season
	}
	return m, 0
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
