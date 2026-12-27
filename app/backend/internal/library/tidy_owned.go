package library

import (
	"path"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// tidyKept is what Tidy leaves where it is: every file a movie in the Library
// owns and, by folder, the movies those are. The import page counts with it
// too, so it never offers a tidy of movies that would stay.
type tidyKept struct {
	fold   bool
	paths  map[string]bool
	movies map[string]*keptMovies
}

// keptMovies is the movies the Library has a video of in one folder: their
// titles with year, and the names of their files.
type keptMovies struct{ names, bases map[string]bool }

// keepMovies sorts the owned paths by folder once, so a big Library costs
// one pass, not one for each of its folders.
func keepMovies(owned map[string]mediafiles.AdoptedFileOwner, fold bool) tidyKept {
	k := tidyKept{fold, make(map[string]bool, len(owned)), map[string]*keptMovies{}}
	for p := range owned {
		p = k.key(p)
		k.paths[p] = true
		if !videoExt[strings.ToLower(path.Ext(p))] {
			continue
		}
		m := k.movies[path.Dir(p)]
		if m == nil {
			m = &keptMovies{map[string]bool{}, map[string]bool{}}
			k.movies[path.Dir(p)] = m
		}
		base := strings.TrimSuffix(path.Base(p), path.Ext(p))
		m.bases[strings.ToLower(base)] = true
		if name := movieKey(base); name != "" {
			m.names[name] = true
		}
	}
	return k
}

// key is a path as the disk compares it. An accent is one letter here,
// however the disk or the record writes it.
func (k tidyKept) key(rel string) string { return norm.NFC.String(FolderKey(rel, k.fold)) }

// holds says a video stays: the Library has it, or it is another copy, part,
// trailer or sample of a movie the Library has in the same folder.
func (k tidyKept) holds(rel string) bool {
	rel = k.key(rel)
	if k.paths[rel] {
		return true
	}
	m := k.movies[path.Dir(rel)]
	if m == nil {
		return false
	}
	name := path.Base(rel)
	base := strings.TrimSuffix(name, path.Ext(name))
	if m.names[movieKey(base)] {
		return true
	}
	if !MovieExtra(name) && !isExtraVideo(name) {
		return false
	}
	low := strings.ToLower(base)
	for b := range m.bases {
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
