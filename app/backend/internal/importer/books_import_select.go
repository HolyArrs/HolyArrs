package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/archive"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/unrar"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// bookPendingFiles checks whether any expected book/audio file reported by the
// Downloader in FilesSeen is missing on disk or shorter than its listed size.
func bookPendingFiles(root string, seen []domain.SeenFile, format string) string {
	if len(seen) == 0 {
		return ""
	}
	cands, _ := candidates(root, seen)
	if len(cands) == 0 {
		return ""
	}
	missing, copying := 0, 0
	for _, c := range cands {
		if !IsBookFile(c.Path) {
			continue
		}
		fi, err := os.Stat(c.Path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				missing++
			}
			continue
		}
		if c.Size > 0 && fi.Mode().IsRegular() && fi.Size() < c.Size {
			copying++
		}
	}
	if missing > 0 {
		if format == mediafiles.BookAudiobook {
			return BookPartsPendingWhy
		}
		return NotPresentYetWhy
	}
	if copying > 0 {
		if format == mediafiles.BookAudiobook {
			return BookPartsPendingWhy
		}
		return CopyingWhy
	}
	return ""
}

func hasArchiveCandidates(cands []Candidate) bool {
	for _, c := range cands {
		if unrar.IsVolume(c.Path) && unrar.IsFirstVolume(c.Path) {
			return true
		}
		if k, first := archive.Of(c.Path); k != "" && first {
			return true
		}
	}
	return false
}

func hasDirectBookFiles(cands []Candidate) bool {
	for _, c := range cands {
		if IsBookFile(c.Path) {
			return true
		}
	}
	return false
}

func hasVideoCandidate(cands, unpacked []Candidate) bool {
	for _, c := range append(append([]Candidate{}, cands...), unpacked...) {
		if IsVideoFile(c.Path) {
			return true
		}
	}
	return false
}

func bookReadErrWhy(err error) string {
	var ref *BookRefusal
	if errors.As(err, &ref) {
		switch ref.Why {
		case books.Locked:
			return "the book file is locked or copy protected"
		case books.Damaged:
			return "the book file looks damaged or cut short"
		case books.PastLimit:
			return "the download holds more files than HolyArrs reads at once"
		}
		if ref.Detail != "" {
			return ref.Detail
		}
	}
	return err.Error()
}

// selectBookForm picks the single matching form (ebook or audiobook) from a
// scanned download folder. Any mismatch, ambiguity, missing part or damaged
// file returns a plain refusal reason instead of guessing.
func selectBookForm(bf BookFolder, wantFormat string, rules mediafiles.PickRulesBody) (BookForm, []BookExtra, string) {
	for _, rf := range bf.Refused {
		if rf.Why == books.Locked {
			return BookForm{}, nil, fmt.Sprintf("the book file %s is locked or copy protected", path.Base(rf.Path))
		}
		if rf.Why == books.Damaged {
			return BookForm{}, nil, fmt.Sprintf("the book file %s is damaged or cut short", path.Base(rf.Path))
		}
	}

	var matched []BookForm
	var extras []BookExtra
	otherFormat := false
	matchedBooks := 0
	for _, b := range bf.Books {
		bookHit := false
		for _, f := range b.Forms {
			if f.Format == wantFormat {
				matched = append(matched, f)
				bookHit = true
			} else {
				otherFormat = true
			}
		}
		if bookHit {
			matchedBooks++
			for _, ex := range b.Extras {
				if ex.Kind == books.ExtraPicture || ex.Kind == books.ExtraCue || (wantFormat == mediafiles.BookAudiobook && ex.Kind == books.ExtraPDF) {
					extras = append(extras, ex)
				}
			}
		}
	}

	if len(matched) == 0 {
		if otherFormat {
			if wantFormat == mediafiles.BookAudiobook {
				return BookForm{}, nil, "the download holds an ebook, not an audiobook"
			}
			return BookForm{}, nil, "the download holds an audiobook, not an ebook"
		}
		return BookForm{}, nil, "no book files found in the download"
	}
	if matchedBooks > 1 {
		return BookForm{}, nil, "the download holds more than one book; pick which one by hand"
	}

	chosen := matched[0]
	if wantFormat == mediafiles.BookEbook && len(matched) > 1 {
		order := []string{BookEPUB, BookAZW3, BookMOBI, BookPDF}
		bestRank := func(f BookForm) (int, int) {
			step := mediafiles.BookStepForFile(mediafiles.BookEbook, f.Type, "", 0)
			prRank := mediafiles.BookStepRank(step, rules)
			idx := slices.Index(order, f.Type)
			if idx < 0 {
				idx = len(order)
			}
			return prRank, -idx
		}
		for _, cand := range matched[1:] {
			r1, o1 := bestRank(cand)
			r0, o0 := bestRank(chosen)
			if r1 > r0 || (r1 == r0 && o1 > o0) {
				chosen = cand
			}
		}
	} else if wantFormat == mediafiles.BookAudiobook && len(matched) > 1 {
		return BookForm{}, nil, "the download holds more than one audiobook; pick which one by hand"
	}

	if wantFormat == mediafiles.BookAudiobook {
		for _, d := range chosen.Doubts {
			switch d.Kind {
			case BookPartMissing:
				if d.Detail != "" {
					return BookForm{}, nil, "audiobook parts are missing (" + d.Detail + ")"
				}
				return BookForm{}, nil, "audiobook parts are missing"
			case BookPartRefused:
				if d.Detail != "" {
					return BookForm{}, nil, "an audiobook part could not be read (" + d.Detail + ")"
				}
				return BookForm{}, nil, "an audiobook part could not be read"
			}
		}
	}
	if len(chosen.Parts) == 0 {
		return BookForm{}, nil, "no book files found in the download"
	}
	return chosen, extras, ""
}

func bookNarratorFor(ver mediafiles.Version, editions []mediafiles.BookEdition, f BookForm) string {
	if ver.BookFormat != mediafiles.BookAudiobook {
		return ""
	}
	if ver.BookEditionID != nil {
		for _, e := range editions {
			if e.ID == *ver.BookEditionID && len(e.Narrators) > 0 {
				return e.Narrators[0]
			}
		}
	}
	for _, e := range editions {
		if e.Format == mediafiles.BookAudiobook && e.Preferred && len(e.Narrators) > 0 {
			return e.Narrators[0]
		}
	}
	if len(f.Hints.Narrators) > 0 {
		return f.Hints.Narrators[0].Value
	}
	return ""
}

func bookPrimaryCodec(f BookForm) string {
	for _, p := range f.Parts {
		if p.Codec != "" {
			return p.Codec
		}
	}
	return ""
}
