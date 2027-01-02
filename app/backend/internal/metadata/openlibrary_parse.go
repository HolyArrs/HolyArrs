package metadata

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// JSON shapes returned by Open Library's public REST API.

type olText struct {
	raw string
}

func (t *olText) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		t.raw = s
		return nil
	}
	var obj struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(b, &obj) == nil {
		t.raw = obj.Value
	}
	return nil
}

func (t olText) text() string { return t.raw }

type olKeyRef struct {
	Key string `json:"key"`
}

type olSearchResponse struct {
	NumFound int           `json:"numFound"`
	Docs     []olSearchDoc `json:"docs"`
}

type olSearchDoc struct {
	Key              string   `json:"key"`
	Title            string   `json:"title"`
	Subtitle         string   `json:"subtitle"`
	AuthorKey        []string `json:"author_key"`
	AuthorName       []string `json:"author_name"`
	FirstPublishYear int      `json:"first_publish_year"`
	CoverI           int      `json:"cover_i"`
	Language         []string `json:"language"`
}

func (d olSearchDoc) toBookRow() (BookRow, bool) {
	id := cleanOLKey(d.Key, "/works/")
	title := bookName(d.Title)
	if !olWorkID.MatchString(id) || title == "" {
		return BookRow{}, false
	}
	authors := make([]BookAuthorName, 0, min(len(d.AuthorName), len(d.AuthorKey)))
	for i := 0; i < len(d.AuthorName) && i < len(d.AuthorKey); i++ {
		aid := cleanOLKey(d.AuthorKey[i], "/authors/")
		name := bookName(d.AuthorName[i])
		if olAuthorID.MatchString(aid) && name != "" {
			authors = append(authors, BookAuthorName{ID: aid, Name: name})
		}
	}
	var first string
	if d.FirstPublishYear > 0 && d.FirstPublishYear <= 9999 {
		first = strconv.Itoa(d.FirstPublishYear)
	}
	var cover *PictureRecord
	if d.CoverI > 0 {
		cover = &PictureRecord{V: strconv.Itoa(d.CoverI), W: 500, H: 750}
	}
	var lang string
	for _, l := range d.Language {
		if code := openLibraryLang(l); code != "" {
			lang = code
			break
		}
	}
	return BookRow{
		ID:             id,
		Source:         OpenLibrarySource,
		Title:          title,
		Subtitle:       bookName(d.Subtitle),
		Authors:        authors,
		Language:       lang,
		FirstPublished: first,
		Cover:          cover,
	}, true
}

type olAuthorSearchResponse struct {
	Docs []struct {
		Key       string `json:"key"`
		Name      string `json:"name"`
		WorkCount int    `json:"work_count"`
	} `json:"docs"`
}

type olWork struct {
	Key              string   `json:"key"`
	Title            string   `json:"title"`
	Subtitle         string   `json:"subtitle"`
	Description      olText   `json:"description"`
	FirstPublishDate string   `json:"first_publish_date"`
	Subjects         []string `json:"subjects"`
	Covers           []int    `json:"covers"`
	Authors          []struct {
		Author olKeyRef `json:"author"`
	} `json:"authors"`
}

type olEditionsResponse struct {
	Entries []olEdition `json:"entries"`
}

type olContributor struct {
	Role string `json:"role"`
	Name string `json:"name"`
}

type olEdition struct {
	Key            string              `json:"key"`
	Title          string              `json:"title"`
	Subtitle       string              `json:"subtitle"`
	Publishers     []string            `json:"publishers"`
	PublishDate    string              `json:"publish_date"`
	PhysicalFormat string              `json:"physical_format"`
	ISBN10         []string            `json:"isbn_10"`
	ISBN13         []string            `json:"isbn_13"`
	NumberOfPages  int                 `json:"number_of_pages"`
	Languages      []olKeyRef          `json:"languages"`
	Contributors   []olContributor     `json:"contributors"`
	Covers         []int               `json:"covers"`
	Identifiers    map[string][]string `json:"identifiers"`
	Works          []olKeyRef          `json:"works"`
}

type olAuthor struct {
	Key            string   `json:"key"`
	Name           string   `json:"name"`
	Bio            olText   `json:"bio"`
	AlternateNames []string `json:"alternate_names"`
	BirthDate      string   `json:"birth_date"`
	DeathDate      string   `json:"death_date"`
	Photos         []int    `json:"photos"`
}

type olAuthorWorksResponse struct {
	Size    int `json:"size"`
	Entries []struct {
		Key              string `json:"key"`
		Title            string `json:"title"`
		Subtitle         string `json:"subtitle"`
		FirstPublishDate string `json:"first_publish_date"`
		Covers           []int  `json:"covers"`
	} `json:"entries"`
}

func buildOpenLibraryBook(workID string, work olWork, rawEditions []olEdition, authors []BookAuthorName, lang string) Book {
	cover := olCoverRecord(work.Covers)
	ids := map[string]string{"openlibrary": workID}
	firstPub := parseOpenLibraryDate(work.FirstPublishDate)
	var workLang string
	editions := make([]BookEdition, 0, len(rawEditions))
	for _, re := range rawEditions {
		ed, ok := re.toBookEdition(work.Title)
		if !ok {
			continue
		}
		if cover == nil && ed.Cover != nil {
			cover = ed.Cover
		}
		if workLang == "" && ed.Language != "" {
			workLang = ed.Language
		}
		if ed.Published != "" && (firstPub == "" || ed.Published < firstPub) {
			firstPub = ed.Published
		}
		if ids["goodreads"] == "" {
			for _, g := range re.Identifiers["goodreads"] {
				if bookSiteID.MatchString(g) {
					ids["goodreads"] = g
					break
				}
			}
		}
		editions = append(editions, ed)
	}
	genres := cleanOpenLibrarySubjects(work.Subjects)
	b := Book{
		ID:               workID,
		Source:           OpenLibrarySource,
		Title:            bookName(work.Title),
		Subtitle:         bookName(work.Subtitle),
		Overview:         bookText(work.Description.text(), bookTextMax),
		Language:         workLang,
		FirstPublished:   firstPub,
		Authors:          authors,
		Genres:           genres,
		IDs:              ids,
		Cover:            cover,
		Editions:         editions,
		EditionsComplete: false,
	}
	wantLang := bookLanguageCode(lang)
	b.PreferredEbook = pickOpenLibraryPreferred(b.Editions, BookEbook, wantLang)
	b.PreferredAudiobook = pickOpenLibraryPreferred(b.Editions, BookAudiobook, wantLang)
	return b
}

func (re olEdition) toBookEdition(workTitle string) (BookEdition, bool) {
	eid := cleanOLKey(re.Key, "/books/")
	if !olEditionID.MatchString(eid) {
		return BookEdition{}, false
	}
	var isbns []string
	for _, raw := range append(slices.Clone(re.ISBN13), re.ISBN10...) {
		if c := CleanISBN(raw); c != "" && !slices.Contains(isbns, c) {
			isbns = append(isbns, c)
		}
	}
	var asins []string
	for _, raw := range re.Identifiers["amazon"] {
		raw = strings.ToUpper(strings.TrimSpace(raw))
		if bookASIN.MatchString(raw) && !slices.Contains(asins, raw) {
			asins = append(asins, raw)
		}
	}
	var lang string
	for _, l := range re.Languages {
		if code := openLibraryLang(l.Key); code != "" {
			lang = code
			break
		}
	}
	var publisher string
	if len(re.Publishers) > 0 {
		publisher = bookName(re.Publishers[0])
	}
	var narrators []string
	for _, c := range re.Contributors {
		role := strings.ToLower(c.Role)
		if strings.Contains(role, "narrat") || strings.Contains(role, "read") || strings.Contains(role, "voice") || strings.Contains(role, "perform") {
			if nm := bookName(c.Name); nm != "" && !slices.Contains(narrators, nm) {
				narrators = append(narrators, nm)
			}
		}
	}
	format := classifyOpenLibraryFormat(re.PhysicalFormat, len(narrators) > 0)
	title := bookName(re.Title)
	if title == "" {
		title = bookName(workTitle)
	}
	return BookEdition{
		ID:        eid,
		Format:    format,
		Title:     title,
		Language:  lang,
		Publisher: publisher,
		Published: parseOpenLibraryDate(re.PublishDate),
		ISBNs:     isbns,
		ASINs:     asins,
		Pages:     re.NumberOfPages,
		Narrators: narrators,
		Cover:     olCoverRecord(re.Covers),
	}, true
}

func attachMatchedEdition(b Book, raw olEdition, isbn string) Book {
	if ed, ok := raw.toBookEdition(b.Title); ok {
		if isbn != "" && !slices.Contains(ed.ISBNs, isbn) {
			ed.ISBNs = append([]string{isbn}, ed.ISBNs...)
		}
		ed.clean(b.Title)
		if idx := slices.IndexFunc(b.Editions, func(e BookEdition) bool { return e.ID == ed.ID }); idx >= 0 {
			for _, v := range ed.ISBNs {
				if !slices.Contains(b.Editions[idx].ISBNs, v) {
					b.Editions[idx].ISBNs = append(b.Editions[idx].ISBNs, v)
				}
			}
			return b
		}
		b.Editions = append(b.Editions, ed)
		return b
	}
	if isbn == "" {
		return b
	}
	for _, e := range b.Editions {
		if slices.Contains(e.ISBNs, isbn) {
			return b
		}
	}
	if len(b.Editions) > 0 {
		b.Editions[0].ISBNs = append(b.Editions[0].ISBNs, isbn)
		return b
	}
	b.Editions = append(b.Editions, BookEdition{
		ID:     "OL0M",
		Format: BookPrint,
		Title:  b.Title,
		ISBNs:  []string{isbn},
	})
	return b
}

func classifyOpenLibraryFormat(physical string, hasNarrator bool) string {
	s := strings.ToLower(strings.TrimSpace(physical))
	switch {
	case strings.Contains(s, "audio"),
		strings.Contains(s, "mp3"),
		strings.Contains(s, "cd"),
		strings.Contains(s, "cassette"),
		strings.Contains(s, "audible"),
		strings.Contains(s, "spoken"),
		strings.Contains(s, "sound recording"):
		return BookAudiobook
	case strings.Contains(s, "ebook"),
		strings.Contains(s, "e-book"),
		strings.Contains(s, "electronic"),
		strings.Contains(s, "kindle"),
		strings.Contains(s, "epub"),
		strings.Contains(s, "pdf"),
		strings.Contains(s, "digital"),
		strings.Contains(s, "nook"),
		strings.Contains(s, "kobo"),
		strings.Contains(s, "overdrive"),
		strings.Contains(s, "mobi"):
		return BookEbook
	case hasNarrator && s == "":
		return BookAudiobook
	default:
		return BookPrint
	}
}

func pickOpenLibraryPreferred(editions []BookEdition, format, wantLang string) string {
	var fallback string
	for _, e := range editions {
		if e.Format != format {
			continue
		}
		if fallback == "" {
			fallback = e.ID
		}
		if wantLang != "" && strings.EqualFold(e.Language, wantLang) {
			return e.ID
		}
	}
	return fallback
}

func olCoverRecord(ids []int) *PictureRecord {
	for _, id := range ids {
		if id > 0 {
			return &PictureRecord{V: strconv.Itoa(id), W: 500, H: 750}
		}
	}
	return nil
}

func cleanOLKey(raw, prefix string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, prefix)
	s = strings.TrimPrefix(s, "/")
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	return s
}

func cleanOpenLibrarySubjects(subjects []string) []string {
	out := make([]string, 0, min(len(subjects), 8))
	for _, s := range subjects {
		s = bookName(s)
		// Drop Open Library housekeeping/internal tags like "Accessible book", "Protected DAISY", "nyt:...".
		low := strings.ToLower(s)
		if s == "" || len(s) > 40 || strings.Contains(s, ":") ||
			strings.HasPrefix(low, "accessible book") ||
			strings.HasPrefix(low, "protected daisy") ||
			strings.HasPrefix(low, "in library") ||
			strings.HasPrefix(low, "lending library") ||
			strings.HasPrefix(low, "overdrive") {
			continue
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
			if len(out) >= 8 {
				break
			}
		}
	}
	return out
}

var (
	olYearOnly    = regexp.MustCompile(`\b(1[5-9][0-9]{2}|20[0-9]{2})\b`)
	olDateLayouts = []struct {
		layout string
		out    string
	}{
		{"2006-01-02", "2006-01-02"},
		{"2006-01", "2006-01"},
		{"2006", "2006"},
		{"January 2, 2006", "2006-01-02"},
		{"Jan 2, 2006", "2006-01-02"},
		{"Jan. 2, 2006", "2006-01-02"},
		{"2 January 2006", "2006-01-02"},
		{"2 Jan 2006", "2006-01-02"},
		{"January 2006", "2006-01"},
		{"Jan 2006", "2006-01"},
		{"Jan. 2006", "2006-01"},
	}
)

func parseOpenLibraryDate(raw string) string {
	s := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if s == "" {
		return ""
	}
	for _, f := range olDateLayouts {
		if t, err := time.Parse(f.layout, s); err == nil {
			return bookDate(t.Format(f.out))
		}
	}
	if m := olYearOnly.FindString(s); m != "" {
		return bookDate(m)
	}
	return ""
}

var olLangMap = map[string]string{
	"eng": "en", "spa": "es", "fre": "fr", "fra": "fr", "ger": "de", "deu": "de",
	"ita": "it", "por": "pt", "jpn": "ja", "chi": "zh", "zho": "zh", "rus": "ru",
	"dut": "nl", "nld": "nl", "pol": "pl", "swe": "sv", "nor": "no", "nob": "no",
	"nno": "no", "dan": "da", "fin": "fi", "kor": "ko", "ara": "ar", "tur": "tr",
	"cze": "cs", "ces": "cs", "hun": "hu", "ukr": "uk", "heb": "he", "hin": "hi",
	"gre": "el", "ell": "el", "rum": "ro", "ron": "ro", "cat": "ca", "vie": "vi",
	"tha": "th", "ind": "id",
}

func openLibraryLang(raw string) string {
	s := strings.ToLower(cleanOLKey(raw, "/languages/"))
	if mapped, ok := olLangMap[s]; ok {
		return mapped
	}
	if len(s) == 2 && bookLang.MatchString(s) {
		return s
	}
	return ""
}
