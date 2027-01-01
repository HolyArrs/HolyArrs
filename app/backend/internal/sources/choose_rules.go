package sources

import (
	"context"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// dangerousRels holds the info hashes and names of Releases that were once downloaded as a program.
type dangerousRels struct{ hashes, names map[string]bool }

// has reports whether a listing is a known program. The hash decides when there is one, since a name can be reused.
func (d dangerousRels) has(hash, name string) bool {
	if hash != "" {
		return d.hashes[strings.ToLower(hash)]
	}
	return name != "" && d.names[name]
}

// dangerousRel reports whether the Release is known to be a program, by its hash or name or by a failed download of it.
func (s *Searcher) dangerousRel(ctx context.Context, rel domain.Release) bool {
	h := ""
	if rel.InfoHash != nil {
		h = *rel.InfoHash
	}
	if d := s.dangerousSeen(ctx); d.has(listingHash(h, rel.LinkRef), rel.Name) {
		return true
	}
	return dangerousDownloadOf(ctx, s.Store.Read(), rel.ID)
}

// dangerousSeen collects every hash and name whose download failed for dangerous files.
func (s *Searcher) dangerousSeen(ctx context.Context) dangerousRels {
	d := dangerousRels{hashes: map[string]bool{}, names: map[string]bool{}}
	pairs, err := dangerousDownloads(ctx, s.Store.Read())
	if err != nil {
		return d
	}
	for _, p := range pairs {
		if releasename.ValidInfoHash(p.hash) {
			d.hashes[p.hash] = true
		}
		if p.name != "" {
			d.names[p.name] = true
		}
	}
	return d
}

// ChooseOverRules is Choose with force for Pick rules only: it sends a Release
// that failed the Pick rules (recording that the rules were skipped and who
// picked it), while still returning NeedsForceError for a turned-down Release,
// a dangerous Release, or a Source over its pick limit.
func (s *Searcher) ChooseOverRules(ctx context.Context, releaseID, slotID int64, by domain.Actor) (Choice, error) {
	return s.choose(ctx, releaseID, slotID, true, true, by)
}

// guardBlock returns a NeedsForceError when a guard that ChooseOverRules must
// not skip blocks the pick. With slotID == 0 it checks the whole Release and
// its Source's pick limit; with slotID > 0 it checks a per-Slot turn-down.
func (s *Searcher) guardBlock(ctx context.Context, rel domain.Release, slotID int64) error {
	if slotID > 0 {
		if TurnedDownFor(rel, slotID) {
			why := "it was turned down for this episode"
			if d, _ := rel.Verdict["turned_down_reason"].(string); d != "" {
				why += ": " + d
			}
			return &NeedsForceError{Reasons: []string{why}}
		}
		return nil
	}
	if s.dangerousRel(ctx, rel) || rel.Verdict["dangerous_files"] == true {
		return &NeedsForceError{Reasons: []string{dangerousWhy}}
	}
	if rel.State == "turned_down" {
		why := "it was turned down"
		if d, _ := rel.Verdict["turned_down_reason"].(string); d != "" {
			why += ": " + d
		}
		return &NeedsForceError{Reasons: []string{why}}
	}
	if why := s.handLimit(ctx, rel); why != "" {
		return &NeedsForceError{Reasons: []string{why}}
	}
	return nil
}
