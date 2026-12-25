package mediafiles

import (
	"strings"
	"testing"
)

// Sonarr's {Series TitleTheYear}: the article moves behind the name and the
// year follows it, once.
func TestSortTitleYearWord(t *testing.T) {
	for _, c := range []struct {
		pat, title string
		year       int
		want       string
	}{
		{"{Series TitleTheYear} - Season {season:0}", "The Abandons", 2025, "Abandons, The (2025) - Season 1"},
		{"{sort_title_year} - Season {season}", "The Abandons", 2025, "Abandons, The (2025) - Season 1"},
		{"{Series TitleTheYear} - Season {season:0}", "Copper Valley", 2025, "Copper Valley (2025) - Season 1"},
		{"{Series TitleTheYear} - Season {season:0}", "The Office (2005)", 2005, "Office, The (2005) - Season 1"},
		{"{Series TitleTheYear} - Season {season:0}", "The Abandons", 0, "Abandons, The - Season 1"},
		{"{Series TitleTheYear} - Season {season:0}", "The Office (US)", 2005, "Office, The (US) (2005) - Season 1"},
		{"{Series TitleTheYear} - Season {season:0}", "The Office (2005)", 2006, "Office, The (2005) - Season 1"},
		{"{Series TitleTheYear} - Season {season:0}", "The Office (2005)", 0, "Office, The (2005) - Season 1"},
		{"{Series TitleTheYear} - Season {season:0}", "(500) Days", 2009, "(500) Days (2009) - Season 1"},
		{"{Series TitleTheYear} - Season {season:0}", "", 0, "Season 1"},
		{"{Series TitleTheYear} ({Series Year}) - Season {season:0}", "The Abandons", 2025, "Abandons, The (2025) - Season 1"},
		{"{Series CleanTitleTheYear} - Season {season:0}", "The Abandons", 2025, "Abandons, The 2025 - Season 1"},
		{"{Series CleanTitleTheYear} - Season {season:0}", "The Abandons", 0, "Abandons, The - Season 1"},
	} {
		s := NamingDefaults()
		s.SeasonFolders, s.SeasonFolderPattern = true, c.pat
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", c.pat, err)
			continue
		}
		if got := SeasonFolder(s, NameFacts{Title: c.title, Year: c.year}, 1); got != c.want {
			t.Errorf("%s with %s (%d):\n got  %q\n want %q", c.pat, c.title, c.year, got, c.want)
		}
	}
}

// A long name is cut before the season number, and a cut Clean name never
// has the year glued to what is left of it.
func TestSortTitleYearLongTitle(t *testing.T) {
	for _, w := range []string{"{Series TitleTheYear}", "{Series CleanTitleTheYear}"} {
		s := NamingDefaults()
		s.SeasonFolders, s.SeasonFolderPattern = true, w+" - Season {season:0}"
		for n := 150; n < 260; n++ {
			got := SeasonFolder(s, NameFacts{Title: "The " + strings.Repeat("x", n), Year: 2025}, 3)
			if len(got) > MaxComponent || !strings.HasSuffix(got, " - Season 3") {
				t.Fatalf("%s, %d letters: %q", w, n, got)
			}
			if i := strings.Index(got, "2025"); i > 0 && got[i-1] != ' ' && got[i-1] != '(' {
				t.Fatalf("%s, %d letters: the year is glued to the name: %q", w, n, got)
			}
		}
	}
}

// The word names a show on its own, so a show folder pattern may hold only it.
func TestSortTitleYearShowFolder(t *testing.T) {
	s := NamingDefaults()
	s.ShowFolderPattern = "{Series TitleTheYear}"
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := ShowFolder(s, NameFacts{Title: "The Abandons", Year: 2025}); got != "Abandons, The (2025)" {
		t.Fatalf("got %q", got)
	}
}
