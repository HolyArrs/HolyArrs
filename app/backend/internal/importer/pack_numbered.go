package importer

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// numberedRe reads the episode number a file of a season pack leads with
// when its name gives no SxxEyy: "01. Title", "01 - Title", "E01 Title".
var numberedRe = regexp.MustCompile(`(?i)^(?:e|ep|episode)?[ ._-]*0*(\d{1,3})(?:[ ._-]+(.*))?$`)

// packSeasonOf gives the season a pack name holds when it holds exactly
// one ("Show.S01.2160p.BluRay"), else 0. Only then does a bare number in a
// file name say which episode the file is.
func packSeasonOf(name string) int {
	if name == "" {
		return 0
	}
	p := releasename.Parse(name, releasename.Hints{Show: true})
	if !p.IsShow() || !mediafiles.IsPack(p) || p.Show.Conf != releasename.Sure || len(p.Show.Seasons) != 1 ||
		len(p.Show.Episodes) > 0 || len(p.Show.Absolute) > 0 || p.Show.Seasons[0] < 1 {
		return 0
	}
	return p.Show.Seasons[0]
}

// packEpisodeNumber gives the episode of season that stem, a file name
// with no SxxEyy, holds: the number it leads with when that episode exists
// and the title after it names no other episode, or else the one episode
// whose title the whole name is. It gives 0 when neither is sure.
func packEpisodeNumber(stem string, season int, eps []Episode) int {
	byName := map[string][]int{}
	has := map[int]bool{}
	for _, e := range eps {
		if e.Ref.Season != season {
			continue
		}
		has[e.Ref.Episode] = true
		if n := plainTitle(e.Name); n != "" {
			byName[n] = append(byName[n], e.Ref.Episode)
		}
	}
	if m := numberedRe.FindStringSubmatch(stem); m != nil {
		n, _ := strconv.Atoi(m[1])
		if !has[n] {
			return 0
		}
		for _, other := range byName[plainTitle(m[2])] {
			if other != n {
				return 0
			}
		}
		return n
	}
	if named := byName[plainTitle(stem)]; len(named) == 1 {
		return named[0]
	}
	return 0
}

// plainTitle is an episode title in lower case with only its words, so
// "The Long-Road" and "the long road" compare equal.
func plainTitle(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

// packEpisodeName is the pack's name with its season ("S01", "Season 1")
// turned into the episode's ("S01E03"), so the file is matched, named and
// judged by the pack's show and quality. It is "" when the pack's name
// does not give the season that way.
func packEpisodeName(pack string, season, episode int) string {
	re := regexp.MustCompile(`(?i)\b(?:s|season[ ._-]*)0*` + strconv.Itoa(season) + `\b`)
	loc := re.FindStringIndex(pack)
	if loc == nil {
		return ""
	}
	return pack[:loc[0]] + fmt.Sprintf("S%02dE%02d", season, episode) + pack[loc[1]:]
}

// packNumbered gives the name a video in a one-season pack is matched and
// recorded by when its own name gives no episode numbers ("01. The Long
// Road.mkv" in "Show.S01.2160p.BluRay.REMUX-GRP"), or "". Samples and
// bonus videos are never taken for an episode.
func (t ShowTarget) packNumbered(source string) string {
	season := packSeasonOf(t.ReleaseName)
	if season == 0 || !videoExt[strings.ToLower(filepath.Ext(source))] || extraName(source) {
		return ""
	}
	if own := releasename.Parse(filepath.Base(source), releasename.Hints{Show: true}); own.IsShow() || isSample(source, own) {
		return ""
	}
	n := packEpisodeNumber(releaseStem(source), season, t.Episodes)
	if n == 0 {
		return ""
	}
	return packEpisodeName(t.ReleaseName, season, n)
}

// packStep is the quality step the Import files by hand list shows for a
// file: its own name's, or the one-season pack folder's when it gives none.
func packStep(path string, p releasename.Result) string {
	dir := filepath.Base(filepath.Dir(path))
	if step := mediafiles.StepFor(p); step != "" || packSeasonOf(dir) == 0 {
		return step
	}
	return mediafiles.StepFor(withReleaseQuality(p, releasename.Parse(dir, releasename.Hints{Show: true})))
}

// packGuess is the parse the Import files by hand list guesses a file's
// episode from: "01. Title.mkv" in a one-season pack folder is read by its
// number, which the person still confirms.
func packGuess(path string, size int64, refs []mediafiles.EpisodeRef) releasename.Result {
	sp := releasename.Parse(filepath.Base(path), releasename.Hints{Size: size, Show: true})
	dir := filepath.Base(filepath.Dir(path))
	season := packSeasonOf(dir)
	if sp.IsShow() || season == 0 {
		return sp
	}
	eps := make([]Episode, len(refs))
	for i, r := range refs {
		eps[i] = Episode{Ref: r}
	}
	if n := packEpisodeNumber(releaseStem(path), season, eps); n > 0 {
		return releasename.Parse(packEpisodeName(dir, season, n), releasename.Hints{Size: size, Show: true})
	}
	return sp
}

// byHandEpisode gives the Library path, the recorded name and the parse of
// a file imported by hand into episode e. A file picked from a one-season
// pack folder takes the pack's quality where its own name gives none, as
// an import of the download would.
func (t ShowTarget) byHandEpisode(lib, src string, e Episode, p releasename.Result) (string, string, releasename.Result) {
	if pack := filepath.Base(filepath.Dir(src)); packSeasonOf(pack) > 0 {
		t.ReleaseName, t.Episodes = pack, []Episode{e}
	}
	target := filepath.Join(lib, filepath.FromSlash(t.episodePath(p, src, []Episode{e})))
	release, p := t.episodeName(src, p)
	return target, release, p
}
