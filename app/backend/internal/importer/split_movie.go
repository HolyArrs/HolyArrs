package importer

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A movie ripped to two discs comes as CD1 and CD2. A movie has one file in
// the Library, so the bigger half would go in as the whole movie, over a whole
// copy even, and the other half could be cleared with the download.

const (
	// maxParts keeps a year or a resolution from reading as a part number.
	maxParts = 20
	// wholeShare: a file this close to the movie's runtime (in percent, room
	// for a PAL copy) is the whole movie, whatever lies beside it.
	wholeShare = 5
)

// partMark is the part number or letter in a name: cd1, Disc 02, pt.3, part b,
// moviecd1, p2 (never the p of 1080p).
var partMark = regexp.MustCompile(`(?:^|[^a-z])(?:cd|dvd|disc|disk|part|pt)[ ._-]*([0-9]+|[a-d](?:$|[^a-z]))` +
	`|(?:cd|dvd|disc|disk)[ ._-]*([0-9]+)|(?:^|[^a-z0-9])p([0-9]+)`)

// partName is a name with its part numbers taken out.
type partName struct {
	rest string
	nums []int
}

func readPartName(name string) partName {
	name = strings.ToLower(name)
	var p partName
	from := 0
	for _, at := range partMark.FindAllStringSubmatchIndex(name, -1) {
		g := 2 // the group that matched
		for at[g] < 0 {
			g += 2
		}
		start, end := at[g], at[g+1]
		n := 0
		if c := name[start]; c >= 'a' {
			n, end = int(c-'a')+1, start+1
		} else if v, err := strconv.Atoi(name[start:end]); err == nil {
			n = v
		}
		p.rest += name[from:start] + "#"
		p.nums = append(p.nums, n)
		from = end
	}
	p.rest += name[from:]
	return p
}

// otherPart returns the part number of b when it names another part of what a
// names a part of: the same name but for that number.
func (a partName) otherPart(b partName) (int, bool) {
	if a.rest != b.rest || len(a.nums) != len(b.nums) {
		return 0, false
	}
	n, m := 0, 0
	for i, x := range a.nums {
		y := b.nums[i]
		if x == y {
			continue
		}
		// CD1/movie.cd1 names its part twice, with one number.
		if x < 1 || y < 1 || x > maxParts || y > maxParts || m != 0 && (x != n || y != m) {
			return 0, false
		}
		n, m = x, y
	}
	return m, m != 0
}

// partFile is a video that may be one part of a movie.
type partFile struct {
	path         string
	file, folder partName
	alone        bool // the one video in its folder
}

// partFiles are the videos among cands, sample clips left out. names are the
// movie's own, whose word "sample" is no mark of one.
func partFiles(cands []Candidate, names ...string) []partFile {
	var out []partFile
	in := map[string]int{}
	for _, c := range cands {
		if !videoExt[candidateExt(c.Path)] || isSample(c.Path, releasename.Result{}, names...) {
			continue
		}
		dir := filepath.Dir(c.Path)
		in[dir]++
		out = append(out, partFile{path: c.Path, folder: readPartName(filepath.Base(dir)),
			file: readPartName(strings.TrimSuffix(filepath.Base(c.Path), filepath.Ext(c.Path)))})
	}
	for i := range out {
		out[i].alone = in[filepath.Dir(out[i].path)] == 1
	}
	return out
}

// filesOfSplit counts the files of the movie that main, playing secs, is one
// part of; 0 when it is the whole movie or nothing says it is not. The names
// say it, as in the old apps: the file names, or the folders of two files that
// have a folder each. The length only clears a file that is the whole movie
// beside a bonus disc or another part of the story. Not knowing it (0) clears
// nothing: waiting for a person loses nothing.
func filesOfSplit(main string, files []partFile, secs, minutes int) int {
	if want := minutes * 60; secs > 0 && want > 0 && max(secs-want, want-secs)*100 <= want*wholeShare {
		return 0
	}
	at := slices.IndexFunc(files, func(f partFile) bool { return f.path == main })
	if at < 0 {
		return 0
	}
	n, _ := otherParts(files[at], files)
	return n
}

// otherParts counts the files of the movie that main is a part of, by the
// names, and lists the paths of the other ones; 0 when it has none.
func otherParts(main partFile, files []partFile) (int, []string) {
	parts := map[int]bool{}
	var paths []string
	for _, f := range files {
		m, ok := main.file.otherPart(f.file)
		if !ok && main.alone && f.alone {
			m, ok = main.folder.otherPart(f.folder)
		}
		if ok {
			parts[m] = true
			paths = append(paths, f.path)
		}
	}
	if len(parts) == 0 {
		return 0, nil
	}
	return len(parts) + 1, paths
}

// SplitMovie says whether the video at main, about to be taken over as a
// movie's file, is one part of the movie among videos (full paths): the
// number of files it came in and the paths of the parts, main first; 0 when
// nothing says it is not the whole movie. It judges as a download's file is
// judged. minutes is the movie's runtime, 0 when not known.
func SplitMovie(main string, videos []string, minutes int, names ...string) (int, []string) {
	cands := make([]Candidate, len(videos))
	for i, v := range videos {
		cands[i] = Candidate{Path: v}
	}
	files := partFiles(cands, names...)
	at := slices.IndexFunc(files, func(f partFile) bool { return f.path == main })
	if at < 0 {
		return 0, nil
	}
	n, others := otherParts(files[at], files)
	if n == 0 {
		return 0, nil
	}
	// Only a file named as a part is read.
	if info, err := mediafiles.Inspect(main); err == nil && filesOfSplit(main, files, int(info.Duration.Seconds()), minutes) == 0 {
		return 0, nil
	}
	return n, append([]string{main}, others...)
}

// splitMovieWhy says why a download's movie file waits in Review when it is
// one part of the movie; "" when it is not.
func splitMovieWhy(main string, cands []Candidate, secs, minutes int, names ...string) string {
	n := filesOfSplit(main, partFiles(cands, names...), secs, minutes)
	if n == 0 {
		return ""
	}
	return SplitWhy(n)
}

// SplitWhy says why a movie in n files waits for a person.
func SplitWhy(n int) string {
	return fmt.Sprintf("the movie came in %d files, and HolyArrs keeps one file for a movie; pick another release, or join them yourself and use Import files by hand", n)
}

// noteSplit notes on a video found by hand that it is one part of its movie,
// so it starts unticked and a watched folder leaves it for a person.
func noteSplit(f *ByHandFile, bt *byHandTitle) {
	dir := filepath.Dir(f.Path)
	if f.Note != "" || bt.t.Kind != "movie" || !partMark.MatchString(strings.ToLower(filepath.Base(dir)+"/"+filepath.Base(f.Path))) {
		return
	}
	key := dir
	if named, _ := sampleInName(f.Path, bt.names); named {
		key += "|" + bt.t.Name // the shared list left this movie's files out
	}
	beside, ok := bt.near[key]
	if !ok {
		beside = partFiles(filesBeside(dir), bt.names...)
		bt.near[key] = beside
	}
	minutes, secs := 0, 0
	if bt.movie.Runtime != nil {
		minutes = *bt.movie.Runtime
	}
	if info, err := mediafiles.Inspect(f.Path); err == nil {
		secs = int(info.Duration.Seconds())
	}
	f.Note = splitNote(filesOfSplit(f.Path, beside, secs, minutes), secs, minutes)
}

// nearOf is the one list of folders already read that a scan's titles share.
func nearOf(cache map[int64]*byHandTitle) map[string][]partFile {
	for _, bt := range cache {
		return bt.near
	}
	return map[string][]partFile{}
}

func splitNote(files, secs, minutes int) string {
	if files > 0 {
		return SplitNote(files)
	}
	if secs < minutes*60 {
		// Its other part may still be on its way.
		return LengthOff(map[string]any{"runtime_seconds": secs}, minutes)
	}
	return ""
}

// SplitNote says of a video that its movie is in n files.
func SplitNote(n int) string {
	return fmt.Sprintf("the movie is in %d files, and HolyArrs keeps one file for a movie", n)
}

// filesBeside lists the files in dir and in the folders beside it that are
// named as other parts of it (CD1 and CD2).
func filesBeside(dir string) []Candidate {
	dirs := []string{dir}
	if own := readPartName(filepath.Base(dir)); len(own.nums) > 0 {
		beside, _ := os.ReadDir(filepath.Dir(dir))
		for _, e := range beside {
			if _, ok := own.otherPart(readPartName(e.Name())); ok && e.IsDir() {
				dirs = append(dirs, filepath.Join(filepath.Dir(dir), e.Name()))
			}
		}
	}
	var out []Candidate
	for _, d := range dirs {
		files, _ := os.ReadDir(d)
		for _, e := range files {
			if !e.IsDir() {
				out = append(out, Candidate{Path: filepath.Join(d, e.Name())})
			}
		}
	}
	return out
}
