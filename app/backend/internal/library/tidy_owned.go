package library

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// keptMovies is the movies the Library has a video of in one folder. Any
// other copy, part, trailer or sample of them stays beside it.
type keptMovies struct{ names, bases map[string]bool }

func keptIn(rel string, owned map[string]bool, fold bool) keptMovies {
	k := keptMovies{map[string]bool{}, map[string]bool{}}
	dir := path.Dir(path.Join(FolderKey(rel, fold), "x"))
	for p := range owned {
		if path.Dir(p) != dir || !videoExt[strings.ToLower(path.Ext(p))] {
			continue
		}
		base := strings.TrimSuffix(path.Base(p), path.Ext(p))
		k.bases[strings.ToLower(base)] = true
		if key := movieKey(base); key != "" {
			k.names[key] = true
		}
	}
	return k
}

// holds says the video called name belongs to one of these movies.
func (k keptMovies) holds(name string) bool {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if k.names[movieKey(base)] {
		return true
	}
	if !MovieExtra(name) && !isExtraVideo(name) {
		return false
	}
	low := strings.ToLower(base)
	for b := range k.bases {
		if strings.HasPrefix(low, b+"-") || strings.HasPrefix(low, b+".") || strings.HasPrefix(low, b+" ") {
			return true
		}
	}
	return false
}

// movieKey is the title and year in a file name, or "" with no year.
func movieKey(base string) string {
	name, year := FolderName(base)
	if year == 0 {
		return ""
	}
	return strings.ToLower(strings.Join(strings.FieldsFunc(name, func(r rune) bool { return r == ' ' || r == '.' || r == '_' }), " ")) + "|" + strconv.Itoa(year)
}
