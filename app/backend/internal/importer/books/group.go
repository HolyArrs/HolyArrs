package books

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// wholeBook is the average length from which files that are named differently
// are books rather than chapters.
const wholeBook = 2 * 60 * 60 * 1000

// recording is the files of one audiobook form.
type recording struct {
	files  []*found
	doubts []Doubt
}

func isAlbum(field string) bool {
	return slices.Contains([]string{"TALB", "TAL", "©alb", "album"}, field)
}

func (f *found) tag(album bool) string {
	for _, h := range f.Hints.Titles {
		if isAlbum(h.Field) == album {
			return h.Value
		}
	}
	return ""
}

// titles are the titles a file gives itself.
func (f *found) titles() []string {
	var out []string
	for _, h := range f.Hints.Titles {
		if f.format() == Ebook || isAlbum(h.Field) {
			out = append(out, h.Value)
		}
	}
	return out
}

// own is the title the files themselves have, "" when each has another. That
// of a set is without its numbers.
func (r recording) own() string {
	if len(r.files) == 1 {
		return r.files[0].tag(false)
	}
	groups := by(r.files, func(f *found) string { return stemKey(f.tag(false)) })
	if len(groups) > 1 {
		return ""
	}
	return stemKey(r.files[0].tag(false))
}

// part is the part number a file's names say, else its folder's. The title of
// a file in a set is its chapter's and does not count.
func (f *found) part(alone bool) int {
	names := []string{f.tag(true), f.stem}
	if alone {
		names = append([]string{f.tag(false)}, names...)
	}
	for _, s := range names {
		if n, _ := mark(partMark, spaced(s)); n > 0 {
			return n
		}
	}
	return f.at.Part
}

// part is the part number all files have, 0 when they differ.
func (r recording) part() int {
	n := r.files[0].part(len(r.files) == 1)
	if slices.ContainsFunc(r.files, func(f *found) bool { return f.part(len(r.files) == 1) != n }) {
		return 0
	}
	return n
}

// albumTitles are the different titles the recordings under each album have.
func albumTitles(all []recording) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, r := range all {
		album := plainKey(r.files[0].tag(true))
		if out[album] == nil {
			out[album] = map[string]bool{}
		}
		out[album][plainKey(r.own())] = true
	}
	return out
}

// names are what a recording may be called. A single file also has its own
// title and name; those of a part are its chapter's. An album that others of
// the folder's recordings have too, under another title, names their series.
func (r recording) names(albums map[string]map[string]bool, others bool) []string {
	var out []string
	own, album := plainKey(r.own()), plainKey(r.files[0].tag(true))
	series := own != "" && own != album && len(albums[album]) > 1
	if len(r.files) == 1 {
		out = append(out, r.own(), r.files[0].stem)
	} else if series {
		out = append(out, r.own())
	}
	for _, f := range r.files {
		if !series {
			out = append(out, f.titles()...)
		}
	}
	out = slices.DeleteFunc(out, func(s string) bool { return plainKey(s) == "" || everyTitle.MatchString(s) })
	if len(out) == 0 && others {
		if s := stemKey(r.files[0].stem); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// by splits files by a key, in order of first sight.
func by(files []*found, key func(*found) string) [][]*found {
	at := map[string]int{}
	var out [][]*found
	for _, f := range files {
		k := key(f)
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k], out = i, append(out, nil)
		}
		out[i] = append(out[i], f)
	}
	return out
}

func averageLength(files []*found) int {
	sum := 0
	for _, f := range files {
		sum += f.LengthMS / len(files)
	}
	return sum
}

// recordings splits the audio files of one folder into recordings. A single
// m4b beside a set of mp3 files is a second recording of the book.
func recordings(files []*found) []recording {
	var out []recording
	for _, kind := range by(files, func(f *found) string { return f.Type }) {
		for _, r := range splitBooks(kind) {
			out = append(out, splitNarrators(r)...)
		}
	}
	return out
}

func one(files []*found) []recording { return []recording{{files: files}} }

func each(files []*found) []recording {
	var out []recording
	for _, f := range files {
		out = append(out, recording{files: []*found{f}})
	}
	return out
}

// splitBooks splits files of one type by the book they name.
func splitBooks(files []*found) []recording {
	if len(files) == 1 {
		return one(files)
	}
	if books := splitVolumes(files); books != nil {
		var out []recording
		for _, b := range books {
			out = append(out, splitBooks(b)...)
		}
		return out
	}
	stems := by(files, func(f *found) string { return stemKey(f.stem) })
	long := averageLength(files) >= wholeBook
	if long {
		// Long files with a title each are books, even when the album names
		// their series. Titles that only count are the parts of one.
		own, ok := byTitle(files)
		if ok && len(own) > 1 {
			var out []recording
			for _, o := range own {
				out = append(out, recording{files: o})
			}
			return out
		}
		if ok && len(by(files, func(f *found) string { return stemKey(f.tag(true)) })) == 1 {
			return one(files)
		}
		if len(stems) == len(files) && files[0].Type == M4B {
			return each(files)
		}
	}
	albums := by(files, func(f *found) string { return plainKey(f.tag(true)) })
	switch {
	case len(albums) == 1 && plainKey(files[0].tag(true)) != "":
		return one(files)
	case len(albums) == 1:
		return splitUntagged(files, stems, long)
	case len(albums) == len(files) && len(stems) == 1:
		return one(files) // one name counted up; albumDoubt says what the tags say
	}
	var out []recording
	var bare []*found
	for _, a := range albums {
		if plainKey(a[0].tag(true)) == "" {
			bare = a
			continue
		}
		out = append(out, recording{files: a})
	}
	// Files without an album go with the only one there is, or with names like theirs.
	like := func(f *found) string { return f.dir + "/" + stemKey(f.stem) }
	at := map[string]int{}
	for i, r := range out {
		for _, f := range r.files {
			if _, ok := at[like(f)]; !ok {
				at[like(f)] = i
			}
		}
	}
	for _, f := range bare {
		to, ok := at[like(f)]
		if !ok && len(out) > 1 {
			to, out = len(out), append(out, recording{})
			at[like(f)] = to
		}
		out[to].files = append(out[to].files, f)
	}
	return out
}

// byTitle splits files by their own titles, numbers aside. It is not ok when
// one has no title or two have the same, as the parts of a set often do.
func byTitle(files []*found) (groups [][]*found, ok bool) {
	type counted struct {
		title string
		at    Place
	}
	seen := map[counted]bool{}
	for _, f := range files {
		t := spaced(f.tag(false))
		c := counted{plainKey(t), Place{Part: f.at.Part, Disc: f.at.Disc}}
		if n, _ := mark(partMark, t); n > 0 {
			c.at.Part = n
		}
		if n, _ := mark(discMark, t); n > 0 {
			c.at.Disc = n
		}
		if stemKey(t) == "" || seen[c] {
			return nil, false
		}
		seen[c] = true
	}
	return by(files, func(f *found) string { return stemKey(f.tag(false)) }), true
}

// splitUntagged splits files that name no book by their names alone.
func splitUntagged(files []*found, stems [][]*found, long bool) []recording {
	if len(stems) == 1 {
		return one(files)
	}
	_, numbered := placesByName(files)
	sets := !slices.ContainsFunc(stems, func(s []*found) bool { return len(s) < 2 || stemKey(s[0].stem) == "" })
	if sets && !numbered { // Night Ferry 01, 02 and Harbour Lamps 01, 02
		var out []recording
		for _, s := range stems {
			out = append(out, recording{files: s})
		}
		return out
	}
	if !numbered && long {
		return each(files)
	}
	return one(files)
}

func narrators(f *found) string {
	var out []string
	for _, h := range f.Hints.Narrators {
		out = append(out, key(h.Value))
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), ";")
}

// splitNarrators splits a book that is there twice, read by two people. The
// same place twice shows that it is; otherwise the parts have changing
// narrators, which a full cast has too.
func splitNarrators(r recording) []recording {
	groups := by(r.files, narrators)
	if len(groups) == 1 {
		return []recording{r}
	}
	var out []recording
	twice, seen := false, map[Place]string{}
	for _, g := range groups {
		who := narrators(g[0])
		if who == "" {
			return []recording{r} // some parts just do not say
		}
		out = append(out, recording{files: g})
		names, _ := placesByName(g)
		for i, f := range g {
			at := Place{Disc: max(f.Disc, names[i].Disc), Track: f.Track}
			if at.Track == 0 {
				at.Track = names[i].Track
			}
			if had, ok := seen[at]; ok && had != who {
				twice = true
			}
			seen[at] = who
		}
	}
	if twice {
		return out
	}
	r.doubts = append(r.doubts, Doubt{NarratorsDiffer, fmt.Sprintf("%d different narrators", len(groups))})
	return []recording{r}
}

// albumDoubt says the parts name different books, disc numbers aside.
func (r recording) albumDoubt() []Doubt {
	seen := map[string]string{}
	var names []string
	for _, f := range r.files {
		album := f.tag(true)
		k := key(discMark.ReplaceAllString(spaced(album), " "))
		if k != "" && seen[k] == "" {
			seen[k] = album
			names = append(names, fmt.Sprintf("%q", album))
		}
	}
	if len(names) < 2 {
		return nil
	}
	return []Doubt{{AlbumsDiffer, strings.Join(names[:min(len(names), 5)], ", ")}}
}

func (r recording) form() Form {
	out := Form{Format: Audiobook, Type: r.files[0].Type, Doubts: append(r.doubts, r.albumDoubt()...)}
	var order []Doubt
	out.Parts, order = inOrder(r.files)
	out.Doubts = append(out.Doubts, order...)
	out.sum()
	several := severalBooks(out)
	if several == "" && len(r.files) > 1 {
		several = severalVolumes(r.files)
	}
	if n := len(r.files); several == "" && n > 1 && averageLength(r.files) >= wholeBook {
		switch {
		case len(by(r.files, func(f *found) string { return stemKey(f.stem) })) == n:
			several = "each part has a name of its own and the length of a book"
		case r.volumes():
			several = "it is numbered by part, and each has the length of a book"
		}
	}
	if several != "" {
		out.Doubts = append(out.Doubts, Doubt{SeveralBooks, several})
	}
	return out
}

// volumes says each file is called a part of its own: King Aldric, Part 1 and
// Part 2 can be two halves or two books.
func (r recording) volumes() bool {
	seen := map[int]bool{}
	for _, f := range r.files {
		n := f.part(true)
		if n == 0 || seen[n] {
			return false
		}
		seen[n] = true
	}
	return true
}

// sum adds up the parts and joins their hints.
func (f *Form) sum() {
	known := true
	var hints []Hints
	titles := map[Hint]int{}
	for _, p := range f.Parts {
		f.Size += p.Size
		f.LengthMS += p.LengthMS
		known = known && p.LengthMS > 0
		hints = append(hints, p.Hints)
		for _, t := range p.Hints.Titles {
			titles[t]++
		}
	}
	if !known {
		f.LengthMS = 0
	}
	f.Bitrate = bitrate(f.Size, f.LengthMS)
	f.Hints = merge(hints)
	f.Hints.Titles = slices.DeleteFunc(f.Hints.Titles, func(t Hint) bool { return !isAlbum(t.Field) && titles[t] < len(f.Parts) })
}

var (
	setWords  = regexp.MustCompile(`(?i)\b(?:trilogy|duology|tetralogy|omnibus|box(?:ed)? ?set)\b`)
	manyBooks = regexp.MustCompile(`(?i)(?:\b(?:books?|vols?\.?|volumes?)|#)\s*\d{1,2}\s*(?:-|–|to|&|and|,)\s*\d{1,2}\b|\b\d{1,2}[ -]?in[ -]?1\b`)
	oneBook   = regexp.MustCompile(`(?i)(?:\b(?:book|vol\.?|volume)|#)\s*(?:\d{1,2}|` + numberWord + `)\b`)
	bookStart = regexp.MustCompile(`(?i)^\W*book\s+(\d{1,2}|` + numberWord + `|[ivx]{1,4})\b`)
)

// severalBooks gives the reason a form looks like more than one book, "" when
// it does not. "Collection" alone is no reason: single books are called that.
func severalBooks(f Form) string {
	names := []string{}
	for _, t := range f.Hints.Titles {
		names = append(names, t.Value)
	}
	if len(f.Parts) == 1 {
		p := f.Parts[0].Path
		names = append(names, spaced(strings.TrimSuffix(path.Base(p), path.Ext(p))))
	}
	for _, n := range names {
		if manyBooks.MatchString(n) || setWords.MatchString(n) && !oneBook.MatchString(n) {
			return fmt.Sprintf("the title is %q", n)
		}
	}
	for _, s := range f.Hints.Series {
		if strings.Contains(s.Place, "-") {
			return fmt.Sprintf("it is %s of %s", s.Place, s.Value)
		}
	}
	starts := map[string]bool{}
	for _, p := range f.Parts {
		for _, c := range p.Chapters {
			if m := bookStart.FindStringSubmatch(c.Title); m != nil {
				starts[strings.ToLower(m[1])] = true
			}
		}
	}
	if len(starts) > 1 {
		return fmt.Sprintf("its chapters count %d books", len(starts))
	}
	return ""
}

// draft is a book being put together.
type draft struct {
	Book
	files []*found
	parts map[string]int // the part number of the forms of each type
	in    inSeries
	said  []said // what each form says
}

// fits says whether a form can be one more of this book. A copy of the same
// type must have the same whole title and part number, else it is another book
// of the series; and two different part numbers or places in a series are never
// one book.
func (d *draft) fits(typ string, part int, in inSeries, whole bool) bool {
	if d.in.apartFrom(in) {
		return false
	}
	for t, p := range d.parts {
		if t == typ && !whole || p != part && (t == typ || p > 0 && part > 0) {
			return false
		}
	}
	return true
}

// books puts the files of a unit together. What stays in extras belongs to no
// single book.
func (u *unit) books(ctx context.Context, folder string) ([]Book, error) {
	var audio, ebooks []*found
	for _, f := range u.files {
		if f.format() == Audiobook {
			audio = append(audio, f)
		} else {
			ebooks = append(ebooks, f)
		}
	}
	var drafts []*draft
	known := newIndex()
	// place finds the book a form belongs to. One that has no name of its own is
	// called what its folder is called, which does not make two ebooks the same.
	place := func(form Form, part int, names []string, files []*found) {
		own := len(names) > 0 || form.Format == Audiobook
		if len(names) == 0 {
			names = []string{folder}
		}
		in, piece := seriesOf(files), false
		n := known.find(names, func(n int, whole bool) bool {
			piece = !whole
			return drafts[n].fits(form.Type, part, in, whole && own)
		})
		if n < 0 {
			n, drafts = len(drafts), append(drafts, &draft{parts: map[string]int{}, in: inSeries{}})
		}
		known.add(n, names...)
		d := drafts[n]
		says := whatIsKnown(names, in, form.Hints)
		if len(d.Forms) > 0 && piece && !slices.ContainsFunc(d.said, func(k said) bool { return sameBook(k, says) }) {
			form.Doubts = append(form.Doubts, Doubt{TitlesDiffer, fmt.Sprintf("%q and %q", d.said[0].names[0], names[0])})
		}
		d.said = append(d.said, says)
		for k, at := range in {
			d.in[k] = at
		}
		d.Forms, d.files, d.parts[form.Type] = append(d.Forms, form), append(d.files, files...), part
	}
	if len(audio) > 0 {
		all := recordings(audio)
		albums, refused := albumTitles(all), u.refusedParts()
		for _, r := range all {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			f := r.form()
			like := strings.ToLower(path.Ext(r.files[0].Path))
			if len(r.files) == 1 {
				like += "/" + stemKey(r.files[0].stem)
			}
			f.Doubts = append(f.Doubts, refused[like]...)
			place(f, r.part(), r.names(albums, len(all) > 1), r.files)
		}
	}
	for _, f := range ebooks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.Type == PDF && len(audio) > 0 {
			u.extras = append(u.extras, Extra{f.Path, ExtraPDF, f.Size})
			continue
		}
		names := f.titles()
		if !everyTitle.MatchString(f.stem) {
			names = append(names, f.stem)
		}
		place(Form{Format: Ebook, Type: f.Type, Parts: []Part{{File: f.File}}, Size: f.Size, Hints: f.Hints}, f.part(true), names, []*found{f})
	}
	if len(audio) > 0 {
		// A pdf that cannot be read is still only an extra beside the audio.
		u.refused = slices.DeleteFunc(u.refused, func(r RefusedFile) bool {
			pdf := strings.EqualFold(path.Ext(r.Path), ".pdf") && r.Why == Locked
			if pdf {
				u.extras = append(u.extras, Extra{r.Path, ExtraPDF, r.Size})
			}
			return pdf
		})
	}
	// alone is the only book in a folder, nil when there are more.
	alone := map[string]*draft{}
	for _, d := range drafts {
		folder := commonFolder(d.files)
		d.Folder = folder
		if _, more := alone[folder]; more {
			d = nil
		}
		alone[folder] = d
	}
	// An extra goes with the only book, the one that has its name, or the only
	// one in its folder.
	u.extras = slices.DeleteFunc(u.extras, func(e Extra) bool {
		if len(drafts) == 0 {
			return false
		}
		d := drafts[0]
		if len(drafts) > 1 {
			stem := strings.TrimSuffix(path.Base(e.Path), path.Ext(e.Path))
			part, _ := mark(partMark, spaced(stem))
			in := inSeries{}
			if series, at := volumeIn(stem); series != "" {
				in[series] = at
			}
			if n := known.find([]string{stem}, func(n int, whole bool) bool { return drafts[n].fits("", part, in, whole) }); n >= 0 {
				d = drafts[n]
			} else {
				d = alone[strings.TrimPrefix(path.Dir("/"+e.Path), "/")]
			}
		}
		if d != nil {
			d.Extras = append(d.Extras, e)
		}
		return d != nil
	})
	out := make([]Book, 0, len(drafts))
	for _, d := range drafts {
		d.CoverFile = coverFile(d.Extras)
		names := []Hints{}
		if len(drafts) == 1 {
			names = append(names, nameHints(folder, FromFolderName))
		}
		for _, f := range d.Forms {
			if len(f.Parts) == 1 {
				p := f.Parts[0].Path
				names = append(names, nameHints(strings.TrimSuffix(path.Base(p), path.Ext(p)), FromFileName))
			}
		}
		d.Names = merge(names)
		out = append(out, d.Book)
	}
	return out, ctx.Err()
}

// refusedParts are doubts about the files that could not be read: by their
// extension, for a set they may be a part of, and by extension and name, for a
// file of nearly that name.
func (u *unit) refusedParts() map[string][]Doubt {
	out := map[string][]Doubt{}
	for _, f := range u.refused {
		ext := strings.ToLower(path.Ext(f.Path))
		stem := strings.TrimSuffix(path.Base(f.Path), path.Ext(f.Path))
		for _, like := range []string{ext, ext + "/" + stemKey(stem)} {
			if len(out[like]) < maxHints {
				out[like] = append(out[like], Doubt{PartRefused, f.Path + ": " + f.Error()})
			}
		}
	}
	return out
}

func commonFolder(files []*found) string {
	dir := files[0].dir
	for _, f := range files[1:] {
		for dir != "" && f.dir != dir && !strings.HasPrefix(f.dir, dir+"/") {
			if dir = path.Dir(dir); dir == "." {
				dir = ""
			}
		}
	}
	return dir
}
