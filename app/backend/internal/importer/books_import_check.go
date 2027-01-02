package importer

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// bookLengthDiffers is the relative running-time gap past which an audiobook
// clearly does not match a picked edition's known length (matches book_match).
const bookLengthDiffers = 0.03

// bookDoubtReason turns a reader doubt into a plain refusal line. Missing or
// unreadable parts always stop; uncertain order or mixed-content doubts wait
// for a person unless confirmed is true (manual import from Needs a decision).
func bookDoubtReason(d BookDoubt, confirmed bool) string {
	switch d.Kind {
	case BookPartMissing:
		if d.Detail != "" {
			return "audiobook parts are missing (" + d.Detail + ")"
		}
		return "audiobook parts are missing"
	case BookPartRefused:
		if d.Detail != "" {
			return "an audiobook part could not be read (" + d.Detail + ")"
		}
		return "an audiobook part could not be read"
	}
	if confirmed {
		return ""
	}
	switch d.Kind {
	case BookOrderDiffers:
		return "the file names and the tags give the parts two different orders"
	case BookOrderUnsure:
		return "nothing numbers the parts, so their order is a guess"
	case BookSeveral:
		return "the files seem to hold more than one book"
	case BookAlbumsDiffer:
		return "the parts name different books"
	case BookNarratorsDiffer:
		return "the parts name different readers"
	}
	return ""
}

// checkBookContents compares what the downloaded book's tags say with the book
// and (when picked) its edition. Missing or unclear tags do not stop an import;
// a clear mismatch waits on Needs a decision with a plain reason.
func checkBookContents(form BookForm, ver mediafiles.Version, names, authors []string, series []mediafiles.BookInSeries, editions []mediafiles.BookEdition) string {
	var taggedTitles, taggedAuthors, taggedNarrators []string
	for _, h := range form.Hints.Titles {
		if h.From == BookFromTag && h.Value != "" && !slices.Contains(taggedTitles, h.Value) {
			taggedTitles = append(taggedTitles, h.Value)
		}
	}
	for _, h := range form.Hints.Authors {
		if h.From == BookFromTag && h.Value != "" && !slices.Contains(taggedAuthors, h.Value) {
			taggedAuthors = append(taggedAuthors, h.Value)
		}
	}
	for _, h := range form.Hints.Narrators {
		if h.From == BookFromTag && h.Value != "" && !slices.Contains(taggedNarrators, h.Value) {
			taggedNarrators = append(taggedNarrators, h.Value)
		}
	}

	var readers, seriesNames []string
	for _, e := range editions {
		for _, n := range e.Narrators {
			if n != "" && !slices.Contains(readers, n) {
				readers = append(readers, n)
			}
		}
	}
	for _, s := range series {
		if s.Name != "" && !slices.Contains(seriesNames, s.Name) {
			seriesNames = append(seriesNames, s.Name)
		}
	}

	people := slices.Concat(authors, taggedNarrators, readers)
	var wrongTitle string
	if len(taggedTitles) > 0 && len(names) > 0 {
		fits := false
		for _, tt := range taggedTitles {
			if slices.ContainsFunc(names, func(n string) bool { return FitBookTitle(tt, n, people, seriesNames) >= BookPieceFits }) ||
				slices.ContainsFunc(seriesNames, func(s string) bool { return FitBookTitle(tt, s, people, seriesNames) == BookFits }) {
				fits = true
				break
			}
		}
		if !fits {
			wrongTitle = taggedTitles[0]
		}
	}

	// Author tags can hold the reader; ignore known readers before comparing.
	realAuthors := slices.DeleteFunc(slices.Clone(taggedAuthors), func(a string) bool {
		return slices.ContainsFunc(slices.Concat(taggedNarrators, readers), func(n string) bool { return SameBookPerson(a, n) })
	})
	var wrongAuthor string
	if len(authors) > 0 && len(realAuthors) > 0 {
		matched := slices.ContainsFunc(taggedAuthors, func(a string) bool {
			return slices.ContainsFunc(authors, func(want string) bool { return SameBookPerson(want, a) })
		})
		if !matched {
			wrongAuthor = strings.Join(realAuthors, ", ")
		}
	}

	switch {
	case wrongTitle != "" && wrongAuthor != "":
		return fmt.Sprintf("the file tags name another book (%q by %s)", wrongTitle, wrongAuthor)
	case wrongTitle != "":
		return fmt.Sprintf("the file tags name another book (%q)", wrongTitle)
	case wrongAuthor != "":
		return fmt.Sprintf("the file tags name another author (%s)", wrongAuthor)
	}

	// When a specific audiobook edition is picked, check its narrator and length
	// whenever both sides are known.
	if ver.BookFormat == mediafiles.BookAudiobook && ver.BookEditionID != nil {
		for _, ed := range editions {
			if ed.ID != *ver.BookEditionID {
				continue
			}
			if len(ed.Narrators) > 0 && len(taggedNarrators) > 0 {
				matched := slices.ContainsFunc(taggedNarrators, func(got string) bool {
					return slices.ContainsFunc(ed.Narrators, func(want string) bool { return SameBookPerson(got, want) })
				})
				if !matched {
					return fmt.Sprintf("the audiobook tags name %s, not the picked reader %s", strings.Join(taggedNarrators, ", "), strings.Join(ed.Narrators, ", "))
				}
			}
			if ed.LengthMS != nil && *ed.LengthMS > 0 && form.LengthMS > 0 {
				wantMS := *ed.LengthMS
				if math.Abs(float64(form.LengthMS-wantMS))/float64(wantMS) > bookLengthDiffers {
					return fmt.Sprintf("the audiobook length (%s) does not match the picked edition (%s)", bookDurationText(form.LengthMS), bookDurationText(wantMS))
				}
			}
			break
		}
	}
	return ""
}

func bookDurationText(ms int) string {
	mins := (ms + 30_000) / 60_000
	if mins < 60 {
		return fmt.Sprintf("%dm", max(mins, 1))
	}
	return fmt.Sprintf("%dh %dm", mins/60, mins%60)
}

// ReviewBook returns a display name for a waiting book download that a person
// can confirm on Needs a decision, or "" when the download is gone.
func (im *Importer) ReviewBook(ctx context.Context, downloadID int64) string {
	if !startup.FeatureOn(startup.Books) {
		return ""
	}
	db := im.Store.Read()
	var d domain.Download
	var dr domain.Downloader
	if database.Get(ctx, db, "downloads", downloadID, &d) != nil || database.Get(ctx, db, "downloaders", d.DownloaderID, &dr) != nil {
		return ""
	}
	if d.State != "finished" && d.State != "seeding" {
		return ""
	}
	root, ok := domain.MapPath(d.SavePath, dr.PathMap)
	if !ok {
		return ""
	}
	if _, err := os.Stat(root); err != nil {
		return ""
	}
	return filepath.Base(root)
}

// ImportReviewBook imports a book download waiting on Needs a decision after a
// person has looked at it, bypassing soft part-order and tag-mismatch doubts
// while still enforcing hard file, protection and rollback checks.
func (im *Importer) ImportReviewBook(ctx context.Context, slotID, downloadID int64, replace bool, by domain.Actor) (ByHandResult, error) {
	if !startup.FeatureOn(startup.Books) {
		return ByHandResult{Outcome: "refused", Error: "books are switched off"}, nil
	}
	db := im.Store.Read()
	var d domain.Download
	if err := database.Get(ctx, db, "downloads", downloadID, &d); err != nil {
		return ByHandResult{}, err
	}
	if !slices.Contains(d.SlotIDs, slotID) {
		return ByHandResult{Outcome: "refused", Error: "the download was not grabbed for this book"}, nil
	}
	var sl mediafiles.Slot
	if err := database.Get(ctx, db, "slots", slotID, &sl); err != nil {
		return ByHandResult{}, err
	}
	if sl.State != mediafiles.SlotNeedsADecision {
		return ByHandResult{Outcome: "refused", Error: "this book no longer needs a decision"}, nil
	}
	if sl.FileID != nil && !replace {
		return ByHandResult{Outcome: "refused", Error: "this book copy already has a file; send replace to put this one in its place"}, nil
	}
	var dr domain.Downloader
	if err := database.Get(ctx, db, "downloaders", d.DownloaderID, &dr); err != nil {
		return ByHandResult{}, err
	}
	defer byHandStarts()()
	unlock := im.Store.LockFiles()
	defer unlock()
	imp, err := im.importBookWith(ctx, d, dr, false, true, by)
	if err != nil {
		return ByHandResult{Outcome: "failed", Error: err.Error()}, nil
	}
	if imp == nil || imp.State != "done" {
		var updated mediafiles.Slot
		reason := "could not import this book"
		if database.Get(ctx, im.Store.Read(), "slots", slotID, &updated) == nil && updated.LastReason != nil && *updated.LastReason != "" {
			reason = *updated.LastReason
		}
		return ByHandResult{Outcome: "refused", Error: reason}, nil
	}
	return ByHandResult{Outcome: "placed"}, nil
}
