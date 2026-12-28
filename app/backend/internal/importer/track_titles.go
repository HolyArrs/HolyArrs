package importer

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// numberWord is what a ripper writes for a track it has no title for, such as
// "Track" in "03 - Track 03".
var numberWord = regexp.MustCompile(`(?i)^(?:(?:unknown|audio|cd)\s*)*(?:track|title|titel|titre|t[ií]tulo|piste|pista|traccia|spur|faixa|unknown|untitled|audio)?[\s\d._#()\[\]-]*$`)

// fileTitles are the titles a file name may give its track: what follows the
// number, then what follows each " - " in it, as in "03 - Lab Band - Dawn".
func fileTitles(base string) []string {
	rest := base
	if m := leadNum.FindStringIndex(base); m != nil {
		rest = base[m[1]:]
	} else if m := midNum.FindStringIndex(base); m != nil {
		rest = base[m[1]:]
	}
	rest = strings.TrimLeft(rest, " \t-_.)]")
	out := []string{rest}
	for {
		_, after, ok := strings.Cut(rest, " - ")
		if !ok {
			return out
		}
		rest = after
		out = append(out, rest)
	}
}

// otherTitle says a file name gives a title, and that title is not name, also
// not a cut or longer writing of it. It says nothing about a translated or
// misspelled title: only another file can tell those from another song.
func otherTitle(base, name string) bool {
	n, a := fold(name), foldAnd(name)
	if n == "" || strings.Contains(fold(base), n) || strings.Contains(foldAnd(base), a) {
		return false
	}
	for _, t := range fileTitles(base) {
		if numberWord.MatchString(t) || sameSong(t, name) || strings.HasPrefix(n, fold(t)) || strings.HasPrefix(a, foldAnd(t)) {
			return false
		}
	}
	return true
}

// besideTitles knows which tracks of an album the files of a folder name by
// title under another number: the mark of a folder whose numbers have moved up
// because it holds a song the chosen Pressing lacks.
type besideTitles struct {
	tracks []Track
	list   func(dir string) []string // the files of a folder
	dirs   map[string]map[int]bool   // by folder: the tracks named so, by place in tracks
	byName map[string][]int
}

func newBesideTitles(tracks []Track, list func(dir string) []string) *besideTitles {
	return &besideTitles{tracks: tracks, list: list, dirs: map[string]map[int]bool{}}
}

// plannedTitles reads the files of one plan.
func plannedTitles(cands []Candidate, tracks []Track) *besideTitles {
	var byDir map[string][]string
	return newBesideTitles(tracks, func(dir string) []string {
		if byDir == nil {
			byDir = map[string][]string{}
			for _, c := range cands {
				d := filepath.Dir(c.Path)
				byDir[d] = append(byDir[d], c.Path)
			}
		}
		return byDir[dir]
	})
}

// filesOfFolder lists the files of a folder on disk.
func filesOfFolder(dir string) []string {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(es))
	for _, e := range es {
		if !e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// takes says the file p may not have the track at disc and num for its number
// alone: its name gives another title, and a file beside it with another
// number has exactly this track's title.
func (b *besideTitles) takes(p string, disc, num int) bool {
	i := slices.IndexFunc(b.tracks, func(tr Track) bool { return tr.Disc == disc && tr.Number == num })
	base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	if i < 0 || !otherTitle(base, b.tracks[i].Name) {
		return false
	}
	dir := filepath.Dir(p)
	named, ok := b.dirs[dir]
	if !ok {
		named = b.named(dir)
		b.dirs[dir] = named
	}
	return named[i]
}

func (b *besideTitles) named(dir string) map[int]bool {
	discs := 1
	if b.byName == nil {
		b.byName = map[string][]int{}
		for i, tr := range b.tracks {
			if k := fold(songName(tr.Name)); k != "" {
				b.byName[k] = append(b.byName[k], i)
			}
		}
	}
	for _, tr := range b.tracks {
		discs = max(discs, tr.Disc)
	}
	out := map[int]bool{}
	for _, p := range b.list(dir) {
		base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		if !IsAudio(filepath.Ext(p)) || IsAppleDouble(filepath.Base(p)) {
			continue
		}
		disc, num := numberOf(base, discs)
		if d := discOf(p); d > 0 && disc == 0 {
			disc = d
		}
		if num == 0 {
			continue
		}
		for _, t := range fileTitles(base) {
			var hits []int
			for _, i := range b.byName[fold(songName(t))] {
				if disc == 0 || b.tracks[i].Disc == disc {
					hits = append(hits, i)
				}
			}
			// Two tracks with the title, or a number whose own track starts with
			// it ("Dawn" on "Dawn, Part 2"), leave open which one the file is.
			if len(hits) == 1 && b.tracks[hits[0]].Number != num && !b.numberFits(disc, num, discs, t) {
				out[hits[0]] = true
			}
		}
	}
	return out
}

// numberFits says the track at disc and num starts with title.
func (b *besideTitles) numberFits(disc, num, discs int, title string) bool {
	for _, tr := range b.tracks {
		if tr.Number == num && (tr.Disc == disc || disc == 0 && discs == 1) && strings.HasPrefix(fold(tr.Name), fold(songName(title))) {
			return true
		}
	}
	return false
}
