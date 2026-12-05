package mediafiles

import "testing"

// The letter folder follows the naming language, so a movie or show named
// in French files under its French first letter (#1483).
func TestNamingLanguageLetterFolder(t *testing.T) {
	old := TitleNamer
	t.Cleanup(func() { TitleNamer = old })
	TitleNamer = func(kind, tmdbID, lang string) string {
		if lang == "fr" && tmdbID == "1" {
			return map[string]string{"movie": "Homme à la hotte", "show": "Bureau des légendes"}[kind]
		}
		return ""
	}
	s := NamingDefaults()
	s.TitleLanguage = "fr"
	s.GroupByLetter, s.ShowGroupByLetter = true, true
	if got := MovieFolder(s, NameFacts{Title: "The Man with the Bag", Year: 2025, TMDB: "1"}); got != "H/Homme à la hotte (2025)" {
		t.Fatalf("movie folder = %q", got)
	}
	if got := ShowFolderIn(s, NameFacts{Title: "The Bureau", Year: 2015, TMDB: "1"}); got != "B/Bureau des légendes (2015)" {
		t.Fatalf("show folder = %q", got)
	}
	s.FolderPattern = "{title_first} - {title} ({year})"
	s.GroupByLetter = false
	if got := Folder(s, NameFacts{Title: "The Man with the Bag", Year: 2025, TMDB: "1"}); got != "H - Homme à la hotte (2025)" {
		t.Fatalf("token folder = %q", got)
	}
}
