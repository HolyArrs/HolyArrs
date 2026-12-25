package migrate

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Release profiles of Sonarr and Radarr (Radarr turned its older
// restrictions into release profiles in version 5; an older Radarr's
// restrictions are not read) hold two word lists: a release must contain
// one of the required words and none of the ignored ones. A word is plain
// text matched anywhere in the name, or a /pattern/ (or one that opens with
// a (?flag) group). They come over as traits on the imported Pick rules:
// the required list one Must have trait, the ignored list one Never trait. A profile tied to tags or to one indexer applies to some
// titles or some searches only, which Pick rules cannot say, so it stays
// listed as not moved.

// wordsPlan is one release profile that comes over.
type wordsPlan struct {
	index   int
	words   []library.ImportedWords
	skipWhy string
	notes   []string
}

// maxWordSpecs keeps one trait inside the number of tests a trait holds.
const maxWordSpecs = mediafiles.SpecMaxTests

// wordSpecs turns a profile's words into name tests. ok is false when a
// word cannot be read or the list is longer than a trait holds (the specs
// are then the whole list), so the list is not brought half done.
func wordSpecs(v any) (specs []mediafiles.OwnSpec, ok bool) {
	for _, e := range list(v) {
		w := strings.TrimSpace(str(e))
		if w == "" {
			continue
		}
		pattern := regexp.QuoteMeta(w)
		if p, isPattern := mediafiles.TermPattern(w); isPattern {
			pattern = p
		} else if p, ok := slashPatternI(w); ok {
			// /pattern/i, the way Sonarr's own release profile page writes a
			// regular expression: the i flag is part of the term, not text.
			pattern = p
		} else if opensGroup(w) {
			// A word that opens with a regular expression group, like the
			// (?i) flag, was written as a pattern even without slashes.
			pattern = w
		}
		if _, err := mediafiles.CompileSpecPattern(pattern); err != nil {
			return nil, false
		}
		specs = append(specs, mediafiles.OwnSpec{Name: clip(w, 60), Kind: "name", Value: pattern})
	}
	return specs, len(specs) <= maxWordSpecs
}

// opensGroup says a word starts like a regular expression group, which the
// old apps match as plain text but this import reads as a pattern.
func opensGroup(w string) bool {
	_, isPattern := mediafiles.TermPattern(w)
	return !isPattern && strings.HasPrefix(w, "(?")
}

// releaseWordPlans says, for each enabled release profile, which lists come
// over and why one does not.
func (b *builder) releaseWordPlans(s *Snapshot) []wordsPlan {
	if b.noFormats || s.Kind != Sonarr && s.Kind != Radarr {
		return nil
	}
	app := string(s.Kind)
	var out []wordsPlan
	for i, rw := range s.ReleaseProfiles {
		wp := wordsPlan{index: i}
		switch {
		case !boolean(rw.Settings["enabled"]):
			wp.skipWhy = "it was turned off there"
		case wordList(rw.Settings["tags"]) != "" || wordList(rw.Settings["excluded_tags"]) != "":
			wp.skipWhy = "it applies to titles with certain tags there, and Pick rules cannot limit words to titles by tag; set a never or must-have trait on the Pick rules of those titles"
		case len(list(rw.Settings["indexer_ids"])) > 0:
			wp.skipWhy = "it applies to one indexer there, and Pick rules test every Release the same way; set a never or must-have trait if it is needed"
		}
		if wp.skipWhy != "" {
			out = append(out, wp)
			continue
		}
		name := rw.Name
		if name == "" {
			name = "release words"
		}
		base := fmt.Sprintf("%s:%s:rw%d", app, instanceLabel(s.Address), rw.ID)
		for _, l := range []struct {
			key   string
			label string
			never bool
		}{{"required", "must contain", false}, {"ignored", "must not contain", true}} {
			specs, ok := wordSpecs(rw.Settings[l.key])
			if len(specs) == 0 && ok {
				continue
			}
			if !ok {
				wp.skipWhy = "a word in its " + l.label + " list could not be read as a pattern"
				if len(specs) > maxWordSpecs {
					wp.skipWhy = fmt.Sprintf("its %s list has more than %d words, more than one trait holds", l.label, maxWordSpecs)
				}
				wp.words, wp.notes = nil, nil
				break
			}
			for _, e := range list(rw.Settings[l.key]) {
				if w := strings.TrimSpace(str(e)); opensGroup(w) {
					wp.notes = append(wp.notes, fmt.Sprintf("%s (%s): %q opens with (? so it is read as a pattern here, and matched as plain text there", clip(name, 40), l.label, clip(w, 40)))
				}
			}
			wp.words = append(wp.words, library.ImportedWords{SourceID: base + ":" + l.key, Name: clip(name, 40) + " (" + l.label + ")", Specs: specs, Never: l.never})
		}
		if wp.skipWhy == "" && len(wp.words) == 0 {
			wp.skipWhy = "it has no words"
		}
		out = append(out, wp)
	}
	return out
}

// slashPatternI reads a term written /pattern/i as the pattern with its
// case flag in front, which is how the Pick rules read a pattern.
func slashPatternI(w string) (string, bool) {
	if len(w) >= 4 && strings.HasPrefix(w, "/") && strings.HasSuffix(w, "/i") {
		return "(?i)" + w[1:len(w)-2], true
	}
	return "", false
}
