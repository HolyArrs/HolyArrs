package importer

import (
	"path/filepath"
	"slices"
	"strings"
)

// movedUp finds the files whose numbers have moved up because their folder
// holds a song the chosen Pressing lacks: "04 - Night Train" is track 3 when
// "03 - Hidden Tune" stands in its place.
type movedUp struct {
	tracks []Track
	artist string // folded
	names  *folderNames
	discs  int
	at     map[[2]int]int            // the place in tracks of a disc and number
	keys   []string                  // by place in tracks, its songKey
	plain  []string                  // by place in tracks, its folded name
	cores  [][]rune                  // by place in tracks, its titleCore
	twins  map[writtenOn]int         // how many tracks of a disc have one title
	dirs   map[string]map[string]int // by folder and path, what of answers
}

type writtenOn struct {
	disc int
	key  string
}

func newMovedUp(tracks []Track, artist string, names *folderNames) *movedUp {
	m := &movedUp{tracks: tracks, artist: fold(artist), names: names, discs: 1, at: map[[2]int]int{}, twins: map[writtenOn]int{}, dirs: map[string]map[string]int{}}
	for i, tr := range tracks {
		m.discs = max(m.discs, tr.Disc)
		if _, ok := m.at[[2]int{tr.Disc, tr.Number}]; !ok {
			m.at[[2]int{tr.Disc, tr.Number}] = i
		}
		key := songKey(tr.Name)
		m.keys, m.plain = append(m.keys, key), append(m.plain, foldAnd(tr.Name))
		m.cores = append(m.cores, titleCore(tr.Name))
		m.twins[writtenOn{tr.Disc, key}]++
	}
	return m
}

// noTrack marks a song that stands in the place of a moved file's track.
const noTrack = -1

// of is for a file whose number is that of no track, or of one with another
// title: the place in tracks of the track it really is, or noTrack when it is
// none. ok is false when the folder proves nothing and the usual rules hold.
func (m *movedUp) of(p string) (place int, ok bool) {
	dir := filepath.Dir(p)
	known, done := m.dirs[dir]
	if !done {
		known = m.read(m.names.folder(dir, m.discs))
		m.dirs[dir] = known
	}
	if place, ok = known[p]; !ok {
		place = noTrack
	}
	return place, ok
}

func (m *movedUp) read(ff *folderFiles) map[string]int {
	if ff.mixed {
		return nil
	}
	titled, exact := map[int][]*namedFile{}, map[*namedFile]bool{}
	for _, i := range m.at {
		if fs := m.titled(ff, i); len(fs) > 0 {
			titled[i] = fs
			for _, f := range fs {
				exact[f] = true
			}
		}
	}
	if len(titled) == 0 {
		return nil
	}
	foreign := map[[2]int]bool{}
	for at, fs := range ff.byNum {
		if slices.ContainsFunc(fs, m.foreign) {
			foreign[at] = true
		}
	}
	out := map[string]int{}
	for i, fs := range titled {
		tr := m.tracks[i]
		holders := ff.byNum[[2]int{tr.Disc, tr.Number}]
		if len(holders) == 0 || !m.proven(tr, fs[0].num, foreign, titled) || slices.ContainsFunc(holders, func(f *namedFile) bool { return !m.givesWay(f, i, exact[f]) }) {
			continue
		}
		for _, f := range holders {
			if _, ok := out[f.path]; !ok {
				out[f.path] = noTrack
			}
		}
		for _, f := range fs {
			out[f.path] = i
		}
	}
	return out
}

// titled are the files with exactly the title of a track. They count only when
// all have one number, higher than the track's, and nothing says they are
// something else.
func (m *movedUp) titled(ff *folderFiles, i int) []*namedFile {
	tr, key := m.tracks[i], m.keys[i]
	if m.twins[writtenOn{tr.Disc, key}] > 1 {
		return nil
	}
	var out []*namedFile
	for f, rest := range ff.byTitle[key] {
		if f.disc != tr.Disc || rest != "" && rest != m.artist {
			continue
		}
		if f.num <= tr.Number || len(out) > 0 && out[0].num != f.num {
			return nil
		}
		if own, ok := m.at[[2]int{f.disc, f.num}]; ok && !f.otherTitle(m.tracks[own].Name) {
			return nil
		}
		if tag := m.names.titleTag(f); tag != "" && songKey(tag) != key {
			return nil
		}
		out = append(out, f)
	}
	return out
}

// givesWay says neither the name nor the title tag of a file speaks for the
// track whose number it has. When the name is only close to the track's, the
// number decides: "04 - Harbor" is track 4, "Harbour", also beside
// "05 - Harbour". A file with exactly the title of another track is that one,
// however close the two are ("Part 1", "Part 2").
func (m *movedUp) givesWay(f *namedFile, i int, exact bool) bool {
	name := m.tracks[i].Name
	if fold(f.text) == m.artist || !f.otherTitle(name) {
		return false
	}
	if exact {
		return true
	}
	if f.resembles(m.cores[i]) {
		return false
	}
	tag := &namedFile{text: m.names.titleTag(f)}
	return tag.text == "" || tag.otherTitle(name) && !tag.resembles(m.cores[i])
}

// foreign says the file has a title, and it is that of no track, nor close to
// one: a misspelled track is no extra song.
func (m *movedUp) foreign(f *namedFile) bool {
	if fold(f.text) == m.artist || slices.ContainsFunc(f.titles(), numberWord.MatchString) {
		return false
	}
	if own, ok := m.at[[2]int{f.disc, f.num}]; ok && !f.otherTitle(m.tracks[own].Name) {
		return false
	}
	text := foldAnd(f.text)
	return !slices.ContainsFunc(m.plain, func(k string) bool {
		return len(k) >= 3 && strings.Contains(text, k)
	}) && !f.resembles(m.cores...)
}

// proven says the songs that are no track explain why the file of tr has the
// number num: there are enough of them in front of it, and the unknown titles
// are not just another language. A translated album with the original song as a
// bonus looks the same but for that: none of its other tracks is found under
// its own title either.
func (m *movedUp) proven(tr Track, num int, foreign map[[2]int]bool, titled map[int][]*namedFile) bool {
	_, inside := m.at[[2]int{tr.Disc, num}]
	before := 0
	for at := range foreign {
		if at[0] != tr.Disc {
			continue
		}
		if at[1] < num {
			before++
		}
		if i, ok := m.at[at]; ok && titled[i] == nil && (!inside || at[1] > tr.Number && at[1] < num) {
			return false
		}
	}
	return before >= num-tr.Number
}
