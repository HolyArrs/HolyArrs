package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/archive"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/unrar"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// bookPendingFiles checks whether any expected book/audio file reported by the
// Downloader in FilesSeen is missing on disk or shorter than its listed size.
// Dead symlinks are not treated as pending so the reader can refuse them.
func bookPendingFiles(root string, seen []domain.SeenFile, format string) string {
	if len(seen) == 0 {
		// Usenet/SABnzbd downloads have no FilesSeen: still wait if partial
		// download files (.part/.!qB/.crdownload) exist under root.
		if hasPartialBookFiles(root) {
			if format == mediafiles.BookAudiobook {
				return BookPartsPendingWhy
			}
			return CopyingWhy
		}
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
		lfi, lerr := os.Lstat(c.Path)
		if lerr != nil {
			if errors.Is(lerr, fs.ErrNotExist) {
				missing++
			}
			continue
		}
		if lfi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if c.Size > 0 && lfi.Mode().IsRegular() && lfi.Size() < c.Size {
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

func hasPartialBookFiles(root string) bool {
	found := false
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		low := strings.ToLower(d.Name())
		for _, suf := range []string{".!qb", ".part", ".crdownload", ".utpart"} {
			if strings.HasSuffix(low, suf) {
				found = true
				return filepath.SkipAll
			}
		}
		return nil
	})
	return found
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

// hasDirectBookFiles reports whether cands already holds a book file matching
// wantFormat (so an audiobook RAR sitting next to a companion booklet.pdf
// still gets unpacked).
func hasDirectBookFiles(cands []Candidate, wantFormat string) bool {
	for _, c := range cands {
		if !IsBookFile(c.Path) {
			continue
		}
		audio := IsAudio(filepath.Ext(c.Path))
		if wantFormat == mediafiles.BookAudiobook && audio {
			return true
		}
		if wantFormat == mediafiles.BookEbook && !audio {
			return true
		}
	}
	return false
}

// commonCandidateDir returns the deepest directory containing every candidate
// path (or fallback when cands is empty).
func commonCandidateDir(cands []Candidate, fallback string) string {
	if len(cands) == 0 {
		return fallback
	}
	cur := filepath.Dir(filepath.Clean(cands[0].Path))
	for _, c := range cands[1:] {
		d := filepath.Dir(filepath.Clean(c.Path))
		for cur != d && !strings.HasPrefix(d, cur+string(filepath.Separator)) {
			parent := filepath.Dir(cur)
			if parent == cur {
				return fallback
			}
			cur = parent
		}
	}
	return cur
}

// filterBookFolder restricts a scanned BookFolder to only the files in allowed
// (keyed by cleaned absolute path), keeping unrelated torrents sharing the
// same download folder from interfering with this import.
func filterBookFolder(bf BookFolder, baseDir string, allowed map[string]bool) BookFolder {
	keep := func(rel string) bool {
		return allowed[filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(rel)))]
	}
	out := bf
	out.Refused = nil
	out.Books = nil
	for _, rf := range bf.Refused {
		if keep(rf.Path) {
			out.Refused = append(out.Refused, rf)
		}
	}
	for _, b := range bf.Books {
		nb := b
		nb.Forms = nil
		nb.Extras = nil
		for _, f := range b.Forms {
			nf := f
			nf.Parts = nil
			for _, p := range f.Parts {
				if keep(p.Path) {
					nf.Parts = append(nf.Parts, p)
				}
			}
			if len(nf.Parts) > 0 {
				nb.Forms = append(nb.Forms, nf)
			}
		}
		for _, ex := range b.Extras {
			if keep(ex.Path) {
				nb.Extras = append(nb.Extras, ex)
			}
		}
		if len(nb.Forms) > 0 {
			out.Books = append(out.Books, nb)
		}
	}
	return out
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
	if wantFormat == mediafiles.BookEbook {
		order := []string{BookEPUB, BookAZW3, BookMOBI, BookPDF}
		hasAnyAllowed := slices.ContainsFunc(rules.Steps, func(s mediafiles.Step) bool { return s.Allowed })
		bestRank := func(f BookForm) (int, int) {
			step := mediafiles.BookStepForFile(mediafiles.BookEbook, f.Type, "", 0)
			prRank := mediafiles.BookStepAllowedRank(step, rules)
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
		if hasAnyAllowed {
			if r, _ := bestRank(chosen); r < 0 {
				return BookForm{}, nil, fmt.Sprintf("%s is not allowed by the Pick rules", strings.ToUpper(chosen.Type))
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
