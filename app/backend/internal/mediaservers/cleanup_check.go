package mediaservers

import "strings"

// CheckRule refuses a rule that cannot be saved.
func CheckRule(r CleanupRule, watchOn bool) error {
	r.Name = strings.TrimSpace(r.Name)
	switch {
	case r.Name == "" || len([]rune(r.Name)) > 100:
		return ruleError("a rule needs a name of up to 100 characters")
	case r.Kind == "artist":
		return ruleError("music has no watch data yet, so clean-up rules are for movies and shows only")
	case r.Kind == "book":
		if r.GraceDays < 0 || r.GraceDays > 365 {
			return ruleError("the wait is 0 to 365 days")
		}
		if r.State != "preview" && r.State != "on" && r.State != "off" {
			return ruleError("a rule is in preview, on or off")
		}
		return checkBookRule(r)
	case r.Kind != "movie" && r.Kind != "show":
		return ruleError("a rule is for movies or shows")
	case r.GraceDays < 0 || r.GraceDays > 365:
		return ruleError("the wait is 0 to 365 days")
	case r.State != "preview" && r.State != "on" && r.State != "off":
		return ruleError("a rule is in preview, on or off")
	case r.AppliesTo != "" && r.AppliesTo != "titles" && r.AppliesTo != "episodes":
		return ruleError("a rule applies to whole titles or to episodes")
	}
	if r.AppliesTo == "episodes" {
		return checkEpisodeRule(r, watchOn)
	}
	k := r.Conditions
	if k.KeepNewest != nil {
		return ruleError("keep the newest episodes is for a rule that applies to episodes")
	}
	if k.FinishedBy == nil && k.LastWatchedDays == nil && k.AddedUnwatchedDays == nil && len(k.AskedBy) == 0 && k.InCollection == "" {
		return ruleError("a rule needs at least one condition")
	}
	for _, d := range []*int{k.LastWatchedDays, k.AddedUnwatchedDays} {
		if d != nil && (*d < 0 || *d > 3650) {
			return ruleError("days are 0 to 3650")
		}
	}
	if k.FinishedBy != nil && (k.FinishedBy.Days < 0 || k.FinishedBy.Days > 3650) {
		return ruleError("days are 0 to 3650")
	}
	switch {
	case len([]rune(k.InCollection)) > 100:
		return ruleError("a collection name has up to 100 characters")
	case strings.EqualFold(strings.TrimSpace(k.InCollection), leavingLabelText):
		return ruleError("Leaving soon is HolyArrs' own collection; name another one")
	}
	if usesWatch(k) && !watchOn {
		return ruleError("turn on watch history first: watch conditions need it")
	}
	return nil
}

// usesWatch says the conditions read the watch history.
func usesWatch(k CleanupConditions) bool {
	return k.FinishedBy != nil || k.LastWatchedDays != nil || k.AddedUnwatchedDays != nil
}

func readsWatch(r CleanupRule) bool { return r.Kind != "book" && usesWatch(r.Conditions) }
