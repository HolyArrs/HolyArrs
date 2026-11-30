package games

import (
	"slices"
	"strings"
	"testing"
)

func intp(n int) *int { return &n }

func TestJudgeTakesTheGameOnItsPlatform(t *testing.T) {
	zelda := Game{Name: "The Legend of Zelda: Tears of the Kingdom", Year: 2023, Platform: "switch"}
	elden := Game{Name: "Elden Ring", Year: 2022, Platform: "pc"}
	baldur := Game{Name: "Baldur's Gate 3", Year: 2023, Platform: "pc"}
	ff7 := Game{Name: "Final Fantasy VII Remake", Year: 2020, Platform: "ps4"}
	for _, c := range []struct {
		game Game
		name string
	}{
		{zelda, "The.Legend.of.Zelda.Tears.of.the.Kingdom.NSW-VENOM"},
		{zelda, "The Legend of Zelda Tears of the Kingdom [NSP] v1.2.1 USA"},
		{elden, "ELDEN RING Deluxe Edition v1.12 + 3 DLCs"},
		{elden, "Elden.Ring.Deluxe.Edition.v1.12.incl.DLC-GROUP"},
		{elden, "Elden.Ring.v1.02-GROUP"},
		{baldur, "Baldurs.Gate.3.v4.1.1-GOG"},
		{ff7, "Final.Fantasy.VII.Remake.PS4-DUPLEX"},
	} {
		v := Judge(c.game, Candidate{Name: c.name, Protocol: "usenet"}, Rules{})
		if v.Refused != "" || v.Score < PickAt {
			t.Errorf("%s for %s: %+v", c.name, c.game.Name, v)
		}
	}
}

func TestJudgeRefusesOtherGamesAndOtherThings(t *testing.T) {
	zelda := Game{Name: "The Legend of Zelda: Tears of the Kingdom", Year: 2023, Platform: "switch"}
	halfLife := Game{Name: "Half-Life", Year: 1998, Platform: "pc"}
	nfs := Game{Name: "Need for Speed Most Wanted", Year: 2012, Platform: "pc"}
	elden := Game{Name: "Elden Ring", Year: 2022, Platform: "pc"}
	ps5 := Game{Name: "Elden Ring", Year: 2022, Platform: "ps5"}
	for _, c := range []struct {
		game Game
		name string
		why  string
	}{
		{zelda, "The.Legend.of.Zelda.Breath.of.the.Wild.NSW-VENOM", "name"},
		{zelda, "The.Legend.of.Zelda.Tears.of.the.Kingdom.Update.v1.2.1.NSW-VENOM", "update"},
		{halfLife, "Half-Life.2.Episode.Two-GROUP", "series"},
		{nfs, "Need.for.Speed.Most.Wanted.2005-GROUP", "2005"},
		{elden, "Elden.Ring.OST.FLAC", "ost"},
		{elden, "Elden.Ring.PS5-DUPLEX", "PlayStation 5"},
		{ps5, "Elden.Ring-RUNE", "does not say"},
		{elden, "Elden.Ring.Trainer.v1.0", "trainer"},
	} {
		v := Judge(c.game, Candidate{Name: c.name, Protocol: "usenet"}, Rules{})
		if v.Refused == "" || !strings.Contains(v.Refused, c.why) {
			t.Errorf("%s for %s: refused %q, want it to mention %q (score %d)", c.name, c.game.Name, v.Refused, c.why, v.Score)
		}
	}
}

func TestJudgeFollowsTheRules(t *testing.T) {
	g := Game{Name: "Hades", Year: 2020, Platform: "pc"}
	if v := Judge(g, Candidate{Name: "Hades.v1.38-GROUP", Protocol: "torrent", Seeders: intp(0)}, Rules{MinSeeders: 1}); v.Refused == "" {
		t.Errorf("no seeders taken: %+v", v)
	}
	if v := Judge(g, Candidate{Name: "Hades.v1.38-GROUP", Protocol: "torrent", Size: 100 << 30}, Rules{MaxSize: 50 << 30}); v.Refused == "" {
		t.Errorf("too big taken: %+v", v)
	}
	if v := Judge(g, Candidate{Name: "Hades.v1.38-BADGROUP", Protocol: "usenet"}, Rules{Blocked: []string{"badgroup"}}); !strings.Contains(v.Refused, "blocked") {
		t.Errorf("blocked word taken: %+v", v)
	}
	plain := Judge(g, Candidate{Name: "Hades.v1.38-GOOD", Protocol: "usenet"}, Rules{})
	liked := Judge(g, Candidate{Name: "Hades.v1.38-GOOD", Protocol: "usenet"}, Rules{Preferred: []string{"good"}, Prefer: "usenet"})
	if liked.Score <= plain.Score {
		t.Errorf("preferred word and protocol did not help: %d <= %d", liked.Score, plain.Score)
	}
	many := Judge(g, Candidate{Name: "Hades.v1.38-GROUP", Protocol: "torrent", Seeders: intp(500)}, Rules{})
	few := Judge(g, Candidate{Name: "Hades.v1.38-GROUP", Protocol: "torrent", Seeders: intp(2)}, Rules{})
	if many.Score <= few.Score {
		t.Errorf("seeders did not count: %d <= %d", many.Score, few.Score)
	}
}

func TestJudgeKeepsSubtitledGamesForAPerson(t *testing.T) {
	doom := Game{Name: "DOOM", Year: 2016, Platform: "pc"}
	v := Judge(doom, Candidate{Name: "DOOM.Eternal-GROUP", Protocol: "usenet"}, Rules{})
	if v.Refused != "" || v.Score >= PickAt {
		t.Errorf("DOOM Eternal for DOOM: %+v", v)
	}
	if v := Judge(doom, Candidate{Name: "DOOM-GROUP", Protocol: "usenet"}, Rules{}); v.Refused != "" || v.Score < PickAt {
		t.Errorf("DOOM: %+v", v)
	}
}

func TestJudgeCountsStrayWordsAgainst(t *testing.T) {
	g := Game{Name: "Portal", Year: 2007, Platform: "pc"}
	clean := Judge(g, Candidate{Name: "Portal-GROUP", Protocol: "usenet"}, Rules{})
	stray := Judge(g, Candidate{Name: "Portal.Reloaded.Fan.Remix.Pack-GROUP", Protocol: "usenet"}, Rules{})
	if clean.Refused != "" || stray.Refused != "" || stray.Score >= clean.Score {
		t.Errorf("clean %+v, stray %+v", clean, stray)
	}
}

func TestNamedPlatforms(t *testing.T) {
	for name, want := range map[string][]string{
		"Halo.3.XBOX360-GROUP":             {"xbox360"},
		"Halo 3 Xbox 360":                  {"xbox360"},
		"Mario Kart World Switch 2 NSZ":    {"switch2"},
		"Zelda.Twilight.Princess.WII":      {"wii"},
		"Zelda.WiiU.WUP":                   {"wiiu"},
		"Pokemon Red Game Boy":             {"gb"},
		"Pokemon Emerald Game Boy Advance": {"gba"},
		"Game.Name.4.GB-GROUP":             nil,
	} {
		if got := namedPlatforms(words(name)); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

func TestPlatformFromName(t *testing.T) {
	for name, want := range map[string]string{
		"PC (Microsoft Windows)": "pc", "PC": "pc", "PlayStation 5": "ps5", "Xbox Series S/X": "xboxseries", "Xbox Series X|S": "xboxseries",
		"Nintendo Switch": "switch", "macOS": "mac", "PS Vita": "psvita", "PlayStation": "ps1", "Sega Mega Drive/Genesis": "genesis",
		"iOS": "", "Android": "", "Web browser": "",
	} {
		if got := PlatformFromName(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestWordsFoldNames(t *testing.T) {
	for in, want := range map[string]string{
		"Baldur's Gate 3":          "baldurs gate 3",
		"Half-Life 2":              "half life 2",
		"Ratchet & Clank":          "ratchet and clank",
		"Tom.Clancys.The.Division": "tom clancys the division",
	} {
		if got := fold(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestPlatformsAreWhole(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Platforms() {
		if p.Slug == "" || p.Label == "" || p.Folder == "" || len(p.Categories) == 0 || len(p.names) == 0 || len(p.tokens) == 0 {
			t.Errorf("incomplete platform %+v", p)
		}
		if seen[p.Slug] {
			t.Errorf("platform %s twice", p.Slug)
		}
		seen[p.Slug] = true
		if safeName(p.Folder) != p.Folder {
			t.Errorf("platform %s folder %q is not a safe name", p.Slug, p.Folder)
		}
	}
}
