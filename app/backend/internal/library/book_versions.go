package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// ErrWrongBookRules says Pick rules do not match the book copy's form
// (ebook rules for an ebook, audiobook rules for an audiobook).
var ErrWrongBookRules = errors.New("choose ebook Pick rules for an ebook, and audiobook Pick rules for an audiobook")

// PickRulesForBook checks that Pick rules exist and judge the given book form.
func PickRulesForBook(tx *sql.Tx, id int64, format string) error {
	var pr mediafiles.PickRules
	if err := database.Get(context.Background(), tx, "pick_rules", id, &pr); err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return ErrNoPickRules
		}
		return err
	}
	if !mediafiles.BookRulesFit(pr.Body, format) {
		return ErrWrongBookRules
	}
	return nil
}

// addBookVersionTx adds one form of a book: its ebook, its audiobook, or one
// more narration, with its Slot. The first one is the main Version. FolderName
// is the folder to use; without it the Version goes into the main one's, with
// the label added when both are in one Library folder.
func addBookVersionTx(ctx context.Context, tx *sql.Tx, t mediafiles.Title, in VersionInput, now time.Time, by domain.Actor) (mediafiles.Version, error) {
	var v mediafiles.Version
	if in.PickRulesID != 0 {
		if err := PickRulesForBook(tx, in.PickRulesID, in.BookFormat); err != nil {
			return v, err
		}
	}
	if in.Edition != "" || len(in.AudioLanguages) > 0 || in.FourK || in.NewEpisodes != "" {
		return v, fmt.Errorf("%w: a book's copy is chosen by its edition", ErrCopyChoice)
	}
	have, err := database.Select[mediafiles.Version](ctx, tx, "versions", "title_id = ? ORDER BY is_main DESC, id", t.ID)
	if err != nil {
		return v, err
	}
	var editionID *int64
	if in.BookEditionID != 0 {
		editionID = &in.BookEditionID
	}
	for _, o := range have {
		if o.BookFormat == in.BookFormat && sameEdition(o.BookEditionID, editionID) {
			return v, ErrBookFormTwice
		}
	}
	if in.Label, err = bookLabel(in, have); err != nil {
		return v, err
	}
	folder, folderID := in.FolderName, in.LibraryFolderID
	if len(have) > 0 {
		if folderID == 0 {
			folderID = have[0].LibraryFolderID
		}
		if folder == "" {
			folder = have[0].FolderName
			for _, o := range have {
				if o.LibraryFolderID == folderID {
					folder = have[0].FolderName + " [" + in.Label + "]"
				}
			}
		}
	}
	if in.inPlace {
		folder = in.FolderName
	} else if !(NewVersionFolderOK(folder) || (in.ExistingFolder || len(have) > 0 && in.FolderName == "") && ExistingVersionFolderOK(folder)) {
		return v, ErrVersionFolder
	}
	if taken, err := mediafiles.FolderTaken(ctx, tx, folderID, folder); err != nil {
		return v, err
	} else if taken && !in.inPlace {
		return v, ErrVersionFolder
	}
	downloaderID, err := checkedVersionDownloader(tx, in.DownloaderID)
	if err != nil {
		return v, err
	}
	category, err := versionCategory(in.Category)
	if err != nil {
		return v, err
	}
	rules := in.PickRulesID
	if rules == 0 {
		rules, err = mediafiles.DefaultBookRulesID(ctx, tx, in.BookFormat)
		if err != nil {
			return v, fmt.Errorf("pick rules: %w", err)
		}
	}
	keep := t.KeepUpToDate
	if in.KeepUpToDate != nil {
		keep = *in.KeepUpToDate
	}
	if mediafiles.FolderLookOnly(ctx, tx, folderID) {
		keep = false // look-only: never searched
	}
	v = mediafiles.Version{TitleID: t.ID, Label: in.Label, PickRulesID: rules, LibraryFolderID: folderID, FolderName: folder, KeepUpToDate: keep,
		IsMain: len(have) == 0, AudioLanguages: []string{}, DownloaderID: downloaderID, Category: category}
	if _, err := database.Insert(tx, "versions", &v, by); err != nil {
		return v, err
	}
	if err := mediafiles.SetVersionBookTx(ctx, tx, v.ID, in.BookFormat, editionID, now, by); err != nil {
		return v, err
	}
	v.BookFormat, v.BookEditionID = in.BookFormat, editionID
	items, err := database.Select[mediafiles.Item](ctx, tx, "items", "title_id = ? AND kind = 'book'", t.ID)
	if err != nil {
		return v, err
	}
	editions, err := mediafiles.BookEditions(ctx, tx, t.ID)
	if err != nil {
		return v, err
	}
	for _, it := range items {
		open, reason := BookGate(t, mediafiles.BookOutAt(v, editions, it.AirDate), now)
		sl := &mediafiles.Slot{ItemID: it.ID, VersionID: v.ID, State: mediafiles.SlotNotOutYet, LastReason: &reason}
		if open {
			sl.State = mediafiles.SlotWanted
		}
		if _, err := database.Insert(tx, "slots", sl, by); err != nil {
			return v, err
		}
	}
	return v, nil
}

// EditVersion is the package's EditVersion, with the Events of a book's form
// that may be searched for, or no longer, since another edition was picked.
func (s *Service) EditVersion(ctx context.Context, titleID, versionID int64, c VersionChange, by domain.Actor) (mediafiles.Version, error) {
	v, t, moves, err := editVersion(ctx, s.Store, titleID, versionID, c, s.now(), by)
	if err == nil {
		s.bookGateEvents(ctx, t, moves, by, nil)
	}
	return v, err
}

// pickEditionTx picks another edition for a book's Version, 0 for any, and
// moves the Slots whose release day that changes. Two Versions never want the
// same one. A file that is there stays.
func pickEditionTx(ctx context.Context, tx *sql.Tx, t mediafiles.Title, v *mediafiles.Version, edition int64, now time.Time, by domain.Actor) ([]bookSlotGate, error) {
	var id *int64
	if edition != 0 {
		id = &edition
	}
	have, err := database.Select[mediafiles.Version](ctx, tx, "versions", "title_id = ? AND id != ?", t.ID, v.ID)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(have, func(o mediafiles.Version) bool {
		return o.BookFormat == v.BookFormat && sameEdition(o.BookEditionID, id)
	}) {
		return nil, ErrBookFormTwice
	}
	if err := mediafiles.SetVersionBookTx(ctx, tx, v.ID, v.BookFormat, id, now, by); err != nil {
		return nil, err
	}
	v.BookEditionID = id
	return bookGatesTx(ctx, tx, t, now, by)
}

func sameEdition(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// bookLabel is the label asked for, else Ebook or Audiobook, with a number
// when the book already has one of that name.
func bookLabel(in VersionInput, have []mediafiles.Version) (string, error) {
	taken := func(label string) bool {
		for _, v := range have {
			if strings.EqualFold(v.Label, label) {
				return true
			}
		}
		return false
	}
	if in.Label != "" {
		label, err := CleanLabel(in.Label)
		if err == nil && taken(label) {
			err = ErrVersionLabel
		}
		return label, err
	}
	name := "Ebook"
	if in.BookFormat == mediafiles.BookAudiobook {
		name = "Audiobook"
	}
	label := name
	for n := 2; taken(label); n++ {
		label = name + " " + strconv.Itoa(n)
	}
	return label, nil
}

func validBookGate(g string) bool { return g == GateAnnounced || g == GateReleased }

// BookGate says whether one form of a book that comes out at out may be
// searched for at now, and why in one phrase. The Title's Release gate and
// delay count for each form by its own day. A form nobody has a day for is
// open: it would stay closed for good.
func BookGate(t mediafiles.Title, out *time.Time, now time.Time) (open bool, reason string) {
	switch {
	case t.ReleaseGate == GateAnnounced:
		return true, "release gate: any time"
	case out == nil:
		return true, "release gate: no release date known, so searching may start"
	}
	at := out.AddDate(0, 0, t.GateDelayDays)
	return !now.Before(at), "release gate: searching from " + at.Format("2006-01-02") + " (release date)"
}

// bookSlotGate is one form of a book at its gate: a Slot that waits for the
// release day or is wanted, and whether it is open now.
type bookSlotGate struct {
	slot     mediafiles.Slot
	label    string
	format   string
	folderID int64
	keep     bool
	open     bool
	reason   string
}

// crosses says the Slot has to move to the other side of its gate.
func (g bookSlotGate) crosses() bool { return g.open == (g.slot.State == mediafiles.SlotNotOutYet) }

// bookGates works out the gate of each of a book's Slots, by its own Version.
func bookGates(ctx context.Context, q database.Lister, t mediafiles.Title, now time.Time) ([]bookSlotGate, error) {
	versions, err := database.Select[mediafiles.Version](ctx, q, "versions", "title_id = ? ORDER BY is_main DESC, id", t.ID)
	if err != nil {
		return nil, err
	}
	editions, err := mediafiles.BookEditions(ctx, q, t.ID)
	if err != nil {
		return nil, err
	}
	items, err := database.Select[mediafiles.Item](ctx, q, "items", "title_id = ? AND kind = 'book'", t.ID)
	if err != nil {
		return nil, err
	}
	var out []bookSlotGate
	for _, it := range items {
		slots, err := database.Select[mediafiles.Slot](ctx, q, "slots", "item_id = ? AND +state IN ('not_out_yet', 'wanted') ORDER BY id", it.ID)
		if err != nil {
			return nil, err
		}
		for _, v := range versions {
			open, reason := BookGate(t, mediafiles.BookOutAt(v, editions, it.AirDate), now)
			for _, sl := range slots {
				if sl.VersionID == v.ID {
					out = append(out, bookSlotGate{sl, v.Label, v.BookFormat, v.LibraryFolderID, v.KeepUpToDate, open, reason})
				}
			}
		}
	}
	return out, nil
}

// bookGatesTx moves each of a book's Slots across its own Version's gate:
// not_out_yet to wanted once that form is out, and wanted back when its day
// moved later. It returns the ones that moved.
func bookGatesTx(ctx context.Context, tx *sql.Tx, t mediafiles.Title, now time.Time, by domain.Actor) ([]bookSlotGate, error) {
	gates, err := bookGates(ctx, tx, t, now)
	if err != nil {
		return nil, err
	}
	var moved []bookSlotGate
	for _, g := range gates {
		switch {
		case g.crosses():
			to := mediafiles.SlotNotOutYet
			if g.open {
				to = mediafiles.SlotWanted
			}
			if err := mediafiles.MoveSlotTx(tx, g.slot.ID, to, g.reason, by); err != nil {
				return nil, err
			}
			moved = append(moved, g)
		case !g.open && (g.slot.LastReason == nil || *g.slot.LastReason != g.reason):
			if err := mediafiles.SetSlotReasonTx(tx, g.slot.ID, g.reason, by); err != nil {
				return nil, err
			}
		}
	}
	return moved, nil
}

// splitMoves are the ids of the Slots that opened and that closed.
func splitMoves(moves []bookSlotGate) (opened, closed []int64) {
	for _, m := range moves {
		if m.open {
			opened = append(opened, m.slot.ID)
		} else {
			closed = append(closed, m.slot.ID)
		}
	}
	return opened, closed
}

// bookGateEvents records each form of a book that crossed its gate, starts a
// search for each opened form that is kept up to date, and notifies followers
// once per opened form.
func (s *Service) bookGateEvents(ctx context.Context, t mediafiles.Title, moves []bookSlotGate, by domain.Actor, jobID *int64) {
	for _, m := range moves {
		slot, kind, state, says := m.slot.ID, domain.EventGateOpened, mediafiles.SlotWanted, " is out: searching may start"
		if !m.open {
			kind, state, says = domain.EventGateClosed, mediafiles.SlotNotOutYet, " is not out yet: its release date moved"
		}
		s.Emit(ctx, &domain.Event{Actor: by, Kind: kind, TitleID: &t.ID, SlotID: &slot, JobID: jobID,
			Summary: t.Name + " (" + m.label + ")" + says, Data: map[string]any{"reason": m.reason}, GroupKey: GroupKey(t.ID)})
		s.Publish("slot", map[string]any{"id": slot, "state": state})
		if m.open {
			if s.Queue != nil && t.KeepUpToDate && m.keep && !mediafiles.FolderLookOnly(ctx, s.Store.Read(), m.folderID) {
				_, _, _ = s.Queue.Enqueue(ctx, KindSearchSlot, &domain.Subject{Type: "slot", ID: slot}, nil, fmt.Sprintf("search_slot:%d", slot), by)
			}
			if s.OnBookGateOpened != nil && m.format != "" {
				s.OnBookGateOpened(ctx, t.ID, m.format)
			}
		}
	}
}

// BookGatesPass opens the gates of books once (the supervisor runs it every
// minute). It is a loop of its own, so it goes on while Movies are off.
func (s *Service) BookGatesPass(ctx context.Context) error {
	_, err := s.openBookGates(ctx)
	return err
}

// openBookGates moves a book's Slots whose form is now out from not_out_yet
// to wanted. It reads first and writes only when a Slot crosses, and does
// nothing while the books switch is off.
func (s *Service) openBookGates(ctx context.Context) (int, error) {
	if !startup.FeatureOn(startup.Books) {
		return 0, nil
	}
	ids, err := mediafiles.BooksWithClosedSlots(ctx, s.Store.Read())
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		var t mediafiles.Title
		if err := database.Get(ctx, s.Store.Read(), "titles", id, &t); err != nil {
			return n, err
		}
		gates, err := bookGates(ctx, s.Store.Read(), t, s.now())
		if err != nil {
			return n, err
		}
		if !slices.ContainsFunc(gates, bookSlotGate.crosses) {
			continue
		}
		var moves []bookSlotGate
		err = s.Store.Write(ctx, func(tx *sql.Tx) error {
			if err := database.Get(ctx, tx, "titles", id, &t); err != nil {
				return err
			}
			var err error
			moves, err = bookGatesTx(ctx, tx, t, s.now(), domain.System)
			return err
		})
		if err != nil {
			return n, err
		}
		n += len(moves)
		s.bookGateEvents(ctx, t, moves, domain.System, nil)
	}
	return n, nil
}
