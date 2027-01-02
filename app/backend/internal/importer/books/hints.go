package books

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/language"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/tags"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// clean makes a value readable: one line, single spaces, no control characters.
func clean(s string) string { return tags.Clean(strings.Join(strings.Fields(s), " ")) }

// addHint adds a value the list does not have yet from the same place.
func addHint(list []Hint, v string, from Origin, field string) []Hint {
	h := Hint{Value: v, From: from, Field: field}
	if v == "" || len(list) >= maxHints || slices.Contains(list, h) {
		return list
	}
	return append(list, h)
}

var (
	abridged   = regexp.MustCompile(`(?i)\babridged\b`)
	unabridged = regexp.MustCompile(`(?i)\bunabridged\b|\bnot abridged\b`)
	// everyTitle are titles that say nothing: a track number, a program's default.
	everyTitle = regexp.MustCompile(`(?i)^(?:(?:track|audio ?track|part|chapter|disc|cd|title|unknown|untitled|unknown album|unknown title)[ ._-]*\d*|\d{0,3})$`)
)

// title adds a title, and whether it says it is abridged.
func (h *Hints) title(v string, from Origin, field string) {
	h.abridged(v, from, field)
	if !everyTitle.MatchString(v) {
		h.Titles = addHint(h.Titles, v, from, field)
	}
}

func (h *Hints) abridged(v string, from Origin, field string) {
	switch {
	case unabridged.MatchString(v):
		h.Abridged = addHint(h.Abridged, "unabridged", from, field)
	case abridged.MatchString(v):
		h.Abridged = addHint(h.Abridged, "abridged", from, field)
	}
}

func (h *Hints) series(name, place string, from Origin, field string) {
	if name = clean(name); name == "" || len(h.Series) >= maxHints {
		return
	}
	name, inName := splitPlace(name)
	if place = clean(place); place == "" {
		place = inName
	}
	if f, err := strconv.ParseFloat(place, 64); err == nil && len(place) < 12 {
		place = strconv.FormatFloat(f, 'f', -1, 64) // calibre writes 2.0
	}
	s := SeriesHint{Hint{name, from, field}, place}
	if !slices.Contains(h.Series, s) {
		h.Series = append(h.Series, s)
	}
}

var seriesPlace = regexp.MustCompile(`(?i)^(.+?)[\s,:;(\[-]*(?:\b(?:book|vol\.?|volume|part|no\.?)\s*|#\s*)(\d{1,3}(?:\.\d{1,2})?(?:\s*-\s*\d{1,3})?)\)?\]?$`)

// splitPlace takes the place off a series name: "The Tidewater Lamps, Book 2".
func splitPlace(s string) (name, place string) {
	if m := seriesPlace.FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(m[1]), strings.ReplaceAll(m[2], " ", "")
	}
	return s, ""
}

var (
	asinForm = regexp.MustCompile(`^B[0-9A-Z]{9}$`)
	isbnIn   = regexp.MustCompile(`\b97[89][- ]?(?:\d[- ]?){9}\d\b|\b\d[- ]?(?:\d[- ]?){8}[\dXx]\b`)
	asinIn   = regexp.MustCompile(`\bB0[0-9A-Z]{8}\b`)
)

func (h *Hints) isbn(v, field string) bool {
	v = metadata.CleanISBN(strings.TrimPrefix(strings.TrimPrefix(lower(v), "urn:"), "isbn:"))
	h.ISBNs = addHint(h.ISBNs, v, FromTag, field)
	return v != ""
}

// asin adds a store id. Books that have an ISBN of 10 use it as theirs.
func (h *Hints) asin(v, field string) {
	v = strings.ToUpper(strings.TrimSpace(v))
	if asinForm.MatchString(v) || len(v) == 10 && metadata.CleanISBN(v) != "" {
		h.ASINs = addHint(h.ASINs, v, FromTag, field)
	}
}

// identifier adds what a book calls itself: an ISBN, a store id, or an id of
// its own that says nothing.
func (h *Hints) identifier(v, scheme, field string) {
	kind, id, ok := strings.Cut(strings.TrimPrefix(lower(v), "urn:"), ":")
	if !ok {
		kind, id = lower(scheme), v
	}
	switch kind {
	case "asin", "mobi-asin", "amazon", "audible_asin":
		h.asin(id, field)
	case "", "isbn", "isbn13", "isbn-13", "isbn10", "isbn-10":
		h.isbn(id, field)
	}
}

func (h *Hints) language(v, field string) {
	switch lower(v) {
	case "und", "mul", "zxx", "mis":
		return
	}
	if t, err := language.Parse(v); err == nil {
		b, _ := t.Base()
		v = b.String()
	}
	h.Languages = addHint(h.Languages, v, FromTag, field)
}

var (
	peopleApart = regexp.MustCompile(`\s*(?:;|/|&|\+|\band\b|\bwith\b)\s*`)
	readBy      = regexp.MustCompile(`(?i)^(?:written by|narrated by|read by|by|author|narrator)[: ]+`)
	noName      = regexp.MustCompile(`(?i)^(?:unknown( artist| author)?|various( artists| authors)?|n/?a|none|<unknown>)$`)
)

// addPeople adds each name of a value. A comma parts names only when every
// piece is a full name, since "Ellwood, Mara" is one person.
func addPeople(list []Hint, v string, from Origin, field string) []Hint {
	for _, p := range peopleApart.Split(v, -1) {
		pieces := strings.Split(p, ",")
		for _, s := range pieces {
			if len(strings.Fields(s)) < 2 {
				pieces = []string{p}
				break
			}
		}
		for _, s := range pieces {
			if s = readBy.ReplaceAllString(clean(strings.Trim(s, " ,")), ""); !noName.MatchString(s) {
				list = addHint(list, s, from, field)
			}
		}
	}
	return list
}

var (
	inBrackets = regexp.MustCompile(`\s*[\[({][^\])}]*[\])}]`)
	leadNumber = regexp.MustCompile(`^\d{1,3}(?:\.\d)?\s*[-._)]+\s*`)
)

// nameHints is what a file or folder name says: a title, a store id, an ISBN
// and whether it is abridged. Which part of a path is the author and which the
// series is left to the matching step, which knows the Library's own layout.
func nameHints(name string, from Origin) Hints {
	var h Hints
	h.abridged(name, from, "")
	for _, m := range asinIn.FindAllString(name, 4) {
		h.ASINs = addHint(h.ASINs, m, from, "")
	}
	for _, m := range isbnIn.FindAllString(name, 4) {
		h.ISBNs = addHint(h.ISBNs, metadata.CleanISBN(m), from, "")
	}
	t := name
	if !strings.Contains(t, " ") {
		t = strings.NewReplacer("_", " ", ".", " ").Replace(t)
	}
	if s := leadNumber.ReplaceAllString(clean(inBrackets.ReplaceAllString(t, "")), ""); s != "" {
		t = s
	}
	if t = clean(t); !everyTitle.MatchString(t) {
		h.Titles = addHint(h.Titles, t, from, "")
	}
	return h
}

// merge joins the hints of several files: every value once for each place it
// came from, those most files have first.
func merge(all []Hints) Hints {
	list := func(pick func(Hints) []Hint) []Hint { return byCount(all, pick, maxHints) }
	return Hints{
		Titles:     list(func(h Hints) []Hint { return h.Titles }),
		Subtitles:  list(func(h Hints) []Hint { return h.Subtitles }),
		Authors:    list(func(h Hints) []Hint { return h.Authors }),
		Narrators:  list(func(h Hints) []Hint { return h.Narrators }),
		Series:     byCount(all, func(h Hints) []SeriesHint { return h.Series }, maxHints),
		ISBNs:      list(func(h Hints) []Hint { return h.ISBNs }),
		ASINs:      list(func(h Hints) []Hint { return h.ASINs }),
		Languages:  list(func(h Hints) []Hint { return h.Languages }),
		Publishers: list(func(h Hints) []Hint { return h.Publishers }),
		Abridged:   list(func(h Hints) []Hint { return h.Abridged }),
	}
}

func byCount[T comparable](all []Hints, pick func(Hints) []T, most int) []T {
	count := map[T]int{}
	var out []T
	for _, h := range all {
		for _, v := range pick(h) {
			if count[v]++; count[v] == 1 {
				out = append(out, v)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b T) int { return count[b] - count[a] })
	return out[:min(len(out), most)]
}
