package mediafiles

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

var (
	// notWholeShow is a word, in a clean name, that says the Release is not the
	// show itself, beside those of releasename.HasExtraWord: a movie, an extra,
	// or one part of it.
	notWholeShow = regexp.MustCompile(` (?:movies|films?|ovas|oads|gekijou?ban|劇場版|ost|soundtrack|trailers?|teasers?|samples?|extras?|featurettes?|bonus|(?:seasons?|cours?|parts?|pt|half|vol(?:ume)?) ?\d*|(?:dis[ck]|cd) ?\d+) `)
	// someEpisodes is a run of numbers or a number alone in brackets: "[01-06]",
	// "(Episodes 1 to 6)", "[05]". It holds those, not the whole show.
	someEpisodes = regexp.MustCompile(`(?i)[\[(\s]\d{1,4}(?:v\d)?\s*(?:[-–—~+&,/]|to|of)\s*\d{1,4}(?:v\d)?(?:END|FIN)?(?:[\])\s]|$)|[\[(]\s*\d{1,3}(?:v\d)?\s*[\])]`)
	// oneVideoFile is a name with a video's ending: one file, not a pack.
	oneVideoFile = regexp.MustCompile(`(?i)^\.(?:mkv|mp4|m4v|avi|ts|m2ts|wmv|mov|webm|mpe?g)$`)
	packWords    = map[string]bool{"complete": true, "batch": true}
)

// wholeShow reads a name that gives no season and no episode as the whole of
// a show in lib, when it is written as show packs are: a [group] in front
// ("[Group] Show [1080p]"), a pack word in brackets ("Show (Complete)
// (1080p)"), or both. p is the name as it stands, a movie's, and is what comes
// back in any doubt: the name is not that of exactly one show, a movie in lib
// has it too, its year is not the show's, or it says it is only a part of the
// show or no video.
func wholeShow(p releasename.Result, lib []TitleRef) releasename.Result {
	if p.Kind.Value != "movie" || p.Show != nil || !namesVideo(p) || oneVideoFile.MatchString(path.Ext(p.Original)) {
		return p
	}
	name, pack := withoutPackWord(releasename.StripSitePrefix(p.Original))
	group, rest := "", name
	if g := reGroupSpan.FindString(name); strings.HasPrefix(name, "[") && strings.HasPrefix(name, g) && g != "" && !releasename.HasTag(g[1:len(g)-1]) {
		group, rest = strings.TrimSpace(g[1:len(g)-1]), name[len(g):]
	}
	if group == "" && !pack {
		return p
	}
	bare := p
	if pack { // "[Batch]" is not the end of the title, nor the group
		if bare = releasename.Parse(name, releasename.Hints{Show: true}); bare.Show != nil {
			return p
		}
	}
	names := titleReadings(bare)
	again, _ := readAgain(name)
	called := func(t *TitleRef) string {
		if i := slices.IndexFunc(names, func(n string) bool { return nameMatch(t, n) }); i >= 0 {
			return names[i]
		}
		return again.nameOf(t)
	}
	var show *TitleRef
	title := ""
	for i := range lib {
		if t := &lib[i]; t.Kind == "show" {
			if n := called(t); n != "" {
				if show != nil {
					return p
				}
				show, title = t, n
			}
		}
	}
	// What the name says beside the title, wherever it stands.
	beside := strings.Replace(" "+releasename.CleanName(rest)+" ", " "+title+" ", "  ", 1)
	if show == nil || p.Year.Value > 0 && p.Year.Value != show.Year ||
		someEpisodes.MatchString(rest) || notWholeShow.MatchString(beside) || releasename.HasExtraWord(beside) ||
		slices.ContainsFunc(lib, func(t TitleRef) bool { return t.Kind != "show" && t.Kind != "artist" && called(&t) != "" }) {
		return p
	}
	if i := slices.IndexFunc(show.Names(), func(n string) bool { return releasename.CleanName(n) == title }); i >= 0 {
		title = show.Names()[i]
	}
	p.Title.Value, p.Group = title, bare.Group
	if p.Group.Value == "" && group != "" {
		p.Group = releasename.Field[string]{Value: group, Conf: releasename.Likely}
	}
	p.Kind = releasename.Field[string]{Value: releasename.KindComplete, Conf: releasename.Likely}
	p.Show = &releasename.ShowNumbers{Conf: releasename.Likely, NoSeason: true}
	return p
}

// namesVideo says the tags are a video's. Albums name an audio format, and
// often "WEB" beside it.
func namesVideo(p releasename.Result) bool {
	return p.Resolution.Value > 0 || p.Codec.Value != "" ||
		p.Source.Value != "" && (p.Audio.Format == "" || !strings.HasPrefix(p.Source.Value, "web"))
}

// withoutPackWord leaves out the brackets that hold "Complete" or "Batch",
// alone or beside tags, and says whether there were any. A bracket the name
// starts with is a group's, and a pack word outside brackets may be the title's.
func withoutPackWord(name string) (string, bool) {
	var b strings.Builder
	last := 0
	for _, loc := range reGroupSpan.FindAllStringIndex(name, -1) {
		words := strings.Fields(releasename.CleanName(name[loc[0]+1 : loc[1]-1]))
		if loc[0] == 0 || !slices.ContainsFunc(words, func(w string) bool { return packWords[w] }) ||
			slices.ContainsFunc(words, func(w string) bool { return !packWords[w] && !releasename.HasTag(w) }) {
			continue
		}
		b.WriteString(name[last:loc[0]] + " ")
		last = loc[1]
	}
	return b.String() + name[last:], last > 0
}

// severalSeasons says the regular episodes are of more than one season, as the
// show numbers them or as release names do.
func severalSeasons(eps []EpisodeRef) bool {
	season, named := 0, 0
	for _, e := range eps {
		if e.Season <= 0 {
			continue
		}
		n, _ := e.Named()
		if season > 0 && (e.Season != season || n != named) {
			return true
		}
		season, named = e.Season, n
	}
	return false
}
