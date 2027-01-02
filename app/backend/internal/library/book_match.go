package library

import (
	"cmp"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// Which book, and which edition of it, the files of a folder are. Everything
// here works on what was read already. Nothing is certain because one thing
// fits: a title is shared by many books, a store id is copied from the wrong
// page, and an audiobook of the right title can be another reading.

// How far an audiobook's running time may be from an edition's: up to
// lengthFits it speaks for the edition, over lengthDiffers against it.
const (
	lengthFits    = 0.01
	lengthDiffers = 0.03
)

// What a piece of evidence says about the match.
const (
	EvidenceFits    = "fits"
	EvidenceDiffers = "differs"
	EvidenceUnknown = "unknown" // one side does not say: no proof and no refusal
)

// BookEvidence is one thing compared: what the files say and what the book or
// the edition says.
type BookEvidence struct {
	What   string `json:"what"`   // title, author, series, isbn, asin, length, narrator, language, abridged
	Result string `json:"result"` // fits, differs or unknown
	Files  string `json:"files,omitempty"`
	Book   string `json:"book,omitempty"`
}

// bookClues are what the files and their place in the Library folder say.
type bookClues struct {
	titles    []string // the best first
	tagged    []string // those of them that tags give
	authors   []string // from tags
	people    []string // names in the path that can be the author
	narrators []string
	readers   []string // of the book compared with; a tag can name one as author
	series    []importer.BookSeriesHint
	volumes   []importer.BookSeriesHint // places that titles and names count by, as in "Rivergate, Vol. 2"
	isbns     []string
	asins     []string
	languages []string
	abridged  string // abridged, unabridged or ""
}

func hintValues(lists ...[]importer.BookHint) []string {
	var out []string
	for _, l := range lists {
		for _, h := range l {
			if !slices.Contains(out, h.Value) {
				out = append(out, h.Value)
			}
		}
	}
	return out
}

// cluesOf gathers what a book's files say. place is the path of its folder in
// the Library folder: Author/Title, Author/Series/Title or only Title. What
// a tag says goes before what a name says.
func cluesOf(b importer.BookFiles, place string) bookClues {
	var c bookClues
	var tagged, named []importer.BookHint
	var stems []string
	for _, f := range b.Forms {
		h := f.Hints
		for _, t := range h.Titles {
			if t.From == importer.BookFromTag {
				tagged = append(tagged, t)
			} else {
				named = append(named, t)
			}
		}
		c.authors = hintValues(asHints(c.authors), h.Authors)
		c.series = append(c.series, h.Series...)
		c.isbns = hintValues(asHints(c.isbns), h.ISBNs)
		c.asins = hintValues(asHints(c.asins), h.ASINs)
		for _, p := range f.Parts {
			stems = append(stems, strings.TrimSuffix(path.Base(p.Path), path.Ext(p.Path)))
		}
	}
	var folders []string
	if place != "" {
		folders = strings.Split(place, "/")
	}
	c.tagged = hintValues(tagged)
	c.titles = slices.Clone(c.tagged)
	c.volumes = importer.BookVolumes(slices.Concat(c.tagged, stems, folders[max(len(folders)-1, 0):]))
	for _, n := range hintValues(named, b.Names.Titles) {
		// "Mara Ellwood - The Salt Lantern" names both.
		if parts := importer.BookNameParts(n); len(parts) > 1 {
			c.people = append(c.people, parts...)
			c.titles = addNew(c.titles, parts[len(parts)-1])
		}
		c.titles = addNew(c.titles, n)
	}
	for i, f := range folders {
		c.people = append(c.people, f)
		c.people = append(c.people, importer.BookNameParts(f)...)
		if at := importer.LeadBookPlace(f); at != "" && i == len(folders)-1 && i > 0 {
			c.series = append(c.series, importer.BookSeriesHint{Hint: importer.BookHint{Value: folders[i-1], From: importer.BookFromFolder}, Place: at})
		}
	}
	return c
}

func asHints(vs []string) []importer.BookHint {
	out := make([]importer.BookHint, len(vs))
	for i, v := range vs {
		out[i].Value = v
	}
	return out
}

func addNew(list []string, v string) []string {
	if v == "" || slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

// cluesOfForm are the clues one form gives about its edition.
func cluesOfForm(fs []importer.BookForm) bookClues {
	var c bookClues
	for _, f := range fs {
		h := f.Hints
		c.narrators = hintValues(asHints(c.narrators), h.Narrators)
		c.isbns = hintValues(asHints(c.isbns), h.ISBNs)
		c.asins = hintValues(asHints(c.asins), h.ASINs)
		c.languages = hintValues(asHints(c.languages), h.Languages)
		if len(h.Abridged) > 0 && c.abridged == "" {
			c.abridged = h.Abridged[0].Value
		}
	}
	return c
}

// readBy are the clues for a book with these editions.
func (c bookClues) readBy(editions []metadata.BookEdition) bookClues {
	c.readers = nil
	for _, e := range editions {
		for _, n := range e.Narrators {
			c.readers = addNew(c.readers, n)
		}
	}
	return c
}

// bookFit is how well one book fits the clues.
type bookFit struct {
	title, author, series BookEvidence
	volume                bool // the files count a volume that nothing known of the book does
	fit                   importer.BookFit
	score                 float64
}

// sure says title and author both fit and nothing is against the book.
func (f bookFit) sure() bool {
	return f.fit == importer.BookFits && f.title.Result != EvidenceDiffers && f.author.Result == EvidenceFits && f.series.Result != EvidenceDiffers && !f.volume
}

// fitBook compares the clues with a book. names are its title and other names.
func (c bookClues) fitBook(names []string, subtitle string, authors []string, series []metadata.BookPlace) bookFit {
	f := bookFit{title: BookEvidence{What: "title", Result: EvidenceUnknown, Book: names[0]}, author: BookEvidence{What: "author", Result: EvidenceUnknown, Book: strings.Join(authors, ", ")},
		series: BookEvidence{What: "series", Result: EvidenceUnknown}}
	others := []string{subtitle}
	for _, s := range series {
		others = append(others, s.Name)
	}
	for _, s := range c.series {
		others = append(others, s.Value)
	}
	people := slices.Concat(authors, c.narrators, c.readers)
	if len(c.titles) > 0 {
		f.title.Result, f.title.Files = EvidenceDiffers, c.titles[0]
	}
	for _, t := range c.titles {
		for _, n := range names {
			if got := importer.FitBookTitle(t, n, people, others); got > f.fit {
				f.fit, f.title.Files, f.title.Result = got, t, EvidenceFits
				if got == importer.BookPieceFits {
					f.title.Result = EvidenceUnknown
				}
			}
		}
	}
	if other := c.taggedOther(names, subtitle, people, others, series); other != "" && f.fit != importer.BookNoFit {
		// The folder fits, but the files say they are another book.
		f.fit, f.title.Files, f.title.Result = importer.BookPieceFits, other, EvidenceDiffers
	}
	isAuthor := func(name string) bool {
		return slices.ContainsFunc(authors, func(a string) bool { return importer.SameBookPerson(a, name) })
	}
	// What a tag says goes before the folder, but it can hold the reader.
	tagged := slices.DeleteFunc(slices.Clone(c.authors), func(a string) bool {
		return slices.ContainsFunc(slices.Concat(c.narrators, c.readers), func(n string) bool { return importer.SameBookPerson(a, n) })
	})
	if at := slices.IndexFunc(c.authors, isAuthor); at >= 0 {
		f.author.Result, f.author.Files = EvidenceFits, c.authors[at]
	} else if len(tagged) > 0 && len(authors) > 0 {
		f.author.Result, f.author.Files = EvidenceDiffers, strings.Join(tagged, ", ")
	} else if at := slices.IndexFunc(c.people, isAuthor); at >= 0 {
		f.author.Result, f.author.Files = EvidenceFits, c.people[at]
	}
	for _, mine := range c.series {
		for _, theirs := range series {
			if mine.Place == "" || theirs.Position == "" || !importer.SameBookName(mine.Value, theirs.Name) {
				continue
			}
			f.series.Files, f.series.Book, f.series.Result = seriesText(mine.Value, mine.Place), seriesText(theirs.Name, theirs.Position), EvidenceDiffers
			if samePlace(mine.Place, theirs.Position) {
				f.series.Result = EvidenceFits
			}
		}
	}
	if place := c.otherVolume(names, subtitle, series); place != "" && f.series.Result == EvidenceUnknown {
		f.volume, f.series.Files = true, seriesText(names[0], place)
	}
	f.score = map[importer.BookFit]float64{importer.BookFits: 0.6, importer.BookPieceFits: 0.4}[f.fit]
	if f.author.Result == EvidenceFits {
		f.score += 0.3
	}
	if f.series.Result == EvidenceFits {
		f.score += 0.1
	} else if f.series.Result == EvidenceDiffers {
		f.score -= 0.2
	}
	f.score = math.Round(max(f.score, 0)*100) / 100
	return f
}

// taggedOther is the title the tags give when it is none of the book's, "" when
// one of them fits or only names the book's series.
func (c bookClues) taggedOther(names []string, subtitle string, people, others []string, series []metadata.BookPlace) string {
	fits := func(t string, least importer.BookFit) func(string) bool {
		return func(n string) bool { return importer.FitBookTitle(t, n, people, others) >= least }
	}
	beside := []string{subtitle}
	for _, s := range series {
		beside = append(beside, s.Name)
	}
	for _, t := range c.tagged {
		if slices.ContainsFunc(names, fits(t, importer.BookPieceFits)) || slices.ContainsFunc(beside, fits(t, importer.BookFits)) {
			return ""
		}
	}
	if len(c.tagged) == 0 {
		return ""
	}
	return c.tagged[0]
}

// otherVolume is the place the files count a book of this title by when neither
// a title nor a series of the book has it, "" when there is none. "Rivergate,
// Vol. 2" has the title of the first volume too. A place in a series of another
// name is no such sign, since there the title tells the books apart.
func (c bookClues) otherVolume(names []string, subtitle string, series []metadata.BookPlace) string {
	at := func(place string) func(importer.BookSeriesHint) bool {
		return func(h importer.BookSeriesHint) bool { return samePlace(h.Place, place) }
	}
	for _, v := range slices.Concat(c.series, c.volumes) {
		switch {
		case v.Place == "",
			slices.ContainsFunc(series, func(s metadata.BookPlace) bool { return samePlace(s.Position, v.Place) }),
			slices.ContainsFunc(importer.BookVolumes(names), at(v.Place)),
			v.Value == "" && slices.ContainsFunc(c.series, at(v.Place)):
			continue
		case v.Value == "", slices.ContainsFunc(names, func(n string) bool {
			return importer.FitBookTitle(v.Value, n, nil, []string{subtitle}) == importer.BookFits
		}):
			return v.Place
		}
	}
	return ""
}

func seriesText(name, place string) string { return name + " " + place }

func samePlace(a, b string) bool {
	x, err := strconv.ParseFloat(a, 64)
	y, err2 := strconv.ParseFloat(b, 64)
	return a == b || err == nil && err2 == nil && x == y
}

// editionFit is what speaks for and against one edition being the files.
type editionFit struct {
	edition  metadata.BookEdition
	evidence []BookEvidence
	against  bool // running time, language or abridging say it is another one
	proven   bool // running time or the readers say it is this one
	narrator string
	id       bool // an ISBN or ASIN of it is in the files
	off      float64
}

func (e *editionFit) add(what, result, files, book string) string {
	e.evidence = append(e.evidence, BookEvidence{What: what, Result: result, Files: files, Book: book})
	return result
}

// fitEdition compares one form with an edition of the same format. lengthMS is
// the running time of all the parts, 0 when it is not known.
func (c bookClues) fitEdition(e metadata.BookEdition, lengthMS int) editionFit {
	f := editionFit{edition: e, narrator: EvidenceUnknown, off: 1}
	shared := func(a, b []string) (string, string, string) {
		at := slices.IndexFunc(a, func(v string) bool { return slices.Contains(b, v) })
		switch {
		case at >= 0:
			return EvidenceFits, a[at], a[at]
		case len(a) == 0 || len(b) == 0:
			return EvidenceUnknown, strings.Join(a, ", "), strings.Join(b, ", ")
		}
		// Regions and reissues have ids of their own, and not all are listed.
		return EvidenceUnknown, strings.Join(a, ", "), strings.Join(b, ", ")
	}
	if len(c.isbns) > 0 || e.Format == mediafiles.BookEbook {
		r, a, b := shared(c.isbns, e.ISBNs)
		f.id = f.add("isbn", r, a, b) == EvidenceFits
	}
	if len(c.asins) > 0 {
		r, a, b := shared(c.asins, e.ASINs)
		f.id = f.add("asin", r, a, b) == EvidenceFits || f.id
	}
	if e.Format == mediafiles.BookAudiobook {
		r := EvidenceUnknown
		if lengthMS > 0 && e.LengthMS > 0 {
			f.off = math.Abs(float64(lengthMS-e.LengthMS)) / float64(e.LengthMS)
			switch {
			case f.off <= lengthFits:
				r, f.proven = EvidenceFits, true
			case f.off > lengthDiffers:
				r, f.against = EvidenceDiffers, true
			}
		}
		f.add("length", r, msText(lengthMS), msText(e.LengthMS))
		if len(c.narrators) > 0 && len(e.Narrators) > 0 {
			f.narrator = EvidenceDiffers
			if slices.ContainsFunc(c.narrators, func(n string) bool {
				return slices.ContainsFunc(e.Narrators, func(m string) bool { return importer.SameBookPerson(n, m) })
			}) {
				f.narrator = EvidenceFits
			}
		}
		f.add("narrator", f.narrator, strings.Join(c.narrators, ", "), strings.Join(e.Narrators, ", "))
		if c.abridged != "" {
			r, says := EvidenceUnknown, ""
			if e.Abridged != nil {
				says, r = "unabridged", EvidenceDiffers
				if *e.Abridged {
					says = "abridged"
				}
				if says == c.abridged {
					r = EvidenceFits
				}
				f.against = f.against || r == EvidenceDiffers
			}
			f.add("abridged", r, c.abridged, says)
		}
	}
	if len(c.languages) > 0 && e.Language != "" {
		r := EvidenceDiffers
		if slices.ContainsFunc(c.languages, func(l string) bool { return baseLanguage(l) == baseLanguage(e.Language) }) {
			r = EvidenceFits
		}
		f.add("language", r, strings.Join(c.languages, ", "), e.Language)
		f.against = f.against || r == EvidenceDiffers
	}
	return f
}

func baseLanguage(l string) string {
	base, _, _ := strings.Cut(strings.ToLower(l), "-")
	return base
}

func msText(ms int) string {
	if ms <= 0 {
		return ""
	}
	return strconv.Itoa(ms)
}

// editionPick is the edition chosen for a form. An empty id is any edition in
// the format, when the files do not tell which.
type editionPick struct {
	id       string
	evidence []BookEvidence
	why      string // why it is not certain, "" when it is
}

// Why an edition is not certain, in plain words.
const (
	whyNoReading    = "the running time, the readers or the language fit no audiobook known of this book; it can be another recording"
	whyOtherReader  = "the files name another reader than the audiobooks known of this book"
	whyTwoReadings  = "more than one audiobook of this book fits; the files do not say which one it is"
	whyOtherEbook   = "the ebook is in a language this book is not known in"
	whyMaybeTwo     = "more than one book fits"
	whyNoAuthor     = "the title fits, but the files do not name the author"
	whyOtherAuthor  = "the title fits, but the files name another author"
	whyOtherTitle   = "the files name another title than this book has"
	whyTitlePiece   = "only a part of the title fits; it can be another book"
	whyOtherPlace   = "the files say another place in the series"
	whyOtherVolume  = "the files count a volume that nothing known of this book does; it can be another volume"
	whyNoBook       = "no book fits these files; pick one by hand"
	whyNothingNamed = "neither the files nor their folder say what book this is; pick one by hand"
)

// pickEdition chooses among the editions of a form's format.
func (c bookClues) pickEdition(editions []metadata.BookEdition, format string, lengthMS int) editionPick {
	var all, left []editionFit
	for _, e := range editions {
		if e.Format != format {
			continue
		}
		f := c.fitEdition(e, lengthMS)
		if all = append(all, f); !f.against {
			left = append(left, f)
		}
	}
	if len(all) == 0 {
		return editionPick{} // the source knows none, which says nothing
	}
	closest := func(a, b editionFit) int { return cmp.Compare(a.off, b.off) }
	if format == mediafiles.BookAudiobook && !slices.ContainsFunc(left, func(f editionFit) bool { return f.proven || f.narrator == EvidenceFits }) {
		// One the files point at is ruled out. Another that says nothing of
		// itself is no proof that they are that one.
		out := slices.DeleteFunc(slices.Clone(all), func(f editionFit) bool { return !f.against || f.narrator != EvidenceFits && !f.id })
		if len(out) > 0 {
			return editionPick{evidence: slices.MinFunc(out, closest).evidence, why: whyNoReading}
		}
	}
	if len(left) == 0 {
		slices.SortStableFunc(all, closest)
		if format == mediafiles.BookEbook {
			return editionPick{evidence: all[0].evidence, why: whyOtherEbook}
		}
		return editionPick{evidence: all[0].evidence, why: whyNoReading}
	}
	if format == mediafiles.BookEbook {
		if at := slices.IndexFunc(left, func(f editionFit) bool { return f.id }); at >= 0 {
			return editionPick{id: left[at].edition.ID, evidence: left[at].evidence}
		}
		if len(left) == 1 && len(c.languages) > 0 {
			return editionPick{id: left[0].edition.ID, evidence: left[0].evidence}
		}
		return editionPick{evidence: left[0].evidence}
	}
	named := slices.DeleteFunc(slices.Clone(left), func(f editionFit) bool { return f.narrator != EvidenceFits })
	if len(named) == 0 && !slices.ContainsFunc(left, func(f editionFit) bool { return f.narrator == EvidenceUnknown }) {
		slices.SortStableFunc(left, closest)
		return editionPick{evidence: left[0].evidence, why: whyOtherReader}
	}
	fits := named
	if len(fits) == 0 {
		// The readers are not known on one side: the running time has to tell.
		fits = slices.DeleteFunc(slices.Clone(left), func(f editionFit) bool { return f.narrator == EvidenceDiffers })
		if len(fits) > 1 {
			if timed := slices.DeleteFunc(slices.Clone(fits), func(f editionFit) bool { return !f.proven }); len(timed) > 0 {
				fits = timed
			}
		}
	}
	slices.SortStableFunc(fits, func(a, b editionFit) int {
		if a.id != b.id {
			if a.id {
				return -1
			}
			return 1
		}
		return closest(a, b)
	})
	first := fits[0]
	if other := slices.IndexFunc(fits, func(f editionFit) bool { return !sameReaders(f.edition, first.edition) }); other >= 0 {
		return editionPick{evidence: first.evidence, why: whyTwoReadings}
	}
	if first.proven || first.narrator == EvidenceFits {
		return editionPick{id: first.edition.ID, evidence: first.evidence}
	}
	// One audiobook is known and nothing is against it, or for it.
	return editionPick{evidence: first.evidence}
}

// sameReaders says two editions are one reading as far as is known: a reissue
// or another region's. Without readers named, their length has to say so.
func sameReaders(a, b metadata.BookEdition) bool {
	if a.ID == b.ID {
		return true
	}
	if len(a.Narrators) != len(b.Narrators) || a.Production != b.Production && a.Production != "" && b.Production != "" {
		return false
	}
	if a.Abridged != nil && b.Abridged != nil && *a.Abridged != *b.Abridged || baseLanguage(a.Language) != baseLanguage(b.Language) {
		return false
	}
	alike := a.LengthMS > 0 && b.LengthMS > 0 && math.Abs(float64(a.LengthMS-b.LengthMS)) <= lengthDiffers*float64(b.LengthMS)
	if len(a.Narrators) == 0 {
		return alike
	}
	return !slices.ContainsFunc(a.Narrators, func(n string) bool {
		return !slices.ContainsFunc(b.Narrators, func(m string) bool { return importer.SameBookPerson(n, m) })
	})
}

// whyUnsure says why a book is not certain, "" when it is. An ISBN or ASIN of
// the book stands in for an author nobody names, never for one that differs.
func (f bookFit) whyUnsure(id bool) string {
	switch {
	case f.series.Result == EvidenceDiffers:
		return whyOtherPlace
	case f.title.Result == EvidenceDiffers:
		return whyOtherTitle
	case f.fit != importer.BookFits:
		return whyTitlePiece
	case f.author.Result == EvidenceDiffers:
		return whyOtherAuthor
	case f.author.Result == EvidenceUnknown && !id:
		return whyNoAuthor
	case f.volume && !id:
		return whyOtherVolume
	}
	return ""
}

// folderOf is the folder all the paths are in, "" for the Library folder.
func folderOf(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	dir := path.Dir(paths[0])
	for _, p := range paths[1:] {
		for dir != "." && !strings.HasPrefix(p, dir+"/") {
			dir = path.Dir(dir)
		}
	}
	if dir == "." {
		return ""
	}
	return dir
}
