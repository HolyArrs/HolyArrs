package sources

import (
	"regexp"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// sourceLanguagesKey keeps the Source's languages with a stored Release, so
// a held Release judged again still uses them.
const sourceLanguagesKey = "source_languages"

// languageSeparators are the ways Sources write a list in one value; a hyphen
// only separates with spaces around it, so "pt-BR" stays one language.
// bracketed is dropped before a value is split: what it holds is a note on a
// language, often the subtitle languages, never more audio.
var bracketed = regexp.MustCompile(`\([^)]*\)`)

var languageSeparators = strings.NewReplacer(" - ", ",", "/", ",", "|", ",", ";", ",", "+", ",")

// addLanguages adds the languages in one Source value ("French", "fr", "fre",
// or a list such as "English - German") that the reader knows.
func addLanguages(have []string, v string) []string {
	for _, part := range strings.Split(languageSeparators.Replace(bracketed.ReplaceAllString(v, "")), ",") {
		code := mediafiles.LanguageCode(part)
		if code == "" {
			base, _ := mediafiles.NormalizeLanguage(part)
			code = mediafiles.LanguageCode(base)
		}
		if code != "" && !slices.Contains(have, code) {
			have = append(have, code)
		}
	}
	return have
}

// multiSubs is a MULTi about subtitles, which says nothing about the audio.
var multiSubs = regexp.MustCompile(`(?i)multi[ ._-]?subs?\b`)

// parseItem reads a result's name. A language the name shows wins over the
// Source's list, which fills in when the name shows none, or is MULTi, dual or
// original-language audio and so doesn't say every track. lib is the shows the name
// may be of: a season named in it ("Show Rising 1-6") is read as that season.
func parseItem(it Item, h releasename.Hints, lib ...mediafiles.TitleRef) releasename.Result {
	p := mediafiles.ParseForLibrary(it.Title, h, lib)
	if len(it.Languages) == 0 {
		return p
	}
	// Judge falls back to these if the name's language was only a title word.
	p.SourceLanguages = it.Languages
	named := p.Languages
	if len(h.NoLanguage) > 0 {
		h.NoLanguage = nil
		named = mediafiles.ParseForLibrary(it.Title, h, lib).Languages
	}
	open := p.Has("dual") || p.Has("original") || p.Has("multi") && strings.Contains(strings.ToLower(multiSubs.ReplaceAllString(it.Title, "")), "multi")
	if len(named) == 0 || open {
		p.Languages = slices.Clone(it.Languages)
		// Two or more listed languages say what this MULTi holds.
		if len(it.Languages) > 1 && p.Has("multi") && !p.Has("multi_known") {
			p.Flags = append(slices.Clone(p.Flags), "multi_known")
			slices.Sort(p.Flags)
		}
	}
	return p
}

// storedSourceLanguages reads back the Source's languages kept with a Release.
func storedSourceLanguages(parsed map[string]any) []string {
	raw, _ := parsed[sourceLanguagesKey].([]any)
	var out []string
	for _, v := range raw {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}
