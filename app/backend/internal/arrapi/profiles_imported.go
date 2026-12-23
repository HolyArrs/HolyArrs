package arrapi

import (
	"context"
	"slices"
	"sort"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Pick rules an import made from an old app's profile belong to that app's
// side: the other side does not list them, and this side may change or
// remove them, as the old app's own profile could be. An app that wants
// scores on a profile the user imported then needs no rename.

// importedApp is the old app ("sonarr" or "radarr") whose profile these
// Pick rules were imported from, or "" for rules made any other way.
func importedApp(p mediafiles.PickRules) string {
	if s := p.Body.Synced; s != nil && s.From == "import" {
		return s.App
	}
	return ""
}

// keepImported lays a sent profile over the Pick rules an import made, so
// an update changes only what a profile carries: its qualities, cutoff,
// score settings, language (Radarr) and the scores of formats sent to this
// side. Everything the import or the owner set on the rules stays: Never,
// Must have and Keep traits, blocked groups, size limits, protocol, proper
// policy, devices, tags, the imported traits and the link to the import
// that a later import updates by.
func (h *handler) keepImported(ctx context.Context, old mediafiles.PickRules, sent mediafiles.PickRulesBody, in wireProfile) (mediafiles.PickRulesBody, error) {
	formats, err := listFormatRows(ctx, h.Store.Read(), h.side)
	if err != nil {
		return sent, err
	}
	// Only a sent format's trait takes its points from the profile; any
	// other trait was not sent here, so a profile that leaves it out says
	// nothing about it.
	sentKeys := map[string]bool{}
	for _, f := range formats {
		if f.TraitID != 0 {
			sentKeys[mediafiles.OwnTraitKey(f.TraitID)] = true
		}
	}
	out := old.Body
	out.Steps, out.GoodEnoughAt, out.GoodEnoughPoints = sent.Steps, sent.GoodEnoughAt, sent.GoodEnoughPoints
	out.MinPoints, out.UpgradeMinPoints, out.EqualSteps = sent.MinPoints, sent.UpgradeMinPoints, sent.EqualSteps
	// Sonarr profiles carry no language, and a Radarr one may leave it out.
	if h.side == "radarr" && in.Language != nil {
		out.Language = sent.Language
	}
	// A step the profile now allows is not also refused as a trait.
	out.Never = slices.DeleteFunc(slices.Clone(out.Never), func(t string) bool {
		return (t == "cam" || t == "telesync") && slices.ContainsFunc(out.Steps, func(s mediafiles.Step) bool { return s.Allowed && s.Quality == t })
	})
	kept := make([]mediafiles.TraitPoints, 0, len(old.Body.Traits)+len(sent.Traits))
	for _, tp := range old.Body.Traits {
		if !sentKeys[tp.Trait] {
			kept = append(kept, tp)
		}
	}
	scored := slices.Clone(sent.Traits)
	if room := max(0, mediafiles.MaxTraits-len(kept)); len(scored) > room {
		sort.SliceStable(scored, func(i, j int) bool { return abs(scored[i].Points) > abs(scored[j].Points) })
		scored = scored[:room]
	}
	out.Traits = append(kept, scored...)
	return out, nil
}
