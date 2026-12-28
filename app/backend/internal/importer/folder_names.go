package importer

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/tags"
)

// numberWord is what a ripper writes for a track it has no title for, such as
// "Track" in "03 - Track 03".
var numberWord = regexp.MustCompile(`(?i)^(?:(?:unknown|audio|cd)[\s_]*)*(?:track|title|titel|titre|t[ií]tulo|piste|pista|traccia|spur|faixa|unknown|untitled|audio)?[\s\d._#()\[\]-]*$`)

// songKey is what two writings of the same song title have in common.
func songKey(title string) string { return foldAnd(songName(title)) }

type readTags func(path string) (tags.Tags, error)

// namedFile is an audio file of a folder with what its name says.
type namedFile struct {
	path      string
	disc, num int
	text      string // what follows the number, or the title tag when the name has no title
	tag       string // the title tag, once tagged is set
	tagged    bool
}

// titles are the readings of what follows the number: all of it, what follows
// each " - " in it, and all but its first or last part.
func (f *namedFile) titles() []string {
	out, rest := []string{f.text}, f.text
	for {
		_, after, ok := strings.Cut(rest, " - ")
		if !ok {
			break
		}
		rest = after
		out = append(out, rest)
	}
	for _, w := range titleAndRest(f.text) {
		out = append(out, w[0])
	}
	return out
}

// titleAndRest cuts the first part and the last part off a name, each a title
// with the part cut off: "Lab Band - Dawn", "Dawn - Lab Band", "lab_band-dawn".
func titleAndRest(text string) [][2]string {
	sep := " - "
	if !strings.Contains(text, " ") {
		sep = "-"
	}
	i, j := strings.Index(text, sep), strings.LastIndex(text, sep)
	if i < 0 {
		return nil
	}
	return [][2]string{{text[i+len(sep):], text[:i]}, {text[:j], text[j+len(sep):]}}
}

// otherTitle says the file has a title, and that title is not name, also not a
// cut or longer writing of it. It says nothing about a translated or
// misspelled title: only the files beside it can tell those from another song.
func (f *namedFile) otherTitle(name string) bool {
	n, a := fold(name), foldAnd(name)
	if n == "" || strings.Contains(fold(f.text), n) || strings.Contains(foldAnd(f.text), a) {
		return false
	}
	for _, t := range f.titles() {
		if numberWord.MatchString(t) || sameSong(t, name) || strings.HasPrefix(n, fold(t)) || strings.HasPrefix(a, foldAnd(t)) {
			return false
		}
	}
	return true
}

// folderFiles are the numbered audio files of one folder.
type folderFiles struct {
	byNum map[[2]int][]*namedFile // by disc and number
	// byTitle has each file under its title, with what else its name holds,
	// folded: only the artist's name may stand there.
	byTitle map[string]map[*namedFile]string
	mixed   bool // one number on two titles: more than one album, or no order at all
}

// folderNames reads folders, each once however many albums ask for it.
type folderNames struct {
	list func(dir string) []string
	tags readTags                // nil: tags are not used
	dirs map[string]*folderFiles // by folder, with "/" behind it for an album of several discs
}

func newFolderNames(list func(dir string) []string, read readTags) *folderNames {
	return &folderNames{list: list, tags: read, dirs: map[string]*folderFiles{}}
}

// plannedFiles reads the files of one plan.
func plannedFiles(cands []Candidate, read readTags) *folderNames {
	var byDir map[string][]string
	return newFolderNames(func(dir string) []string {
		if byDir == nil {
			byDir = map[string][]string{}
			for _, c := range cands {
				d := filepath.Dir(c.Path)
				byDir[d] = append(byDir[d], c.Path)
			}
		}
		return byDir[dir]
	}, read)
}

// filesOnDisk reads the files of folders on disk.
func filesOnDisk(useTags bool) *folderNames {
	var read readTags
	if useTags {
		read = tags.ReadFile
	}
	return newFolderNames(func(dir string) []string {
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
	}, read)
}

// titleTag is the file's title tag; "" when it has none or tags are not used.
func (n *folderNames) titleTag(f *namedFile) string {
	if !f.tagged && n.tags != nil {
		tg, _ := n.tags(f.path)
		f.tag = tg.Title
	}
	f.tagged = true
	return f.tag
}

func (n *folderNames) folder(dir string, discs int) *folderFiles {
	key := dir
	if discs > 1 {
		key += "/"
	}
	if ff := n.dirs[key]; ff != nil {
		return ff
	}
	ff := &folderFiles{byNum: map[[2]int][]*namedFile{}, byTitle: map[string]map[*namedFile]string{}}
	n.dirs[key] = ff
	var files []*namedFile
	for _, p := range n.list(dir) {
		if !IsAudio(filepath.Ext(p)) || IsAppleDouble(filepath.Base(p)) {
			continue
		}
		f := fileNamed(p, discs)
		if f.disc == 0 || f.num == 0 {
			continue // its name gives no place on the album
		}
		at := [2]int{f.disc, f.num}
		for _, o := range ff.byNum[at] {
			if songKey(f.text) != songKey(o.text) && !numberWord.MatchString(f.text) && !numberWord.MatchString(o.text) {
				ff.mixed = true
				return ff
			}
		}
		files, ff.byNum[at] = append(files, f), append(ff.byNum[at], f)
	}
	for _, f := range files {
		if numberWord.MatchString(f.text) {
			f.text = n.titleTag(f)
		}
		ff.addTitle(f, f.text, "")
		for _, w := range titleAndRest(f.text) {
			ff.addTitle(f, w[0], fold(w[1]))
		}
	}
	return ff
}

func (ff *folderFiles) addTitle(f *namedFile, title, rest string) {
	k := songKey(title)
	if k == "" {
		return
	}
	if ff.byTitle[k] == nil {
		ff.byTitle[k] = map[*namedFile]string{}
	}
	if _, ok := ff.byTitle[k][f]; !ok {
		ff.byTitle[k][f] = rest
	}
}

// fileNamed reads the disc, number and title out of a file name.
func fileNamed(p string, discs int) *namedFile {
	base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	f := &namedFile{path: p}
	f.disc, f.num = numberOf(base, discs)
	if f.disc == 0 {
		f.disc = discOf(p)
	}
	if f.disc == 0 && discs == 1 {
		f.disc = 1
	}
	if m := leadNum.FindStringIndex(base); m != nil {
		base = base[m[1]:]
	} else if m := midNum.FindStringIndex(base); m != nil {
		base = base[m[1]:]
	}
	f.text = strings.TrimSpace(strings.TrimLeft(base, " \t-_.)]"))
	return f
}
