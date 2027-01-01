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
	// Author check.
	if len(target.Authors) > 0 {
		switch {
		case len(b.Authors) == 0:
			add("no_author", "fail", "the name does not give the author")
		case !anyBookPersonMatch(b.Authors, target.Authors):
			add("wrong_author", "fail", fmt.Sprintf("by %s, not %s", strings.Join(b.Authors, ", "), strings.Join(target.Authors, ", ")))
		}
	}
	// Title and volume check.
	titleOK := bookTitleMatches(b.Title, target.Title)
	volWrong := wrongBookVolume(b, target)
	switch {
	case volWrong != "":
		add("wrong_volume", "fail", volWrong)
	case !titleOK:
		if b.Title == "" {
			add("wrong_title", "fail", "the name gives no book title")
		} else {
			add("wrong_title", "fail", fmt.Sprintf("holds %q, not %s", b.Title, target.Title.Name))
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
			case len(b.Narrators) == 0:
				add("no_narrator", "warn", "the name does not say who reads it")
			case !anyBookPersonMatch(b.Narrators, target.Picked.Narrators):
				add("wrong_narrator", "fail", fmt.Sprintf("read by %s, not %s", strings.Join(b.Narrators, ", "), strings.Join(target.Picked.Narrators, ", ")))
			}
		} else if len(b.Narrators) == 0 {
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

func bookTitleMatches(got string, t TitleRef) bool {
	cg := releasename.CleanName(got)
	if cg == "" {
		return false
	}
	baseGot := ""
	if base, _, ok := strings.Cut(got, ":"); ok {
		baseGot = releasename.CleanName(strings.TrimSpace(base))
	}
	candidates := append([]string{t.Name}, t.Aliases...)
	for _, name := range candidates {
		if releasename.SameName(name, cg) {
			return true
		}
		if baseGot != "" && releasename.SameName(name, baseGot) {
			return true
		}
		if base, _, ok := strings.Cut(name, ":"); ok {
			b := strings.TrimSpace(base)
			if releasename.SameName(b, cg) || (baseGot != "" && releasename.SameName(b, baseGot)) {
				return true
			}
		}
	}
	return false
}

func wrongBookVolume(b *releasename.BookInfo, target BookTarget) string {
	if b.Series == "" || b.SeriesNum == "" {
		return ""
	}
	cs := releasename.CleanName(b.Series)
	if cs == "" {
		return ""
	}
	for _, s := range target.Series {
		if !releasename.SameName(s.Name, cs) {
			continue
		}
		if s.Position != "" && !sameBookPlace(b.SeriesNum, s.Position) {
			return fmt.Sprintf("says %s, book %s; %s is book %s", b.Series, b.SeriesNum, target.Title.Name, s.Position)
		}
	}
	return ""
}

func sameBookPlace(a, b string) bool {
	if a == b {
		return true
	}
	x, err1 := strconv.ParseFloat(a, 64)
	y, err2 := strconv.ParseFloat(b, 64)
	return err1 == nil && err2 == nil && x == y
}
