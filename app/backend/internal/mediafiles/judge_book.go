package mediafiles

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// BookSeriesRef is one series a book belongs to, with its position in it.
type BookSeriesRef struct {
	Name     string
	Position string
}

// BookTarget is the book and copy (ebook or audiobook) a search judges against.
type BookTarget struct {
	Title    TitleRef
	Format   string // "ebook" or "audiobook"
	Authors  []string
	Series   []BookSeriesRef
	Picked   *BookEdition  // nil when "Any edition" or "Any narration"
	Editions []BookEdition // all editions of this book in this format
	LengthMS int           // expected audiobook running time in ms (0 when unknown)
}

// bookStep maps a parsed book Release to its ebook or audiobook ladder step,
// or "" when the name gives no usable format for the wanted form.
func bookStep(b *releasename.BookInfo) string {
	if b == nil || b.Video {
		return ""
	}
	form := b.WantedForm
	if form == "" {
		if len(b.Forms) == 1 {
			form = b.Forms[0]
		} else if b.EbookFmt != "" {
			form = BookEbook
		} else if b.AudioFmt != "" {
			form = BookAudiobook
		}
	}
	switch form {
	case BookEbook:
		switch b.EbookFmt {
		case "epub":
			return "epub"
		case "azw3":
			return "azw3"
		case "mobi":
			return "mobi"
		case "pdf", "fb2", "lit", "lrf", "djvu":
			return "pdf"
		}
		return ""
	case BookAudiobook:
		if !slices.Contains(b.Forms, BookAudiobook) && b.AudioFmt == "" && !b.Lossless {
			return ""
		}
		if b.Lossless {
			return "audio_lossless"
		}
		switch b.VBR {
		case "V0", "V1", "V2":
			return "audio_high"
		}
		// Opus at 64 kbps is high quality for speech.
		high := 128
		if b.AudioFmt == "opus" {
			high = 64
		}
		switch {
		case b.Bitrate >= high:
			return "audio_high"
		case b.Bitrate >= 64:
			return "audio_mid"
		case b.Bitrate > 0:
			return "audio_low"
		case b.AudioFmt != "" || b.VBR == "VBR":
			return "audio_mid"
		}
	}
	return ""
}

// bookTrait reports whether a book Trait matches a parsed book Release.
func bookTrait(trait string, p releasename.Result) (bool, string) {
	b := p.Book
	switch trait {
	case "epub", "azw3", "mobi", "pdf":
		return b.EbookFmt == trait, "ebook format is " + strings.ToUpper(trait)
	case "retail":
		return p.Has("retail"), "retail ebook"
	case "m4b", "mp3", "aac", "opus", "flac":
		return b.AudioFmt == trait, "audio format is " + strings.ToUpper(trait)
	case "unabridged":
		return b.Abridged != nil && !*b.Abridged, "unabridged"
	case "abridged":
		return b.Abridged != nil && *b.Abridged, "abridged"
	case "full_cast":
		return b.Production == "full_cast", "full cast narration"
	case "dramatized":
		return b.Production == "dramatized", "dramatized adaptation"
	case "dual_form":
		return len(b.Forms) == 2 || p.Has("dual_form"), "holds both ebook and audiobook"
	}
	return false, "unknown trait " + trait
}

// MatchBook checks a book Release against target, returning a Match and
// explicit match reasons (pass, warn, fail). It also adjusts audiobook bitrate
// when the Release size is far too small for the claimed bitrate.
func MatchBook(rel *ReleaseFacts, target BookTarget) (Match, []Reason) {
	p := &rel.Parse
	if p.Book == nil {
		return Match{Conf: releasename.Unknown, Detail: "not a book release"}, []Reason{
			{Step: "match", Rule: "not_book", Effect: "fail", Detail: "not a book release"},
		}
	}
	b := p.Book
	b.WantedForm = target.Format
	var reasons []Reason
	add := func(rule, effect, detail string) {
		reasons = append(reasons, Reason{Step: "match", Rule: rule, Effect: effect, Detail: detail})
	}
	if b.Video {
		return Match{Conf: releasename.Unknown, Detail: "a video release, not a book"}, []Reason{
			{Step: "match", Rule: "not_book", Effect: "fail", Detail: "a video release, not a book"},
		}
	}
	// Wrong form (ebook vs audiobook).
	if len(b.Forms) > 0 && !slices.Contains(b.Forms, target.Format) {
		var why string
		if target.Format == BookAudiobook {
			fmtWord := strings.ToUpper(b.EbookFmt)
			if fmtWord != "" {
				why = fmt.Sprintf("an ebook (%s), not an audiobook", fmtWord)
			} else {
				why = "an ebook, not an audiobook"
			}
		} else {
			fmtWord := strings.ToUpper(b.AudioFmt)
			if fmtWord != "" {
				why = fmt.Sprintf("an audiobook (%s), not an ebook", fmtWord)
			} else {
				why = "an audiobook, not an ebook"
			}
		}
		add("wrong_form", "fail", why)
	}
	if len(b.Forms) == 2 {
		add("dual_form", "warn", "holds both an ebook and an audiobook; only the "+target.Format+" is used")
	}
	// Multi-book pack.
	if b.Pack {
		add("book_pack", "fail", "holds several books in one release")
	}
	// Resolve effective author, title and narrators using what we know about
	// the wanted book (handles bare trailing narrators, reversed "Title - Author",
	// and separator-less scene names like "Mara.Ellwood.The.Salt.Lantern.2015.EPUB").
	effAuthors := slices.Clone(b.Authors)
	effTitle := b.Title
	effNarrators := slices.Clone(b.Narrators)
	if b.Trailing != "" {
		knownNarrators := allBookNarrators(target)
		trailingPeople := splitBookTrailingPeople(b.Trailing)
		if len(effNarrators) == 0 && len(knownNarrators) > 0 && anyBookPersonMatch(trailingPeople, knownNarrators) {
			effNarrators = trailingPeople
			b.Narrators = trailingPeople
		} else {
			// A bare last segment that does not fit any known narrator of this
			// book is treated as part of the title (unsure / wrong book).
			if effTitle != "" {
				effTitle = effTitle + " - " + b.Trailing
			} else {
				effTitle = b.Trailing
			}
		}
	}
	// When a specific edition is picked, its language (and title, if localized)
	// decides what matches instead of the book's original language or Pick rules.
	titleRef := target.Title
	if target.Picked != nil {
		if lang := bookLangCode(target.Picked.Language); lang != "" {
			titleRef.OriginalLanguage = lang
			b.PickedLanguage = lang
		}
		if edName := strings.TrimSpace(target.Picked.Name); edName != "" && !strings.EqualFold(edName, titleRef.Name) && !slices.Contains(titleRef.Aliases, edName) {
			titleRef.Aliases = append(slices.Clone(titleRef.Aliases), edName)
		}
	}
	target.Title = titleRef

	// Reversed "Title - Author" (e.g. "The Salt Lantern - Mara Ellwood (epub)").
	if len(effAuthors) > 0 && effTitle != "" && b.Trailing == "" && len(target.Authors) > 0 {
		if !anyBookPersonMatch(effAuthors, target.Authors) && !bookTitleMatches(effTitle, target.Title) {
			joined := strings.Join(effAuthors, " ")
			if bookTitleMatches(joined, target.Title) && anyBookPersonMatch([]string{effTitle}, target.Authors) {
				effAuthors, effTitle = []string{effTitle}, joined
			}
		}
	}
	// Separator-less scene names (e.g. "Mara.Ellwood.The.Salt.Lantern.2015.RETAIL.EPUB.eBook-GRP").
	if len(effAuthors) == 0 && b.Body != "" && len(target.Authors) > 0 {
		if ma, mt, ok := matchBookInBody(b.Body, target); ok {
			effAuthors, effTitle = []string{ma}, mt
		}
	}

	// Author check.
	if len(target.Authors) > 0 {
		switch {
		case len(effAuthors) == 0:
			add("no_author", "fail", "the name does not give the author")
		case !anyBookPersonMatch(effAuthors, target.Authors):
			add("wrong_author", "fail", fmt.Sprintf("by %s, not %s", strings.Join(effAuthors, ", "), strings.Join(target.Authors, ", ")))
		}
	}
	// Title and volume check.
	titleOK := bookTitleMatches(effTitle, target.Title)
	volWrong := wrongBookVolume(b, target)
	switch {
	case volWrong != "":
		add("wrong_volume", "fail", volWrong)
	case !titleOK:
		if effTitle == "" {
			add("wrong_title", "fail", "the name gives no book title")
		} else {
			add("wrong_title", "fail", fmt.Sprintf("holds %q, not %s", effTitle, target.Title.Name))
		}
	}

	// Audiobook checks: abridged, dramatized adaptation, narrator, bitrate vs size.
	if target.Format == BookAudiobook {
		if b.Abridged != nil && *b.Abridged {
			wantAbridged := target.Picked != nil && target.Picked.Abridged != nil && *target.Picked.Abridged
			if !wantAbridged {
				add("abridged", "fail", "abridged edition; unabridged was wanted")
			}
		}
		if b.Production == "dramatized" {
			wantDramatized := false
			if target.Picked != nil {
				wantDramatized = target.Picked.Production == "dramatized"
			} else {
				wantDramatized = slices.ContainsFunc(target.Editions, func(e BookEdition) bool { return e.Production == "dramatized" })
			}
			if !wantDramatized {
				if target.Picked != nil {
					add("production", "fail", "dramatized adaptation; the picked edition is not dramatized")
				} else {
					add("production", "fail", "dramatized adaptation; this book has no dramatized edition")
				}
			}
		}
		if target.Picked != nil && len(target.Picked.Narrators) > 0 {
			switch {
			case len(effNarrators) == 0:
				add("no_narrator", "fail", fmt.Sprintf("the name does not say who reads it; pick it by hand if it is %s", strings.Join(target.Picked.Narrators, ", ")))
			case !anyBookPersonMatch(effNarrators, target.Picked.Narrators):
				add("wrong_narrator", "fail", fmt.Sprintf("read by %s, not %s", strings.Join(effNarrators, ", "), strings.Join(target.Picked.Narrators, ", ")))
			}
		} else if len(effNarrators) == 0 {
			add("no_narrator", "warn", "the name does not say who reads it")
		}
		// Bitrate vs size sanity check: bytes * 8 / length_ms == kbps.
		if target.LengthMS > 0 && rel.Size > 0 && !b.Lossless {
			actual := int(math.Round(float64(rel.Size) * 8 / float64(target.LengthMS)))
			if b.Bitrate > 0 && actual > 0 && actual*10 < b.Bitrate*6 {
				claimed := b.Bitrate
				b.Bitrate = actual
				add("bitrate_size", "warn", fmt.Sprintf("says %d kbps, but its size fits about %d kbps for this length", claimed, actual))
			} else if b.Bitrate == 0 && actual > 0 {
				b.Bitrate = actual
			}
		}
	}

	m := Match{Title: &target.Title, Conf: releasename.Sure, Detail: target.Title.Name + " (" + target.Format + ")"}
	return m, reasons
}

func anyBookPersonMatch(got, want []string) bool {
	for _, a := range got {
		for _, b := range want {
			if sameBookPerson(a, b) {
				return true
			}
		}
	}
	return false
}

func sameBookPerson(a, b string) bool {
	ca, cb := releasename.CleanName(a), releasename.CleanName(b)
	if ca == "" || cb == "" {
		return false
	}
	if ca == cb {
		return true
	}
	wa, wb := strings.Fields(ca), strings.Fields(cb)
	if len(wa) == len(wb) && len(wa) == 2 && wa[0] == wb[1] && wa[1] == wb[0] {
		return true // "Ellwood Mara" vs "Mara Ellwood"
	}
	return false
}

func allBookNarrators(target BookTarget) []string {
	var out []string
	add := func(list []string) {
		for _, n := range list {
			if n != "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	if target.Picked != nil {
		add(target.Picked.Narrators)
	}
	for _, e := range target.Editions {
		add(e.Narrators)
	}
	return out
}

func splitBookTrailingPeople(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '&' })
	var out []string
	for _, p := range parts {
		for _, sub := range strings.Split(p, " and ") {
			if sub = strings.TrimSpace(sub); sub != "" {
				out = append(out, sub)
			}
		}
	}
	return out
}

// matchBookInBody checks whether a separator-less release body (such as a
// dot-separated scene release) consists solely of a wanted author and a wanted
// book title (in either order), with no unexplained words left over.
func matchBookInBody(body string, target BookTarget) (author, title string, ok bool) {
	bw := bookBodyWords(body)
	if len(bw) == 0 {
		return "", "", false
	}
	titles := append([]string{target.Title.Name}, target.Title.Aliases...)
	for _, a := range target.Authors {
		aw := bookBodyWords(a)
		if len(aw) == 0 {
			continue
		}
		authorForms := [][]string{aw}
		if len(aw) == 2 {
			authorForms = append(authorForms, []string{aw[1], aw[0]})
		}
		for _, af := range authorForms {
			for _, t := range titles {
				twFull := bookBodyWords(t)
				twClean := strings.Fields(releasename.CleanName(t))
				titleForms := [][]string{twFull}
				if len(twClean) > 0 && !slices.Equal(twClean, twFull) {
					titleForms = append(titleForms, twClean)
				}
				for _, tw := range titleForms {
					if len(tw) == 0 || len(af)+len(tw) != len(bw) {
						continue
					}
					if slices.Equal(bw[:len(af)], af) && slices.Equal(bw[len(af):], tw) {
						return a, t, true
					}
					if slices.Equal(bw[:len(tw)], tw) && slices.Equal(bw[len(tw):], af) {
						return a, t, true
					}
				}
			}
		}
	}
	return "", "", false
}

func bookBodyWords(s string) []string {
	var out []string
	var cur strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func bookTitleMatches(got string, t TitleRef) bool {
	cg := releasename.CleanName(got)
	if cg == "" {
		return false
	}
	gotMain, gotSub, gotHasColon := strings.Cut(got, ":")
	gotMainClean := releasename.CleanName(strings.TrimSpace(gotMain))
	gotSubClean := releasename.CleanName(strings.TrimSpace(gotSub))

	candidates := append([]string{t.Name}, t.Aliases...)
	for _, name := range candidates {
		if releasename.SameName(name, cg) {
			return true
		}
		wantMain, wantSub, wantHasColon := strings.Cut(name, ":")
		if gotHasColon && wantHasColon {
			if releasename.SameName(strings.TrimSpace(wantMain), gotMainClean) &&
				releasename.SameName(strings.TrimSpace(wantSub), gotSubClean) {
				return true
			}
			continue
		}
		if gotHasColon && !wantHasColon {
			// Release carries a subtitle the book does not know: unsure, not a match.
			continue
		}
	}
	return false
}

func wrongBookVolume(b *releasename.BookInfo, target BookTarget) string {
	if b.SeriesNum == "" {
		return ""
	}
	if b.Series != "" {
		cs := releasename.CleanName(b.Series)
		if cs != "" {
			for _, s := range target.Series {
				if !releasename.SameName(s.Name, cs) {
					continue
				}
				if s.Position != "" && !sameBookPlace(b.SeriesNum, s.Position) {
					return fmt.Sprintf("says %s, book %s; %s is book %s", b.Series, b.SeriesNum, target.Title.Name, s.Position)
				}
				return ""
			}
		}
	}
	// Volume stated without a matching series name (e.g. "(Book 2)"): check
	// against the book's own series position(s).
	if len(target.Series) == 0 {
		return fmt.Sprintf("says book %s; %s is not in a series", b.SeriesNum, target.Title.Name)
	}
	for _, s := range target.Series {
		if s.Position == "" || sameBookPlace(b.SeriesNum, s.Position) {
			return ""
		}
	}
	return fmt.Sprintf("says book %s; %s is book %s", b.SeriesNum, target.Title.Name, target.Series[0].Position)
}

func sameBookPlace(a, b string) bool {
	if a == b {
		return true
	}
	x, err1 := strconv.ParseFloat(a, 64)
	y, err2 := strconv.ParseFloat(b, 64)
	return err1 == nil && err2 == nil && x == y
}

func bookLangCode(s string) string {
	if code, ok := normalizeLanguage(s); ok {
		return code
	}
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexAny(s, "-_"); i > 0 {
		s = s[:i]
	}
	return s
}

func (v *Verdict) bookPickedLanguage(p releasename.Result, want string) {
	if len(p.Languages) == 0 {
		v.add("hard", "language", "pass", "no language in the name; assumed "+LanguageName(want)+" for the picked edition", 0)
		return
	}
	for _, l := range p.Languages {
		if SameLanguage(l, want) {
			v.add("hard", "language", "pass", LanguageName(l)+" matches the picked edition", 0)
			return
		}
	}
	v.add("hard", "language", "fail", "language "+LanguageName(p.Languages[0])+" does not match the picked "+LanguageName(want)+" edition", 0)
}
