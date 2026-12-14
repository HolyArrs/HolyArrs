package sources

import (
	"regexp"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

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

// parseItem reads a result's name. A language the name shows wins over the
// Source's tag, which nothing checks; the tag fills in when the name shows
// none or promises more audio than it names. Languages the Source read from
// the file's own report always win. lib is the shows the name may be of: a
// season named in it ("Show Rising 1-6") is read as that season.
func parseItem(it Item, h releasename.Hints, lib ...mediafiles.TitleRef) releasename.Result {
	p := mediafiles.ParseForLibrary(it.Title, h, lib)
	if len(it.Languages) == 0 {
		return p
	}
	p.SourceLanguages, p.AudioListed = slices.Clone(it.Languages), it.AudioListed
	named := p.Languages
	if len(h.NoLanguage) > 0 {
		h.NoLanguage = nil
		named = mediafiles.ParseForLibrary(it.Title, h, lib).Languages
	}
	if len(named) > 0 && !p.MoreAudio() && !it.AudioListed {
		return p
	}
	p.Languages = slices.Clone(it.Languages)
	// Two or more listed languages say what this MULTi holds.
	if len(it.Languages) > 1 && p.Has("multi") && !p.Has("multi_known") {
		p.Flags = append(slices.Clone(p.Flags), "multi_known")
		slices.Sort(p.Flags)
	}
	return p
}

// readStored takes back the languages the Source sent for a stored Release.
func (it *Item) readStored(parsed map[string]any) {
	raw, _ := parsed["source_languages"].([]any)
	for _, v := range raw {
		if s, ok := v.(string); ok && s != "" {
			it.Languages = append(it.Languages, s)
		}
	}
	it.AudioListed = parsed["audio_listed"] == true
}
