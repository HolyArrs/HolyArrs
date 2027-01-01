package mediafiles

import "testing"

// A show that follows another source counts episodes its own way: a
// translated name is used only for the episode that is surely the same one.
func TestNamingLanguageEpisodesOtherSource(t *testing.T) {
	namer, dater := EpisodeNamer, EpisodeDater
	t.Cleanup(func() { EpisodeNamer, EpisodeDater = namer, dater })
	// TMDB counts the two-part fourth episode as one, so its numbers run one behind from there.
	EpisodeNamer = func(string, int, string) map[int]string {
		return map[int]string{4: "Niagara FR", 5: "La Mafia", 6: "L'amant"}
	}
	EpisodeDater = func(tmdbID string, season int, _ string) []DatedName {
		switch {
		case tmdbID == "1" && season == 6:
			return []DatedName{
				{"2009-10-08", "Niagara", "Niagara FR", 0},
				{"2009-10-15", "Mafia", "La Mafia", 0},
				{"2009-10-22", "The Lover", "L'amant", 0},
				{"2009-10-29", "Koi Pond", "", 0},
				{"2009-11-05", "Double Date", "Rendez-vous", 0},
				{"2009-11-05", "Murder", "Meurtre", 0},
				{"", "Undated", "Sans date", 0},
				{"2009-11-12", "Finale", "La fin", 0},
				{"2009-11-12", "Finale", "Le final", 0},
				{"2009-11-19", "Episode 7", "Septieme", 0},
				{"2009-11-19", "Episode 8", "Huitieme", 0},
				{"2009-11-26", "Chapter 3", "Troisieme", 0},
				{"2009-12-03", "The 9-8", "Le neuf-huit", 0},
				{"2009-12-10", "99", "Quatre-vingt-dix-neuf", 0},
				{"2009-12-17", "15", "Quinze", 0},
				{"2010-01-07", "The Delivery (1)", "La naissance (1)", 0},
				{"2010-01-07", "The Delivery (2)", "La naissance (2)", 0},
				{"2010-01-14", "Last Day, Part 1", "Le dernier jour, partie 1", 0},
				{"2010-01-21", "Sicko (1)", "Le malade", 0},
				{"2010-01-28", "St. Patrick's Day", "", 0},
				{"2010-02-04", "Twice", "Deux fois", 0},
				{"2010-02-11", "Twice", "Deux fois encore", 0},
				{"2010-02-18", "Episode 20", "Vingt", 0},
				{"2010-02-25", "7", "Sept", 0},
				{"2010-03-04", "Happy Hour", "Apero, 1re partie", 0},
				{"2010-03-11", "Secretary's Day", "La secretaire, premiere partie", 0},
				{"2010-03-12", "Scott's Tots", "Les petits II", 0},
				{"2010-03-13", "The Banker", "銀行 前編", 0},
				{"2010-03-14", "The Merger", "La fusion", 0},
				{"2010-03-18", "The Trial", "Le proces", 0},
				{"2010-03-19", "The Trial (2)", "Le verdict", 0},
				{"2010-03-25", "Body Language (1)", "Le corps", 0},
				{"2010-04-01", "Body Language II", "Le corps encore", 0},
				{"2010-04-08", "Pilot", "Le pilote", 3},
				{"2010-04-15", "Twin", "Jumeau", 4},
				{"2010-04-15", "Other Twin", "Autre jumeau", 5},
			}
		case tmdbID == "1" && season == 0:
			return []DatedName{{"2008-07-10", "Kevin's Loan", "Le pret de Kevin", 0}}
		}
		return nil
	}
	fr := NamingDefaults()
	fr.TitleLanguage = "fr"
	ep := func(source string, season int, eps []int, days, titles []string) EpisodeFacts {
		return EpisodeFacts{NameFacts: NameFacts{Title: "Office", TMDB: "1", Ext: ".mkv"}, DetailsSource: source, Order: OrderAired,
			Season: season, Episodes: eps, AirDays: days, Titles: titles}
	}
	one := func(number int, day, title string) EpisodeFacts {
		return ep("tvdb", 6, []int{number}, []string{day}, []string{title})
	}
	noData := one(6, "2009-10-15", "Mafia")
	noData.TMDB = "2"
	for _, c := range []struct {
		name string
		f    EpisodeFacts
		want string
	}{
		{"the same episode under another number", one(6, "2009-10-15", "Mafia"), "S06E06 - La Mafia"},
		{"an article and capitals do not matter", one(7, "2009-10-22", "lover"), "S06E07 - L'amant"},
		{"tvmaze is matched the same way", ep("tvmaze", 6, []int{6}, []string{"2009-10-15"}, []string{"Mafia"}), "S06E06 - La Mafia"},
		{"the first of two parts that TMDB holds as one", one(4, "2009-10-08", "Niagara (1)"), "S06E04 - Niagara FR"},
		{"the second of them", one(5, "2009-10-08", "Niagara: Part 2"), "S06E05 - Niagara FR"},
		{"both of them in one file", ep("tvdb", 6, []int{4, 5}, []string{"2009-10-08", "2009-10-08"}, []string{"Niagara (1)", "Niagara (2)"}), "S06E04-E05 - Niagara FR"},
		{"two parts that TMDB has too", one(17, "2010-01-07", "The Delivery, Part 2"), "S06E17 - La naissance (2)"},
		{"one episode that TMDB has as two parts", one(17, "2010-01-07", "The Delivery"), "S06E17 - The Delivery"},
		{"a part number written another way", one(18, "2010-01-14", "Last Day (1)"), "S06E18 - Le dernier jour, partie 1"},
		{"another part of it", one(19, "2010-01-14", "Last Day (2)"), "S06E19 - Last Day (2)"},
		{"a part number only TMDB gives", one(20, "2010-01-21", "Sicko"), "S06E20 - Le malade"},
		{"a part of an episode with no translation", one(21, "2010-01-28", "St. Patrick's Day (1)"), "S06E21 - St. Patrick's Day (1)"},
		{"a part of a name that only counts", one(22, "2010-02-18", "Episode 20 (1)"), "S06E22 - Episode 20 (1)"},
		{"a part of a name that is its number", one(7, "2010-02-25", "7 (1)"), "S06E07 - 7 (1)"},
		{"one name for both parts, with the mark TMDB gives it", one(24, "2010-03-04", "Happy Hour (2)"), "S06E24 - Apero, 1re partie"},
		{"a name TMDB lacks, same number, alone that day", one(3, "2010-04-08", "Monica Gets a Roommate"), "S06E03 - Le pilote"},
		{"a name TMDB lacks, another number", one(4, "2010-04-08", "Monica Gets a Roommate"), "S06E04 - Monica Gets a Roommate"},
		{"a name TMDB lacks, two episodes that day", one(4, "2010-04-15", "Unlike"), "S06E04 - Unlike"},
		{"the very name a day later wins over a part", one(25, "2010-03-18", "The Trial (2)"), "S06E25 - Le verdict"},
		{"one episode that TMDB has as parts named unlike", one(26, "2010-03-25", "Body Language"), "S06E26 - Body Language"},
		{"a part on another air day", one(5, "2009-10-09", "Niagara (2)"), "S06E05 - Niagara (2)"},
		{"another name on that day", one(6, "2009-10-22", "Mafia"), "S06E06 - Mafia"},
		{"the air day after", one(6, "2009-10-16", "Mafia"), "S06E06 - La Mafia"},
		{"the air day before", one(6, "2009-10-14", "Mafia"), "S06E06 - La Mafia"},
		{"two air days apart", one(6, "2009-10-17", "Mafia"), "S06E06 - Mafia"},
		{"a day apart, with the name twice in the season", one(23, "2010-02-05", "Twice"), "S06E23 - Twice"},
		{"an air day that is no date", one(6, "2009", "Mafia"), "S06E06 - Mafia"},
		{"two episodes that day, each by its name", ep("tvdb", 6, []int{9, 10}, []string{"2009-11-05", "2009-11-05"}, []string{"Double Date", "Murder"}), "S06E09-E10 - Rendez-vous + Meurtre"},
		{"one name twice that day", one(11, "2009-11-12", "Finale"), "S06E11 - Finale"},
		{"a name that only counts, on a full drop", one(9, "2009-11-19", "Episode 7"), "S06E09 - Episode 7"},
		{"a chapter number only counts too", one(12, "2009-11-26", "Chapter 3"), "S06E12 - Chapter 3"},
		{"a name in digits that is not its number", one(13, "2009-12-03", "The 9-8"), "S06E13 - Le neuf-huit"},
		{"two digits that are not its number", one(14, "2009-12-10", "99"), "S06E14 - Quatre-vingt-dix-neuf"},
		{"its own number as the name", one(15, "2009-12-17", "15"), "S06E15 - 15"},
		{"no translation", one(8, "2009-10-29", "Koi Pond"), "S06E08 - Koi Pond"},
		{"no air day", one(10, "", "Undated"), "S06E10 - Undated"},
		{"in another season at TMDB", ep("tvdb", 7, []int{1}, []string{"2009-10-15"}, []string{"Mafia"}), "S07E01 - Mafia"},
		{"a special", ep("tvdb", 0, []int{3}, []string{"2008-07-10"}, []string{"Kevin's Loan"}), "S00E03 - Le pret de Kevin"},
		{"each episode of one file by itself", ep("tvdb", 6, []int{5, 6}, []string{"2009-10-08", "2009-10-15"}, []string{"Niagara (2)", "Mafia"}), "S06E05-E06 - Niagara FR + La Mafia"},
		{"no TMDB data", noData, "S06E06 - Mafia"},
		{"TMDB details go by number", ep("tmdb", 6, []int{6}, []string{"2009-10-15"}, []string{"Mafia"}), "S06E06 - L'amant"},
	} {
		if got, want := EpisodeFile(fr, c.f), "Office - "+c.want+".mkv"; got != want {
			t.Errorf("%s: %q, want %q", c.name, got, want)
		}
	}
}

// A possessive written with or without its last "s" is one name, with a part
// number too.
func TestSameEpisodeNamePossessive(t *testing.T) {
	season := []DatedName{{AirDay: "2003-10-09", English: "The One with Ross's Tan", Name: "Celui qui bronzait", Number: 9}}
	for _, ours := range []string{"The One with Ross' Tan", "The One with Ross’s Tan", "THE ONE WITH ROSS'S TAN", "The One with Ross' Tan (1)"} {
		f := EpisodeFacts{Episodes: []int{3}, AirDays: []string{"2003-10-09"}, Titles: []string{ours}}
		if got := sameEpisodeName(season, f, 0); got != "Celui qui bronzait" {
			t.Errorf("%s: %q", ours, got)
		}
	}
}
