package releasename

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// KindBook is the kind of a parsed book or audiobook Release name.
const KindBook = "book"

// BookInfo is what a book or audiobook Release name says.
type BookInfo struct {
	Authors    []string `json:"authors,omitempty"`
	Title      string   `json:"title,omitempty"`
	Series     string   `json:"series,omitempty"`
	SeriesNum  string   `json:"series_num,omitempty"`
	Narrators  []string `json:"narrators,omitempty"`
	// Trailing holds a bare trailing " - Segment" that was not explicitly
	// marked "Read by ...". The matcher accepts it as a narrator only when it
	// matches a narrator of one of the book's editions.
	Trailing   string   `json:"trailing,omitempty"`
	// Body is the cleaned name with brackets, formats, year, language and group
	// removed, for matching scene/dot-separated names when no " - " split exists.
	Body       string   `json:"-"`
	Forms      []string `json:"forms,omitempty"`      // "ebook", "audiobook"
	EbookFmt   string   `json:"ebook_fmt,omitempty"`  // epub, azw3, mobi, pdf, ...
	AudioFmt   string   `json:"audio_fmt,omitempty"`  // m4b, m4a, mp3, flac, aac, opus, ogg, wav, ...
	Lossless   bool     `json:"lossless,omitempty"`
	Bitrate    int      `json:"bitrate,omitempty"`    // kbps
	VBR        string   `json:"vbr,omitempty"`        // V0, V1, V2, VBR
	Abridged   *bool    `json:"abridged,omitempty"`   // true: abridged, false: unabridged, nil: not stated
	Production string   `json:"production,omitempty"` // "dramatized", "full_cast", ""
	Pack       bool     `json:"pack,omitempty"`       // multi-book pack
	Video      bool     `json:"video,omitempty"`      // movie or TV release in book search
	// WantedForm is the form being judged ("ebook" or "audiobook"), set from
	// Hints.BookFormat or by the book matcher so StepFor knows which ladder
	// applies to a dual-form Release.
	WantedForm string `json:"-"`
	// PickedLanguage is the normalized ISO 639-1 language of an explicitly
	// picked book edition; when set, Judge compares against it instead of
	// rules.Language or Title.OriginalLanguage.
	PickedLanguage string `json:"-"`
	Conf           Conf   `json:"conf"`
}

// IsBook reports whether the name was read as a book Release.
func (r *Result) IsBook() bool { return r.Book != nil }

var ebookFormats = map[string]struct {
	norm string
	rank int
}{
	"epub": {"epub", 4},
	"azw3": {"azw3", 3}, "kf8": {"azw3", 3}, "azw": {"azw3", 3},
	"mobi": {"mobi", 2}, "prc": {"mobi", 2},
	"pdf":  {"pdf", 1},
	"fb2":  {"fb2", 1}, "lit": {"lit", 1}, "lrf": {"lrf", 1}, "djvu": {"djvu", 1},
}

var audiobookFormats = map[string]struct {
	norm     string
	lossless bool
}{
	"m4b": {"m4b", false}, "m4a": {"m4a", false}, "mp3": {"mp3", false},
	"aac": {"aac", false}, "opus": {"opus", false}, "ogg": {"ogg", false}, "vorbis": {"ogg", false},
	"wma": {"wma", false}, "mka": {"mka", false},
	"flac": {"flac", true}, "alac": {"alac", true}, "wav": {"wav", true}, "aiff": {"aiff", true}, "aif": {"aiff", true},
}

var bookBitrates = map[int]bool{
	16: true, 24: true, 32: true, 48: true, 56: true, 64: true, 80: true, 96: true,
	112: true, 128: true, 160: true, 192: true, 224: true, 256: true, 320: true,
}

var (
	reBookBracket     = regexp.MustCompile(`[\[(]([^\[\]()]+)[\])]`)
	reBookKbps        = regexp.MustCompile(`(?i)\b(\d{2,3})\s*(?:kbps|kbit|kbits|k)\b`)
	reBookReadBy      = regexp.MustCompile(`(?i)^(?:read|narrated|performed|voiced)\s+by\s+(.+)$`)
	reBookNarratorLbl = regexp.MustCompile(`(?i)^narrator\s*[:\-]\s*(.+)$`)
	reBookPackRange   = regexp.MustCompile(`(?i)\b(?:books?|vols?\.?|volumes?|parts?)\s*\d+\s*[-–]\s*\d+\b|#\d+\s*[-–]\s*\d+\b|\b\d+\s*[-–]\s*books?\b|\b(?:all\s+)?\d+\s+books?\b`)
	reBookPackWord    = regexp.MustCompile(`(?i)\b(?:complete\s+(?:series|trilogy|duology|quartet|collection|set|works|novels)|box\s*set|omnibus|trilogy|duology|quartet|anthology)\b`)
	reBookSeriesNum   = regexp.MustCompile(`(?i)^(.+?)(?:,\s*|\s+)(?:(?:book|vol\.?|volume|#)\s*0?(\d+(?:\.\d+)?)|0?(\d+(?:\.\d+)?))$`)
	reBookBareNum     = regexp.MustCompile(`(?i)^(?:book|vol\.?|volume|#)\s*0?(\d+(?:\.\d+)?)$`)
	reBookDramatized  = regexp.MustCompile(`(?i)\b(?:dramatized(?:\s+adaptation)?|dramatised(?:\s+adaptation)?|graphic\s*audio|radio\s+drama|audio\s+drama)\b`)
	reBookFullCast    = regexp.MustCompile(`(?i)\bfull[\s\-]+cast\b`)
	reBookVideoTag    = regexp.MustCompile(`(?i)(?:^|[\s._\-\[(])(?:2160p|1080p|720p|480p|web-?dl|webrip|bluray|blu-ray|bdrip|brrip|hdtv|remux|dvdrip|hdcam|telesync|x264|x265|h\.?264|h\.?265|hevc|xvid)(?:$|[\s._\-\])])`)
	reBookWord        = regexp.MustCompile(`[a-z0-9]+`)
	reBookWrapSeries  = regexp.MustCompile(`(?i)\b(?:collection|series|cycle|saga|chronicles|trilogy|duology|quartet)$`)
	reBookLeadingArt  = regexp.MustCompile(`(?i)^(?:the|a|an)\s+`)
	reBookBy          = regexp.MustCompile(`(?i)^(.+?)\s+by\s+(.+)$`)
	reBookSceneGroup  = regexp.MustCompile(`-([A-Za-z0-9]{2,16})$`)
	reBookDotSplit    = regexp.MustCompile(`(?:\.)+`)
)

// bookLangCodes maps language words/codes that appear in book release tags
// like "(German)" or "[ENG / EPUB MOBI]" to ISO 639-1 codes.
var bookLangCodes = map[string]string{
	"en": "en", "eng": "en", "english": "en", "de": "de", "ger": "de", "deu": "de", "german": "de", "deutsch": "de",
	"fr": "fr", "fre": "fr", "fra": "fr", "french": "fr", "francais": "fr", "es": "es", "spa": "es", "spanish": "es", "espanol": "es",
	"it": "it", "ita": "it", "italian": "it", "italiano": "it", "pt": "pt", "por": "pt", "portuguese": "pt",
	"nl": "nl", "dut": "nl", "nld": "nl", "dutch": "nl", "ru": "ru", "rus": "ru", "russian": "ru", "pl": "pl", "pol": "pl", "polish": "pl",
	"ja": "ja", "jpn": "ja", "japanese": "ja", "zh": "zh", "chi": "zh", "zho": "zh", "chinese": "zh", "ko": "ko", "kor": "ko", "korean": "ko",
	"sv": "sv", "swe": "sv", "swedish": "sv", "no": "no", "nor": "no", "norwegian": "no", "da": "da", "dan": "da", "danish": "da",
	"fi": "fi", "fin": "fi", "finnish": "fi", "ar": "ar", "ara": "ar", "arabic": "ar",
}

func addBookLang(r *Result, code string) {
	if code != "" && !slices.Contains(r.Languages, code) {
		r.Languages = append(r.Languages, code)
	}
}

func parseBook(name string, h Hints) Result {
	r := Result{Original: name, Kind: sure(KindBook)}
	r.Year.Conf, r.Resolution.Conf, r.Source.Conf, r.Codec.Conf, r.HDR.Conf, r.Group.Conf = Unknown, Unknown, Unknown, Unknown, Unknown, Unknown
	b := &BookInfo{WantedForm: h.BookFormat, Conf: Unknown}
	r.Book = b
	flags := map[string]bool{}
	s := strings.TrimSpace(decodeHTMLCodes(name))
	if n := sitePrefixLen(s); n > 0 {
		s = s[n:]
		flags["site_prefix"] = true
	}
	s = musicTrimEnd(dropFormatRunes(s))
	sawExe, sawVideoExt := false, false
	for {
		i := strings.LastIndexByte(s, '.')
		if i < 0 {
			break
		}
		ext := strings.ToLower(s[i+1:])
		switch {
		case exeExt[ext]:
			sawExe = true
		case videoExt[ext]:
			if sawExe {
				flags["double_extension"] = true
			}
			sawVideoExt = true
		case isBookExt(ext):
			if sawExe {
				flags["double_extension"] = true
			}
			applyBookFormat(b, ext)
		default:
			i = -1
		}
		if i < 0 {
			break
		}
		s = musicTrimEnd(s[:i])
	}
	if sawExe {
		flags["executable"] = true
	}
	bookSafetyScan(s, h.FileList, flags)
	if len(s) > maxMusicName {
		s = strings.ToValidUTF8(s[:maxMusicName], "")
		for len(s) > 0 && !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}

	// Pull format, bitrate, abridged, production, year, series and narrator
	// from brackets and parentheses without clobbering the main segments.
	cleaned := reBookBracket.ReplaceAllStringFunc(s, func(m string) string {
		inner := strings.TrimSpace(m[1 : len(m)-1])
		if inner == "" {
			return " "
		}
		if readBookParen(&r, b, inner, flags) {
			return " "
		}
		return m
	})
	cleaned = strings.Join(strings.Fields(cleaned), " ")

	// Video/movie release masquerading in a book search: has video tags or
	// video extension and no book/audiobook format.
	if (sawVideoExt || reBookVideoTag.MatchString(s)) && len(b.Forms) == 0 {
		b.Video = true
		vp := Parse(name, Hints{Size: h.Size})
		r.Title, r.Year, r.Resolution, r.Source, r.Codec, r.Group = vp.Title, vp.Year, vp.Resolution, vp.Source, vp.Codec, vp.Group
		b.Title = vp.Title.Value
		b.Conf = vp.Title.Conf
		finishBookFlags(&r, b, flags)
		return r
	}

	// Normalize underscores (e.g. "Mara_Ellwood_-_The_Salt_Lantern_(epub)")
	// and dot-separated scene names (e.g. "Mara.Ellwood.The.Salt.Lantern.2015.RETAIL.EPUB.eBook-GRP").
	cleaned = normalizeBookSeparators(&r, b, cleaned, flags)

	// Check for multi-book pack markers on the cleaned text before splitting,
	// unless "Collection" is merely a wrapper segment or part of the title.
	if reBookPackRange.MatchString(cleaned) || reBookPackWord.MatchString(cleaned) {
		b.Pack = true
	}

	// Split on " - " (with spaces, preserving hyphens inside words/names).
	rawSegs := strings.Split(cleaned, " - ")
	var segs []string
	for _, seg := range rawSegs {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		if consumeBookTagSegment(&r, b, seg, flags) {
			continue
		}
		// Strip trailing bare format/year/retail/language tags from a segment if present.
		seg = stripBookTrailingTags(&r, b, seg, flags)
		seg = strings.TrimSpace(seg)
		if seg != "" {
			segs = append(segs, seg)
		}
	}

	// Also inspect remaining segments for inline "Read by ..." or pack ranges.
	var kept []string
	for _, seg := range segs {
		if ns := readNarratorText(seg); len(ns) > 0 {
			addNarrators(b, ns)
			continue
		}
		if reBookDramatized.MatchString(seg) {
			b.Production = "dramatized"
			seg = strings.TrimSpace(reBookDramatized.ReplaceAllString(seg, ""))
			if seg == "" {
				continue
			}
		}
		if reBookFullCast.MatchString(seg) {
			if b.Production == "" {
				b.Production = "full_cast"
			}
			seg = strings.TrimSpace(reBookFullCast.ReplaceAllString(seg, ""))
			if seg == "" {
				continue
			}
		}
		kept = append(kept, seg)
	}
	b.Body = strings.Join(kept, " ")

	// Assign author(s), series, title, and optional bare trailing segment.
	assignBookSegments(b, kept)

	// Re-check pack: if we found a specific book title after a wrapper segment
	// like "The Tidewater Lamps Collection", it holds one book, not a pack.
	// Ranges ("Books 1-2") and explicit pack words ("Trilogy", "Omnibus",
	// "Box Set") stay packs.
	if b.Title != "" {
		r.Title = Field[string]{Value: b.Title, Conf: b.Conf}
	} else {
		r.Title = Field[string]{Value: cleaned, Conf: Guess}
	}
	if b.AudioFmt != "" {
		r.Audio.Format = b.AudioFmt
	}
	finishBookFlags(&r, b, flags)
	return r
}

func isBookExt(ext string) bool {
	if _, ok := ebookFormats[ext]; ok {
		return true
	}
	_, ok := audiobookFormats[ext]
	return ok
}

func applyBookFormat(b *BookInfo, w string) bool {
	if f, ok := ebookFormats[w]; ok {
		if !slices.Contains(b.Forms, "ebook") {
			b.Forms = append(b.Forms, "ebook")
		}
		if b.EbookFmt == "" || ebookFormats[b.EbookFmt].rank < f.rank {
			b.EbookFmt = f.norm
		}
		return true
	}
	if f, ok := audiobookFormats[w]; ok {
		if !slices.Contains(b.Forms, "audiobook") {
			b.Forms = append(b.Forms, "audiobook")
		}
		if b.AudioFmt == "" || (f.lossless && !b.Lossless) || (f.norm == "m4b" && !b.Lossless) {
			b.AudioFmt, b.Lossless = f.norm, f.lossless
		}
		return true
	}
	return false
}

func bookSafetyScan(s string, files []string, flags map[string]bool) {
	for _, w := range reBookWord.FindAllString(foldSafety(s), -1) {
		switch w {
		case "password", "passworded":
			flags["password_hint"] = true
		case "sample":
			flags["sample"] = true
		case "retail":
			flags["retail"] = true
		}
	}
	for _, f := range files {
		lf := strings.ToLower(musicTrimEnd(dropFormatRunes(f)))
		if j := strings.LastIndexByte(lf, '.'); j >= 0 && exeExt[lf[j+1:]] {
			flags["executable"] = true
		}
		musicFileSafety(f, flags)
	}
}

func finishBookFlags(r *Result, b *BookInfo, flags map[string]bool) {
	if len(b.Forms) == 2 {
		flags["dual_form"] = true
	}
	for f := range flags {
		r.Flags = append(r.Flags, f)
	}
	slices.Sort(r.Flags)
}

// readBookParen inspects a single bracketed/parenthesised group and consumes it
// when it holds tags, year, abridged/unabridged, production, narrator, or
// series + volume number.
func readBookParen(r *Result, b *BookInfo, inner string, flags map[string]bool) bool {
	low := strings.ToLower(strings.TrimSpace(inner))
	if isYearWord(low) {
		if r.Year.Value == 0 {
			y, _ := strconv.Atoi(low)
			r.Year = sure(y)
		}
		return true
	}
	if code, ok := bookLangCodes[low]; ok {
		addBookLang(r, code)
		return true
	}
	if ns := readNarratorText(inner); len(ns) > 0 {
		addNarrators(b, ns)
		return true
	}
	if reBookDramatized.MatchString(inner) {
		b.Production = "dramatized"
		return true
	}
	if reBookFullCast.MatchString(inner) {
		if b.Production == "" {
			b.Production = "full_cast"
		}
		return true
	}
	if low == "unabridged" {
		v := false
		b.Abridged = &v
		return true
	}
	if low == "abridged" {
		v := true
		b.Abridged = &v
		return true
	}
	if reBookPackRange.MatchString(inner) || reBookPackWord.MatchString(inner) {
		b.Pack = true
		return true
	}
	if readBookTagGroup(r, b, inner, flags) {
		return true
	}
	// "(The Tidewater Lamps, Book 1)", "(Tidewater Lamps 2)", "(Book 2)"
	if m := reBookBareNum.FindStringSubmatch(inner); m != nil {
		b.SeriesNum = trimLeadZero(m[1])
		return true
	}
	if m := reBookSeriesNum.FindStringSubmatch(inner); m != nil {
		ser := strings.TrimSpace(strings.TrimRight(m[1], ",-"))
		num := m[2]
		if num == "" {
			num = m[3]
		}
		if ser != "" && num != "" && !isYearWord(num) {
			b.Series = ser
			b.SeriesNum = trimLeadZero(num)
			return true
		}
	}
	return false
}

// readBookTagGroup returns true when every token in s is a book/audio format,
// bitrate, abridged/unabridged, year, retail, or punctuation/joiner.
func readBookTagGroup(r *Result, b *BookInfo, s string, flags map[string]bool) bool {
	if m := reBookKbps.FindStringSubmatch(s); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && bookBitrates[n] {
			b.Bitrate = n
		}
	}
	cleaned := reBookKbps.ReplaceAllString(s, " ")
	toks := reBookWord.FindAllString(strings.ToLower(cleaned), -1)
	if len(toks) == 0 {
		return false
	}
	matchedTag := false
	for _, w := range toks {
		if isBookTagToken(w) {
			matchedTag = true
			continue
		}
		if _, ok := bookLangCodes[w]; ok {
			matchedTag = true
			continue
		}
		if w == "and" || w == "with" || w == "audio" || w == "ebook" || w == "ebooks" || w == "audiobook" || w == "audiobooks" || w == "drm" || w == "free" || w == "drmfree" {
			matchedTag = true
			continue
		}
		return false
	}
	if !matchedTag {
		return false
	}
	// Apply all tags in this group.
	for _, w := range toks {
		applyBookFormat(b, w)
		if code, ok := bookLangCodes[w]; ok {
			addBookLang(r, code)
			continue
		}
		switch w {
		case "unabridged":
			v := false
			b.Abridged = &v
		case "abridged":
			v := true
			b.Abridged = &v
		case "lossless":
			b.Lossless = true
			if !slices.Contains(b.Forms, "audiobook") {
				b.Forms = append(b.Forms, "audiobook")
			}
		case "v0":
			b.VBR = "V0"
		case "v1":
			b.VBR = "V1"
		case "v2":
			b.VBR = "V2"
		case "vbr":
			if b.VBR == "" {
				b.VBR = "VBR"
			}
		case "retail":
			flags["retail"] = true
		case "ebook", "ebooks":
			if !slices.Contains(b.Forms, "ebook") {
				b.Forms = append(b.Forms, "ebook")
			}
		case "audiobook", "audiobooks":
			if !slices.Contains(b.Forms, "audiobook") {
				b.Forms = append(b.Forms, "audiobook")
			}
		default:
			if n, err := strconv.Atoi(w); err == nil {
				switch {
				case isYearWord(w) && r.Year.Value == 0:
					r.Year = sure(n)
				case bookBitrates[n] && b.Bitrate == 0:
					b.Bitrate = n
				}
			}
		}
	}
	return true
}

func isBookTagToken(w string) bool {
	if _, ok := ebookFormats[w]; ok {
		return true
	}
	if _, ok := audiobookFormats[w]; ok {
		return true
	}
	switch w {
	case "unabridged", "abridged", "lossless", "cbr", "vbr", "v0", "v1", "v2", "kbps", "kbit", "retail", "converted", "fixed", "proper", "repack", "chapters", "chapterized", "hq":
		return true
	}
	if isYearWord(w) {
		return true
	}
	if n, err := strconv.Atoi(w); err == nil && bookBitrates[n] {
		return true
	}
	return false
}

func consumeBookTagSegment(r *Result, b *BookInfo, seg string, flags map[string]bool) bool {
	if readBookTagGroup(r, b, seg, flags) {
		return true
	}
	if reBookDramatized.MatchString(seg) && len(strings.Fields(seg)) <= 4 {
		b.Production = "dramatized"
		return true
	}
	if reBookFullCast.MatchString(seg) && len(strings.Fields(seg)) <= 4 {
		if b.Production == "" {
			b.Production = "full_cast"
		}
		return true
	}
	return false
}

func normalizeBookSeparators(r *Result, b *BookInfo, s string, flags map[string]bool) string {
	// Replace underscores used as spaces ("Mara_Ellwood_-_The_Salt_Lantern").
	if strings.Contains(s, "_") && !strings.Contains(s, " ") {
		s = strings.Join(strings.Fields(strings.ReplaceAll(s, "_", " ")), " ")
	}
	// Dot-separated scene names ("Mara.Ellwood.The.Salt.Lantern.2015.RETAIL.EPUB.eBook-GRP").
	if !strings.Contains(s, " ") && strings.Count(s, ".") >= 3 {
		if m := reBookSceneGroup.FindStringSubmatchIndex(s); m != nil {
			grp := s[m[2]:m[3]]
			low := strings.ToLower(grp)
			if !isBookTagToken(low) && low != "ebook" && low != "audiobook" {
				r.Group = Field[string]{Value: grp, Conf: Likely}
				s = s[:m[0]]
			}
		}
		s = strings.Join(strings.Fields(reBookDotSplit.ReplaceAllString(s, " ")), " ")
		// Strip trailing scene tags from right to left (eBook, EPUB, RETAIL, 2015, etc.).
		s = stripBookTrailingTags(r, b, s, flags)
	}
	return s
}

func stripBookTrailingTags(r *Result, b *BookInfo, seg string, flags map[string]bool) string {
	fields := strings.Fields(seg)
	for len(fields) > 1 {
		last := strings.ToLower(strings.Trim(fields[len(fields)-1], "[]()"))
		if _, ok := ebookFormats[last]; ok {
			applyBookFormat(b, last)
			fields = fields[:len(fields)-1]
			continue
		}
		if _, ok := audiobookFormats[last]; ok {
			applyBookFormat(b, last)
			fields = fields[:len(fields)-1]
			continue
		}
		switch last {
		case "ebook", "ebooks":
			if !slices.Contains(b.Forms, "ebook") {
				b.Forms = append(b.Forms, "ebook")
			}
			fields = fields[:len(fields)-1]
			continue
		case "audiobook", "audiobooks":
			if !slices.Contains(b.Forms, "audiobook") {
				b.Forms = append(b.Forms, "audiobook")
			}
			fields = fields[:len(fields)-1]
			continue
		case "retail":
			flags["retail"] = true
			fields = fields[:len(fields)-1]
			continue
		case "unabridged":
			v := false
			b.Abridged = &v
			fields = fields[:len(fields)-1]
			continue
		case "abridged":
			v := true
			b.Abridged = &v
			fields = fields[:len(fields)-1]
			continue
		case "proper", "repack", "fixed", "converted", "drmfree":
			fields = fields[:len(fields)-1]
			continue
		}
		if isYearWord(last) && len(b.Forms) > 0 {
			if r.Year.Value == 0 {
				y, _ := strconv.Atoi(last)
				r.Year = sure(y)
			}
			fields = fields[:len(fields)-1]
			continue
		}
		break
	}
	return strings.Join(fields, " ")
}

func readNarratorText(s string) []string {
	s = strings.TrimSpace(s)
	var body string
	if m := reBookReadBy.FindStringSubmatch(s); m != nil {
		body = m[1]
	} else if m := reBookNarratorLbl.FindStringSubmatch(s); m != nil {
		body = m[1]
	} else {
		return nil
	}
	return splitPeople(body)
}

func addNarrators(b *BookInfo, names []string) {
	for _, n := range names {
		if n != "" && !slices.Contains(b.Narrators, n) {
			b.Narrators = append(b.Narrators, n)
		}
	}
}

func assignBookSegments(b *BookInfo, segs []string) {
	switch len(segs) {
	case 0:
		return
	case 1:
		// "The Salt Lantern by Mara Ellwood"
		if m := reBookBy.FindStringSubmatch(segs[0]); m != nil {
			title, author := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
			if title != "" && author != "" {
				b.Title = title
				b.Authors = splitPeople(author)
				b.Conf = Sure
				return
			}
		}
		b.Title = segs[0]
		b.Conf = Guess
	case 2:
		b.Authors = splitPeople(segs[0])
		b.Title = segs[1]
		b.Conf = Sure
	case 3:
		b.Authors = splitPeople(segs[0])
		b.Conf = Sure
		// Case A: Middle segment is Series + Number ("Tidewater Lamps 02")
		// or Series Collection wrapper ("The Tidewater Lamps Collection").
		if ser, num, ok := splitSeriesSegment(segs[1]); ok {
			if b.Series == "" {
				b.Series = ser
			}
			if b.SeriesNum == "" {
				b.SeriesNum = num
			}
			b.Title = segs[2]
			return
		}
		if reBookWrapSeries.MatchString(segs[1]) && !looksLikePersonName(segs[2]) {
			if b.Series == "" {
				b.Series = strings.TrimSpace(reBookWrapSeries.ReplaceAllString(segs[1], ""))
			}
			b.Title = segs[2]
			return
		}
		// Case B: Audiobook (or dual-form) with a bare trailing segment:
		// keep it in Trailing so the matcher only accepts it as a narrator
		// when it fits a narrator of one of the book's editions.
		if slices.Contains(b.Forms, "audiobook") && len(b.Narrators) == 0 && looksLikePersonName(segs[2]) {
			b.Title = segs[1]
			b.Trailing = segs[2]
			return
		}
		// Fallback: treat segment 1 as series and segment 2 as title if segment 2
		// starts with an article, otherwise join 1 + 2 as title with subtitle.
		if reBookLeadingArt.MatchString(segs[2]) {
			if b.Series == "" {
				b.Series = segs[1]
			}
			b.Title = segs[2]
		} else {
			b.Title = segs[1] + " - " + segs[2]
		}
	default:
		// 4+ segments: Author - Series - Title - Trailing
		b.Authors = splitPeople(segs[0])
		b.Conf = Sure
		if ser, num, ok := splitSeriesSegment(segs[1]); ok {
			if b.Series == "" {
				b.Series = ser
			}
			if b.SeriesNum == "" {
				b.SeriesNum = num
			}
		} else if b.Series == "" {
			b.Series = strings.TrimSpace(reBookWrapSeries.ReplaceAllString(segs[1], ""))
		}
		last := segs[len(segs)-1]
		if slices.Contains(b.Forms, "audiobook") && len(b.Narrators) == 0 && looksLikePersonName(last) {
			b.Trailing = last
			b.Title = strings.Join(segs[2:len(segs)-1], " - ")
		} else {
			b.Title = strings.Join(segs[2:], " - ")
		}
	}
}

func splitSeriesSegment(seg string) (series, num string, ok bool) {
	if reBookPackRange.MatchString(seg) {
		return "", "", false
	}
	m := reBookSeriesNum.FindStringSubmatch(seg)
	if m == nil {
		return "", "", false
	}
	ser := strings.TrimSpace(strings.TrimRight(m[1], ",-"))
	n := m[2]
	if n == "" {
		n = m[3]
	}
	if ser == "" || n == "" || isYearWord(n) {
		return "", "", false
	}
	return ser, trimLeadZero(n), true
}

func looksLikePersonName(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || reBookLeadingArt.MatchString(s) {
		return false
	}
	if strings.ContainsAny(s, "0123456789:!?") {
		return false
	}
	words := strings.Fields(s)
	if len(words) < 1 || len(words) > 6 {
		return false
	}
	for _, w := range words {
		lw := strings.ToLower(w)
		if lw == "and" || lw == "&" || lw == "with" {
			continue
		}
		r, _ := utf8.DecodeRuneInString(w)
		if !unicode.IsUpper(r) {
			return false
		}
	}
	return true
}

// splitPeople splits co-authors or co-narrators and turns "Last, First" into
// "First Last".
func splitPeople(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	// Split on " & ", " and ", "; " first.
	re := regexp.MustCompile(`(?i)\s+(?:&|and)\s+|;\s*`)
	parts := re.Split(s, -1)
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		// "Ellwood, Mara" -> "Mara Ellwood" (only one comma, both sides short).
		if strings.Count(p, ",") == 1 {
			last, first, _ := strings.Cut(p, ",")
			last, first = strings.TrimSpace(last), strings.TrimSpace(first)
			if last != "" && first != "" && len(strings.Fields(last)) <= 2 && len(strings.Fields(first)) <= 3 {
				out = append(out, first+" "+last)
				continue
			}
		}
		if strings.Count(p, ",") >= 2 {
			for _, sub := range strings.Split(p, ",") {
				if sub = strings.TrimSpace(sub); sub != "" {
					out = append(out, sub)
				}
			}
			continue
		}
		out = append(out, p)
	}
	return out
}

func trimLeadZero(n string) string {
	if strings.Contains(n, ".") {
		return strings.TrimLeft(n, "0")
	}
	n = strings.TrimLeft(n, "0")
	if n == "" {
		return "0"
	}
	return n
}
