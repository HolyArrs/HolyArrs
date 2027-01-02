package sources

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// handleBook searches Sources for one copy (ebook or audiobook) of a book,
// judges every Release with that copy's Pick rules and edition, stores the
// verdicts, and picks/holds the winning Release when choosing automatically.
func (s *Searcher) handleBook(ctx context.Context, r *jobs.Run, c slotCtx) error {
	if !startup.FeatureOn(startup.Books) {
		r.SetResult(map[string]any{"skipped": "books are switched off"})
		return nil
	}
	slotID := c.sl.ID
	by := jobActor(r)
	handSearch, _ := r.Job.Params["by_hand"].(bool)
	skipGate, _ := r.Job.Params["skip_gate"].(bool)
	show := false
	if v, ok := r.Job.Params["choose"].(bool); ok && !v {
		show = true
	}
	if !show && mediafiles.SlotLookOnly(ctx, s.Store.Read(), slotID) {
		r.SetResult(map[string]any{"skipped": mediafiles.ErrLookOnly.Error()})
		return nil
	}
	from := c.sl.State
	if !show {
		switch {
		case from == mediafiles.SlotNotOutYet && (handSearch || skipGate),
			from == mediafiles.SlotWanted, from == mediafiles.SlotBetterWanted,
			from == mediafiles.SlotStalled && handSearch, from == mediafiles.SlotFailed, from == mediafiles.SlotRejected:
			if err := mediafiles.MoveSlot(ctx, s.Store, slotID, mediafiles.SlotSearching, "searching", by); err != nil {
				return err
			}
			s.publish("slot", map[string]any{"id": slotID, "state": mediafiles.SlotSearching})
		case from == mediafiles.SlotNeedsADecision && handSearch:
			if err := mediafiles.MoveSlot(ctx, s.Store, slotID, mediafiles.SlotSearching, "searching again by hand", by); err != nil {
				return err
			}
			s.publish("slot", map[string]any{"id": slotID, "state": mediafiles.SlotSearching})
		case from == mediafiles.SlotSearching, from == mediafiles.SlotHeld && (handSearch || mediafiles.WaitsForLimit(c.sl)):
		default:
			r.SetResult(map[string]any{"skipped": "slot is " + string(from)})
			return nil
		}
		defer func() {
			ctx := context.WithoutCancel(ctx)
			to := s.restSlot(ctx, &c.sl, from, c.hasFile)
			if from == mediafiles.SlotNeedsADecision {
				to = from
			}
			_ = s.endSearch(ctx, slotID, to, "the search stopped before it finished", false, by)
		}()
	}

	now := time.Now().UTC()
	info, err := mediafiles.LoadBookSearchInfo(ctx, s.Store.Read(), c.ti.ID)
	if err != nil {
		return err
	}
	target := bookTargetOf(c, info)
	outSince := mediafiles.BookOutAt(c.ver, info.Editions, c.it.AirDate)
	out := from != mediafiles.SlotNotOutYet && !(handSearch && outSince != nil && outSince.After(now))

	words := searchWords(r)
	q := bookQueryOf(c, target, words)
	q.pass = askFirst
	if show {
		q.pass = askEvery
	} else if !handSearch {
		q.slots = []int64{slotID}
	}

	fs, failures, answered, skipped, note, err := s.askAll(ctx, r, q, handSearch, false, c.ti, c.ver.ID, c.pr.Body.Tags)
	if err != nil {
		return err
	}
	if keptApart(note) {
		if !show && from != mediafiles.SlotHeld {
			_ = s.endSearch(ctx, slotID, s.restSlot(ctx, &c.sl, from, c.hasFile), note, false, by)
		}
		s.touchSearched(ctx, c.it.ID)
		s.keptApartDone(ctx, r, by, c.ti.ID, slotID, handSearch, note)
		return nil
	}
	// When Choose a release asks with no custom words, also query by title alone
	// (still inside this form's book categories) so candidates missing the author
	// or by another author appear and show their refusal reason.
	if show && words == "" && q.Author != "" {
		tq := Query{Book: true, BookFormat: c.ver.BookFormat, Title: c.ti.SearchName(), byName: true, pass: askEvery}
		if more, _, n, _, _, err := s.askAll(ctx, r, tq, handSearch, false, c.ti, c.ver.ID, c.pr.Body.Tags); err == nil {
			fs = append(fs, more...)
			answered = max(answered, n)
		}
	}

	all := dedupe(fs)
	c.listing, c.searched = show, true
	rels, vs, err := s.judgeBook(ctx, c, target, all, out, outSince, handSearch, skipGate)
	if err != nil {
		return err
	}
	winner := -1
	if !show {
		winner = s.pickWinner(ctx, all, vs, now)
	}

	if reason, data, ok, failed := noAnswer(failures, answered, skipped); ok && winner < 0 {
		if !show && from != mediafiles.SlotHeld {
			_ = s.endSearch(ctx, slotID, s.restSlot(ctx, &c.sl, from, c.hasFile), reason, false, by)
		}
		return s.endNoAnswer(ctx, r, by, c.ti.ID, slotID, reason, noted(data, note), skipped, failed, handSearch || show, c.it.ID)
	}

	foundBy := "auto_search"
	if handSearch {
		foundBy = "hand_search"
	}
	jobID := r.Job.ID
	ids, err := s.storeAll(ctx, by, &jobID, foundBy, slotID, all, rels, vs, show)
	if err != nil {
		return err
	}
	_ = s.Store.Write(ctx, func(tx *sql.Tx) error { return mediafiles.TouchItemSearchedTx(tx, c.it.ID, now) })

	refused := 0
	for _, v := range vs {
		if v.Outcome == "refused" {
			refused++
		}
	}
	result := map[string]any{"releases": len(all), "refused": refused, "sources_answered": answered, "version_id": c.ver.ID, "pick_rules_id": c.ver.PickRulesID}
	s.publish("releases", map[string]any{"slot_id": slotID, "count": len(all)})
	switch {
	case show:
		result["shown"] = true
		r.SetResult(result)
	case winner >= 0 && vs[winner].Outcome == "chosen":
		name := all[winner].item.Title
		if err := s.settleChosenMany(guarded(ctx, vs[winner]), []int64{slotID}, ids[winner], name, by); errors.Is(err, ErrBusy) {
			result["skipped"] = err.Error()
			r.SetResult(result)
			return nil
		} else if err != nil {
			return s.holdFull(ctx, err, []int64{slotID}, ids[winner], name, by)
		}
		result["chosen_release_id"] = ids[winner]
		data := map[string]any{"release_id": ids[winner]}
		if !out {
			data["warning"] = "the Release gate was skipped"
		}
		s.addEvent(ctx, by, &jobID, c.ti.ID, slotID, EventReleaseChosen, fmt.Sprintf("Chose %s out of %d Releases", name, len(all)), noted(data, note))
		s.publish("slot", map[string]any{"id": slotID, "state": mediafiles.SlotChosen, "reason": "chose " + name})
		r.SetResult(result)
		if s.OnChosen != nil {
			s.OnChosen(ctx, slotID, ids[winner])
		}
	case winner >= 0 && vs[winner].Outcome == "held":
		name := all[winner].item.Title
		if err := s.settleHeldFor(ctx, []int64{slotID}, ids[winner], name, vs[winner], by); s.heldUnsettled(ctx, r, result, err, by, c.ti.ID, slotID, ids[winner], name, vs[winner].HoldUntil, note) {
			return nil
		} else if err != nil {
			return err
		}
		result["held_release_id"] = ids[winner]
		s.addEvent(ctx, by, &jobID, c.ti.ID, slotID, EventReleaseHeld, "Holding "+name, noted(heldData(ids[winner], vs[winner]), note))
		s.publish("slot", map[string]any{"id": slotID, "state": mediafiles.SlotHeld, "reason": holdingWhy(name, vs[winner])})
		r.SetResult(result)
	default:
		reason := fmt.Sprintf("no Release passed the Pick rules (%d found, %d refused)", len(all), refused)
		blocked := blockedWhy(vs)
		if blocked != "" {
			reason = blocked
		}
		if from != mediafiles.SlotHeld {
			to := s.restSlot(ctx, &c.sl, from, c.hasFile)
			if from == mediafiles.SlotFailed && !c.hasFile && blocked == "" {
				to = mediafiles.SlotNeedsADecision
				reason = "the download failed and no other Release passed the Pick rules (" + strconv.Itoa(len(all)) + " found, " + strconv.Itoa(refused) + " refused)"
				if Setting(ctx, s.Store.Read(), SettingFailedNothingPasses) == "wait" {
					to = mediafiles.SlotWanted
					reason += "; waiting for a new one (setting)"
				}
			}
			if from == mediafiles.SlotNeedsADecision {
				to = mediafiles.SlotNeedsADecision
			}
			if from == mediafiles.SlotNeedsADecision && blocked == "" {
				reason = "searched again and no Release passed the Pick rules (" + strconv.Itoa(len(all)) + " found, " + strconv.Itoa(refused) + " refused)"
			}
			untie := from == mediafiles.SlotFailed && to == mediafiles.SlotNeedsADecision
			if err := s.endSearch(ctx, slotID, to, reason, untie, by); err != nil {
				return err
			}
		}
		s.addEvent(ctx, by, &jobID, c.ti.ID, slotID, EventSearchDone, reason, noted(refusedData(len(all), blocked), note))
		r.SetResult(result)
	}
	return nil
}

func bookTargetOf(c slotCtx, info mediafiles.BookSearchInfo) mediafiles.BookTarget {
	ref := c.ref()
	ref.Kind = "book"
	target := mediafiles.BookTarget{
		Title:   ref,
		Format:  c.ver.BookFormat,
		Authors: info.Authors,
		Series:  info.Series,
	}
	for i := range info.Editions {
		e := info.Editions[i]
		if e.Format != c.ver.BookFormat {
			continue
		}
		target.Editions = append(target.Editions, e)
		if c.ver.BookEditionID != nil && e.ID == *c.ver.BookEditionID {
			cp := e
			target.Picked = &cp
		}
	}
	if target.Picked != nil && target.Picked.LengthMS != nil && *target.Picked.LengthMS > 0 {
		target.LengthMS = *target.Picked.LengthMS
	} else {
		for _, e := range target.Editions {
			if e.Preferred && e.LengthMS != nil && *e.LengthMS > 0 {
				target.LengthMS = *e.LengthMS
				break
			}
		}
		if target.LengthMS == 0 {
			for _, e := range target.Editions {
				if e.LengthMS != nil && *e.LengthMS > 0 {
					target.LengthMS = *e.LengthMS
					break
				}
			}
		}
	}
	return target
}

func bookQueryOf(c slotCtx, target mediafiles.BookTarget, words string) Query {
	q := Query{Book: true, BookFormat: target.Format}
	if words != "" {
		q.Title = words
		q.byName = true
		return q
	}
	q.Title = c.ti.SearchName()
	q.Aliases = c.ti.SearchAliases()
	if len(target.Authors) > 0 {
		q.Author = target.Authors[0]
	}
	// Pass ISBN from the picked edition, or the preferred edition of this form.
	if target.Picked != nil && len(target.Picked.ISBNs) > 0 {
		q.ISBN = target.Picked.ISBNs[0]
	} else {
		for _, e := range target.Editions {
			if e.Preferred && len(e.ISBNs) > 0 {
				q.ISBN = e.ISBNs[0]
				break
			}
		}
		if q.ISBN == "" {
			for _, e := range target.Editions {
				if len(e.ISBNs) > 0 {
					q.ISBN = e.ISBNs[0]
					break
				}
			}
		}
	}
	return q
}

func (s *Searcher) judgeBook(ctx context.Context, c slotCtx, target mediafiles.BookTarget, all []found, out bool, outSince *time.Time, hand, skipGate bool) ([]mediafiles.ReleaseFacts, []mediafiles.Verdict, error) {
	bad := s.dangerousSeen(ctx)
	turned, err := s.turnedDown(ctx, c.sl.ID)
	if err != nil {
		return nil, nil, err
	}
	checks := Checks(ctx, s.Store.Read())
	rels := make([]mediafiles.ReleaseFacts, len(all))
	vs := make([]mediafiles.Verdict, len(all))
	for i, f := range all {
		p := parseItem(f.item, releasename.Hints{
			Size:           f.item.Size,
			Book:           true,
			BookFormat:     target.Format,
			MultiLanguages: f.src.MultiLanguages,
			NoLanguage:     f.src.NoLanguageLanguages,
		})
		rels[i] = mediafiles.ReleaseFacts{
			Name:           f.item.Title,
			Parse:          p,
			Size:           f.item.Size,
			Protocol:       f.item.Protocol,
			Seeders:        f.item.Seeders,
			ClaimedSeeders: f.item.ClaimedSeeders,
			PublishedAt:    f.item.Published,
			InfoHash:       f.item.InfoHash,
			SourcePriority: f.src.Priority,
			Freeleech:      f.item.Freeleech,
			Dangerous:      bad.has(listingHash(f.item.InfoHash, f.item.Link), f.item.Title),
		}
		m, matchReasons := mediafiles.MatchBook(&rels[i], target)
		set := mediafiles.SlotSet{
			Match:         m,
			SlotIDs:       []int64{c.sl.ID},
			Out:           out,
			MinSeeders:    f.src.MinSeeders,
			FreeleechOnly: f.src.Limits.FreeleechOnly,
			TurnedDown:    turned,
			HandSearch:    hand,
			Listing:       c.listing,
			SkipGate:      skipGate,
			Current:       c.cur,
			OutSince:      outSince,
			Checks:        checks,
			MatchReasons:  matchReasons,
		}
		if outSince != nil {
			if out {
				set.GateDetail = fmt.Sprintf("the %s is out (%s)", target.Format, outSince.Format("2006-01-02"))
			} else {
				set.GateDetail = fmt.Sprintf("the %s is not out yet (%s)", target.Format, outSince.Format("2006-01-02"))
			}
		}
		vs[i] = mediafiles.Judge(rels[i], set, c.pr.Body)
	}
	s.refuseOverLimits(ctx, rels, vs, time.Now())
	s.refuseLive(ctx, all, vs)
	s.refuseFake(ctx, c.ti, all, vs)
	s.holdStalled(ctx, rels, vs, hand, time.Now())
	mediafiles.Rank(rels, vs, c.pr.Body)
	return rels, vs, nil
}

// bookSlotIDs filters a book's Slots by optional version_id or slot_id.
func bookSlotIDs(slots []mediafiles.Slot, versionID, slotID *int64) []mediafiles.Slot {
	return slices.DeleteFunc(slices.Clone(slots), func(s mediafiles.Slot) bool {
		if versionID != nil && s.VersionID != *versionID {
			return true
		}
		if slotID != nil && s.ID != *slotID {
			return true
		}
		return false
	})
}

// bookHidden reports whether rel or any of slotIDs belongs to a book while the
// books switch is off.
func (s *Searcher) bookHidden(ctx context.Context, rel domain.Release, slotIDs ...int64) bool {
	if startup.FeatureOn(startup.Books) {
		return false
	}
	if rel.Verdict["book"] == true {
		return true
	}
	db := s.Store.Read()
	for _, id := range slotIDs {
		if id > 0 {
			if k, err := mediafiles.SlotKind(ctx, db, id); err == nil && k == "book" {
				return true
			}
		}
	}
	for _, id := range rel.MatchedSlotIDs {
		if k, err := mediafiles.SlotKind(ctx, db, id); err == nil && k == "book" {
			return true
		}
	}
	return false
}

// preserveHiddenBookSource keeps a Source's stored book kind and book
// categories intact when the Source is edited while the books switch is off.
func preserveHiddenBookSource(src *domain.Source, isNew bool, oldKinds []string, oldCats map[string][]int) {
	if isNew || startup.FeatureOn(startup.Books) {
		return
	}
	if slices.Contains(oldKinds, "book") && !slices.Contains(src.Kinds, "book") {
		src.Kinds = append(slices.Clone(src.Kinds), "book")
	}
	var keep map[string][]int
	for _, k := range []string{"ebook", "audiobook"} {
		if ids, ok := oldCats[k]; ok {
			if _, exists := src.Categories[k]; !exists {
				if keep == nil {
					keep = make(map[string][]int, len(src.Categories)+2)
					for ck, cv := range src.Categories {
						keep[ck] = cv
					}
				}
				keep[k] = slices.Clone(ids)
			}
		}
	}
	if keep != nil {
		src.Categories = keep
	}
}
