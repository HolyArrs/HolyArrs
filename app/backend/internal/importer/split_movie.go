package importer

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A movie ripped to two discs comes as CD1 and CD2. A movie has one file in
// the Library, so the bigger half would go in as the whole movie, over a whole
// copy even, and the other half could be cleared with the download.

// maxParts keeps a year or a resolution from reading as a part number.
const maxParts = 20

// partMark is the part number or letter in a name: cd1, Disc 02, pt.3, part b.
var partMark = regexp.MustCompile(`(^|[^a-z])(cd|dvd|disc|disk|part|pt)[ ._-]?([0-9]+|[a-d]($|[^a-z]))`)

// otherPart returns the part numbers of two names that are the same but for
// them; ok is false for any other two names.
func otherPart(a, b string) (n, m int, ok bool) {
	a, b = strings.ToLower(a), strings.ToLower(b)
	as, bs := partMark.FindAllStringSubmatchIndex(a, -1), partMark.FindAllStringSubmatchIndex(b, -1)
	if len(as) != len(bs) {
		return 0, 0, false
	}
	ai, bi := 0, 0
	for i := range as {
		x, xEnd := partNumber(a, as[i])
		y, yEnd := partNumber(b, bs[i])
		if a[ai:as[i][6]] != b[bi:bs[i][6]] {
			return 0, 0, false
		}
		ai, bi = xEnd, yEnd
		if x == y {
			continue
		}
		// CD1/movie.cd1 names its part twice, with one number.
		if x < 1 || y < 1 || x > maxParts || y > maxParts || ok && (x != n || y != m) {
			return 0, 0, false
		}
		n, m, ok = x, y, true
	}
	return n, m, ok && a[ai:] == b[bi:]
}

// partNumber reads the number or letter of one partMark match and where it ends.
func partNumber(s string, at []int) (n, end int) {
	if c := s[at[6]]; c >= 'a' {
		return int(c-'a') + 1, at[6] + 1
	}
	n, err := strconv.Atoi(s[at[6]:at[7]])
	if err != nil {
		n = -1
	}
	return n, at[7]
}

// partsOf lists the other parts of the movie file main in the download, by
// part number. The file names say it, or the folders they are in; a file
// without a part number has none.
func partsOf(main string, cands []Candidate) map[int]string {
	stem := func(p string) string { return strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)) }
	folder := func(p string) string { return filepath.Base(filepath.Dir(p)) }
	parts := map[int]string{}
	for _, c := range cands {
		if c.Path == main || !videoExt[candidateExt(c.Path)] {
			continue
		}
		_, m, ok := otherPart(stem(main), stem(c.Path))
		if !ok {
			_, m, ok = otherPart(folder(main), folder(c.Path))
		}
		if ok {
			parts[m] = c.Path
		}
	}
	return parts
}

// filesOfSplit counts the files of a movie that came in parts, main playing
// secs being one of them; 0 when it is the whole movie or nothing says it is
// not. The names say it, as in the old apps; the lengths only clear a file
// that is the whole movie beside a bonus disc. minutes is the movie's runtime.
// A length that is not known (0) clears nothing: waiting for a person loses
// nothing.
func filesOfSplit(main string, cands []Candidate, secs, minutes int, length func(string) int) int {
	parts := partsOf(main, cands)
	if len(parts) == 0 {
		return 0
	}
	want, all := minutes*60, secs
	if want <= 0 || secs <= 0 || secs < want && LengthOff(map[string]any{"runtime_seconds": secs}, minutes) != "" {
		return len(parts) + 1
	}
	for _, p := range parts {
		one := length(p)
		if one <= 0 {
			return len(parts) + 1
		}
		all += one
	}
	if off := func(s int) int { return max(s-want, want-s) }; off(all) < off(secs) {
		return len(parts) + 1
	}
	return 0
}

// splitMovieWhy says why a download's movie file waits in Review when it is
// one part of the movie; "" when it is not.
func splitMovieWhy(main string, cands []Candidate, secs, minutes int, length func(string) int) string {
	n := filesOfSplit(main, cands, secs, minutes, length)
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("the movie came in %d files, and HolyArrs keeps one file for a movie; pick another release, or join them yourself and use Import files by hand", n)
}

// noteSplit notes on a video found by hand that it is one part of its movie,
// so it starts unticked and a watched folder leaves it for a person.
func noteSplit(f *ByHandFile, bt *byHandTitle) {
	if f.Note == "" && bt.t.Kind == "movie" {
		f.Note = splitNote(f.Path, bt.movie.Runtime)
	}
}

func splitNote(file string, runtime *int) string {
	dir := filepath.Dir(file)
	if !partMark.MatchString(strings.ToLower(filepath.Base(dir) + "/" + filepath.Base(file))) {
		return ""
	}
	minutes := 0
	if runtime != nil {
		minutes = *runtime
	}
	secs := playSeconds(file)
	if n := filesOfSplit(file, partsBeside(dir), secs, minutes, playSeconds); n > 0 {
		return fmt.Sprintf("the movie is in %d files, and HolyArrs keeps one file for a movie", n)
	}
	// Its other part may still be on its way.
	return LengthOff(map[string]any{"runtime_seconds": secs}, minutes)
}

// partsBeside lists the files in dir and in the folders beside it that are
// named as other parts of it (CD1 and CD2).
func partsBeside(dir string) []Candidate {
	dirs := []string{dir}
	beside, _ := os.ReadDir(filepath.Dir(dir))
	for _, e := range beside {
		if _, _, ok := otherPart(filepath.Base(dir), e.Name()); ok && e.IsDir() {
			dirs = append(dirs, filepath.Join(filepath.Dir(dir), e.Name()))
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

func playSeconds(file string) int {
	info, err := mediafiles.Inspect(file)
	if err != nil {
		return 0
	}
	return int(info.Duration.Seconds())
}
