package mediaservers

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// StopVersionFunc deletes one Version of a title (keeping other Versions and
// the title intact, moving only that Version's files to the holding folder).
type StopVersionFunc func(ctx context.Context, titleID, versionID int64, c library.RemoveChoice, apply bool, by domain.Actor) (library.RemovePlan, error)

// LeavingBookCopy is one ebook or audiobook copy on the Leaving soon list.
type LeavingBookCopy struct {
	TitleID    int64    `json:"title_id"`
	VersionID  int64    `json:"version_id"`
	Name       string   `json:"name"`
	Year       int      `json:"year,omitempty"`
	BookFormat string   `json:"book_format"`
	Parts      int      `json:"parts,omitempty"`
	Bytes      int64    `json:"bytes"`
	Why        []string `json:"why"`
	LeavesAt   string   `json:"leaves_at"`
}

func isBookCopyRule(r CleanupRule) bool {
	return r.Kind == "book" && (r.AppliesTo == "ebooks" || r.AppliesTo == "audiobooks")
}

func targetBookFormat(applies string) string {
	switch applies {
	case "ebooks":
		return mediafiles.BookEbook
	case "audiobooks":
		return mediafiles.BookAudiobook
	}
	return ""
}

// checkBookRule validates a clean-up rule targeting books, ebooks or audiobooks.
func checkBookRule(r CleanupRule) error {
	if !startup.FeatureOn(startup.Books) {
		return ruleError("a rule is for movies or shows")
	}
	k := r.Conditions
	switch {
	case r.AppliesTo != "" && r.AppliesTo != "titles" && r.AppliesTo != "ebooks" && r.AppliesTo != "audiobooks":
		return ruleError("a book rule applies to whole books, ebooks or audiobooks")
	case k.KeepNewest != nil:
		return ruleError("keep the newest episodes is for a rule that applies to episodes")
	case k.FinishedBy != nil || k.LastWatchedDays != nil || k.InCollection != "":
		return ruleError("book clean-up rules take added without being opened and asked by conditions only")
	case r.PlexLabel:
		return ruleError("Leaving soon on media servers is for movies and shows")
	case r.NeverAdd && isBookCopyRule(r):
		return ruleError("never add again is for a rule that applies to whole books")
	case k.AddedUnwatchedDays == nil && len(k.AskedBy) == 0:
		return ruleError("a rule needs at least one condition")
	case k.AddedUnwatchedDays != nil && (*k.AddedUnwatchedDays < 0 || *k.AddedUnwatchedDays > 3650):
		return ruleError("days are 0 to 3650")
	}
	return nil
}

func (s *cleanupSnap) bookCopyCount(r CleanupRule) int {
	want := targetBookFormat(r.AppliesTo)
	n := 0
	for _, cp := range s.bookCopies {
		if cp.BookFormat == want && (r.LibraryFolderID == nil || cp.FolderID == *r.LibraryFolderID) {
			n++
		}
	}
	return n
}

func evaluateBookCopies(r CleanupRule, s *cleanupSnap, now time.Time) []CleanupMatch {
	out := []CleanupMatch{}
	want := targetBookFormat(r.AppliesTo)
	k := r.Conditions
	for _, cp := range s.bookCopies {
		if cp.BookFormat != want {
			continue
		}
		if r.LibraryFolderID != nil && cp.FolderID != *r.LibraryFolderID {
			continue
		}
		var why []string
		if k.AddedUnwatchedDays != nil {
			if cp.AddedAt.IsZero() || cp.AddedAt.After(now.AddDate(0, 0, -*k.AddedUnwatchedDays)) {
				continue
			}
			why = append(why, "added_unwatched")
		}
		if len(k.AskedBy) > 0 {
			if !slices.ContainsFunc(s.askers[cp.TitleID], func(u int64) bool { return slices.Contains(k.AskedBy, u) }) {
				continue
			}
			why = append(why, "asked_by")
		}
		if len(why) == 0 {
			continue
		}
		skip := ""
		switch {
		case cp.Keep || cp.TakenBack:
			skip = "keep"
		case cp.Protected:
			skip = "protected"
		case cp.LookOnly || cp.Kept:
			skip = "file_kept"
		case s.handsOff:
			skip = "hands_off"
		case s.downloading[cp.TitleID]:
			skip = "downloading"
		case s.openAsk[cp.TitleID]:
			skip = "asked_not_available"
		case cp.AddedAt.IsZero() || cp.AddedAt.After(now.Add(-24*time.Hour)):
			skip = "added_today"
		}
		out = append(out, CleanupMatch{
			TitleID:    cp.TitleID,
			Kind:       "book",
			Name:       cp.Name,
			Year:       cp.Year,
			VersionID:  cp.VersionID,
			BookFormat: cp.BookFormat,
			Parts:      cp.Parts,
			Bytes:      cp.Bytes,
			Why:        why,
			Skip:       skip,
			added:      cp.AddedAt,
		})
	}
	return out
}

func (c *Cleanup) planBookCopies(ctx context.Context, matches []CleanupMatch) {
	if c.StopVersion == nil {
		return
	}
	for i := range matches {
		if i >= cleanupPreviewMax {
			return
		}
		m := &matches[i]
		p, err := c.StopVersion(ctx, m.TitleID, m.VersionID, library.RemoveChoice{DeleteFiles: true}, false, domain.System)
		if err == nil {
			m.Plan = &p
		}
	}
}

func (c *Cleanup) runBookCopies(ctx context.Context, by domain.Actor, rules []CleanupRule, marks map[int64]versionMark, snap *cleanupSnap, now time.Time, res *CleanupRunResult) error {
	if !startup.FeatureOn(startup.Books) {
		return nil
	}
	byID := map[int64]CleanupRule{}
	want := map[int64]CleanupMatch{}
	ruleOf := map[int64]int64{}
	for _, r := range rules {
		byID[r.ID] = r
		if r.State != "on" || !isBookCopyRule(r) {
			continue
		}
		var picked []CleanupMatch
		for _, m := range evaluateBookCopies(r, snap, now) {
			if _, listed := marks[m.VersionID]; m.Skip == "" || listed && m.Skip == "added_today" {
				picked = append(picked, m)
			}
		}
		if n := snap.bookCopyCount(r); tooWide(len(picked), n) {
			res.Stopped = append(res.Stopped, r.Name)
			c.event(ctx, by, domain.EventCleanupStopped, fmt.Sprintf("Clean-up rule %s picked %d of %d copies and was held back", r.Name, len(picked), n),
				map[string]any{"rule_id": r.ID, "picked": len(picked), "copies": n})
			continue
		}
		for _, m := range picked {
			if _, ok := want[m.VersionID]; !ok {
				want[m.VersionID], ruleOf[m.VersionID] = m, r.ID
			}
		}
	}
	var newNames []string
	err := c.Store.Write(ctx, func(tx *sql.Tx) error {
		for vid := range marks {
			if _, ok := want[vid]; !ok {
				if err := dropVersionMark(tx, vid); err != nil {
					return err
				}
				delete(marks, vid)
				res.Unmarked++
			}
		}
		for vid, m := range want {
			r := byID[ruleOf[vid]]
			old, had := marks[vid]
			mk := versionMark{VersionID: vid, TitleID: m.TitleID, RuleID: r.ID, Why: m.Why, Bytes: m.Bytes, MarkedAt: now, LeavesAt: now.AddDate(0, 0, r.GraceDays)}
			if had {
				if m.Skip != "" || m.added.After(old.MarkedAt) {
					old.MarkedAt, r.GraceDays = now, max(r.GraceDays, 1)
				}
				mk.MarkedAt, mk.LeavesAt = old.MarkedAt, stillLeaves(old.MarkedAt, old.LeavesAt, r.GraceDays)
			} else {
				res.Marked++
				newNames = append(newNames, fmt.Sprintf("%s (%s)", m.Name, m.BookFormat))
			}
			if err := putVersionMark(tx, mk); err != nil {
				return err
			}
			marks[vid] = mk
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(newNames) > 0 {
		sort.Strings(newNames)
		c.event(ctx, by, domain.EventCleanupMarked, fmt.Sprintf("%d book copies are leaving soon", len(newNames)), map[string]any{"titles": newNames})
	}
	c.removeDueBookCopies(ctx, by, marks, snap, now, res)
	return nil
}

func (c *Cleanup) removeDueBookCopies(ctx context.Context, by domain.Actor, marks map[int64]versionMark, snap *cleanupSnap, now time.Time, res *CleanupRunResult) {
	if c.StopVersion == nil {
		return
	}
	folderOf := map[int64][]int64{}
	for _, cp := range snap.bookCopies {
		folderOf[cp.VersionID] = []int64{cp.FolderID}
	}
	okFolder := c.foldersThere(ctx)
	var due []versionMark
	for _, m := range marks {
		if !m.LeavesAt.After(now) {
			due = append(due, m)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if !due[i].LeavesAt.Equal(due[j].LeavesAt) {
			return due[i].LeavesAt.Before(due[j].LeavesAt)
		}
		return due[i].VersionID < due[j].VersionID
	})
	var bytes int64
	for _, m := range due {
		if res.Removed+res.RemovedBookCopies >= cleanupMaxTitles || bytes+m.Bytes > cleanupMaxBytes {
			return
		}
		if ctx.Err() != nil {
			return
		}
		if !okFolder(folderOf[m.VersionID]) {
			continue
		}
		choice := library.RemoveChoice{DeleteFiles: true, InSight: true}
		p, err := c.StopVersion(ctx, m.TitleID, m.VersionID, choice, false, by)
		if err != nil {
			log.Printf("clean-up rules: preview book copy %d (title %d): %v", m.VersionID, m.TitleID, err)
			continue
		}
		if p.Skipped || len(p.Waits) > 0 || len(p.Held) == 0 {
			continue
		}
		if _, err := c.StopVersion(ctx, m.TitleID, m.VersionID, choice, true, by); err != nil {
			log.Printf("clean-up rules: book copy %d (title %d): %v", m.VersionID, m.TitleID, err)
			continue
		}
		bytes += m.Bytes
		res.RemovedBookCopies++
		_ = c.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error { return dropVersionMark(tx, m.VersionID) })
		delete(marks, m.VersionID)
	}
}

func (h *Handlers) leavingBookCopies(r *http.Request, marks map[int64]versionMark, briefs map[int64]mediafiles.CleanupCandidate) ([]LeavingBookCopy, error) {
	if !startup.FeatureOn(startup.Books) || len(marks) == 0 {
		return []LeavingBookCopy{}, nil
	}
	info, err := mediafiles.BookVersionFormats(r.Context(), h.Store.Read(), slices.Collect(maps.Keys(marks)))
	if err != nil {
		return nil, err
	}
	max := accounts.KidMax(r)
	out := []LeavingBookCopy{}
	for vid, m := range marks {
		b, ok := briefs[m.TitleID]
		v, known := info[vid]
		if !ok || !known || !max.Allows(b.Kind, b.Rating) {
			continue
		}
		why := m.Why
		if why == nil {
			why = []string{}
		}
		out = append(out, LeavingBookCopy{
			TitleID:    m.TitleID,
			VersionID:  vid,
			Name:       b.Name,
			Year:       b.Year,
			BookFormat: v.BookFormat,
			Parts:      v.Parts,
			Bytes:      m.Bytes,
			Why:        why,
			LeavesAt:   m.LeavesAt.UTC().Format(time.RFC3339),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LeavesAt != out[j].LeavesAt {
			return out[i].LeavesAt < out[j].LeavesAt
		}
		return out[i].VersionID < out[j].VersionID
	})
	return out, nil
}
