// Package games holds the Games module: games looked up on IGDB or RAWG,
// kept in their own tables, searched for on the Sources by name and game
// category, sent to a Downloader and placed in the Games folder once done.
// Games are not Library titles: they have no Slots, Pick rules or media
// server, so the module keeps its own small record of what it sent.
package games

import (
	"slices"
	"strings"
)

// Platform is one machine a game is kept for.
type Platform struct {
	Slug  string `json:"slug"`
	Label string `json:"label"`
	// Folder is the folder name under the Games folder.
	Folder string `json:"folder"`
	// Categories are the Torznab and Newznab categories searched for it.
	Categories []int `json:"categories"`
	// names are what IGDB and RAWG call it, folded (see fold).
	names []string
	// tokens mark a Release name as being for it, folded and split into
	// words; a token of two words must appear as those two words in a row.
	tokens []string
	// shared is true when its categories hold other platforms too, so a
	// Release must name the platform to count.
	shared bool
}

// The standard Newznab categories: 1000 Console (1010 NDS, 1020 PSP, 1030
// Wii, 1040 Xbox, 1050 Xbox 360, 1060 WiiWare, 1070 Xbox 360 DLC, 1080 PS3,
// 1090 Other, 1110 3DS, 1120 PS Vita, 1130 Wii U, 1140 Xbox One, 1180 PS4)
// and 4000 PC (4030 Mac, 4050 Games). Newer machines have no number of
// their own and live under Console or Other.
var platforms = []Platform{
	{Slug: "pc", Label: "PC", Folder: "PC", Categories: []int{4000, 4050}, names: []string{"pc", "pc microsoft windows", "windows", "pc windows"},
		tokens: []string{"pc", "win", "win32", "win64", "windows", "gog"}},
	{Slug: "mac", Label: "macOS", Folder: "macOS", Categories: []int{4030}, names: []string{"mac", "macos", "macintosh", "apple macintosh"},
		tokens: []string{"mac", "macos", "osx"}},
	{Slug: "linux", Label: "Linux", Folder: "Linux", Categories: []int{4000}, names: []string{"linux"}, tokens: []string{"linux"}, shared: true},
	{Slug: "switch", Label: "Nintendo Switch", Folder: "Nintendo Switch", Categories: []int{1000, 1090}, names: []string{"nintendo switch"},
		tokens: []string{"nsw", "switch", "nsp", "xci", "nsz"}, shared: true},
	{Slug: "switch2", Label: "Nintendo Switch 2", Folder: "Nintendo Switch 2", Categories: []int{1000, 1090}, names: []string{"nintendo switch 2"},
		tokens: []string{"ns2", "switch 2", "switch2", "nsw2"}, shared: true},
	{Slug: "ps5", Label: "PlayStation 5", Folder: "PlayStation 5", Categories: []int{1000, 1090}, names: []string{"playstation 5", "ps5"},
		tokens: []string{"ps5", "ppsa"}, shared: true},
	{Slug: "ps4", Label: "PlayStation 4", Folder: "PlayStation 4", Categories: []int{1180}, names: []string{"playstation 4", "ps4"},
		tokens: []string{"ps4", "cusa"}},
	{Slug: "ps3", Label: "PlayStation 3", Folder: "PlayStation 3", Categories: []int{1080}, names: []string{"playstation 3", "ps3"},
		tokens: []string{"ps3", "bles", "blus", "npub", "npeb"}},
	{Slug: "ps2", Label: "PlayStation 2", Folder: "PlayStation 2", Categories: []int{1000, 1090}, names: []string{"playstation 2", "ps2"},
		tokens: []string{"ps2", "slus", "sles"}, shared: true},
	{Slug: "ps1", Label: "PlayStation", Folder: "PlayStation", Categories: []int{1000, 1090}, names: []string{"playstation", "ps1", "psx", "playstation 1"},
		tokens: []string{"ps1", "psx", "psone"}, shared: true},
	{Slug: "psvita", Label: "PlayStation Vita", Folder: "PlayStation Vita", Categories: []int{1120}, names: []string{"playstation vita", "ps vita", "psvita"},
		tokens: []string{"psv", "vita", "psvita"}},
	{Slug: "psp", Label: "PlayStation Portable", Folder: "PSP", Categories: []int{1020}, names: []string{"playstation portable", "psp"},
		tokens: []string{"psp"}},
	{Slug: "xboxseries", Label: "Xbox Series X|S", Folder: "Xbox Series", Categories: []int{1000, 1090}, names: []string{"xbox series x s", "xbox series s x", "xbox series x", "xbox series s"},
		tokens: []string{"xsx", "xbsx", "series x", "xbox series"}, shared: true},
	{Slug: "xboxone", Label: "Xbox One", Folder: "Xbox One", Categories: []int{1140}, names: []string{"xbox one"},
		tokens: []string{"xboxone", "xbone", "xb1", "xbox one"}},
	{Slug: "xbox360", Label: "Xbox 360", Folder: "Xbox 360", Categories: []int{1050, 1070}, names: []string{"xbox 360"},
		tokens: []string{"x360", "xbox360", "xbox 360"}},
	{Slug: "xbox", Label: "Xbox", Folder: "Xbox", Categories: []int{1040}, names: []string{"xbox"}, tokens: []string{"xbox"}},
	{Slug: "wiiu", Label: "Wii U", Folder: "Wii U", Categories: []int{1130}, names: []string{"wii u"},
		tokens: []string{"wiiu", "wii u", "wup", "wux"}},
	{Slug: "wii", Label: "Wii", Folder: "Wii", Categories: []int{1030, 1060}, names: []string{"wii"}, tokens: []string{"wii", "wbfs"}},
	{Slug: "gamecube", Label: "GameCube", Folder: "GameCube", Categories: []int{1000, 1090}, names: []string{"nintendo gamecube", "gamecube"},
		tokens: []string{"ngc", "gamecube", "gcn"}, shared: true},
	{Slug: "n64", Label: "Nintendo 64", Folder: "Nintendo 64", Categories: []int{1000, 1090}, names: []string{"nintendo 64"},
		tokens: []string{"n64", "z64"}, shared: true},
	{Slug: "snes", Label: "Super Nintendo", Folder: "Super Nintendo", Categories: []int{1000, 1090}, names: []string{"super nintendo entertainment system", "snes", "super nintendo", "super famicom"},
		tokens: []string{"snes", "sfc"}, shared: true},
	{Slug: "nes", Label: "NES", Folder: "NES", Categories: []int{1000, 1090}, names: []string{"nintendo entertainment system", "nes", "family computer", "famicom"},
		tokens: []string{"nes", "famicom"}, shared: true},
	{Slug: "3ds", Label: "Nintendo 3DS", Folder: "Nintendo 3DS", Categories: []int{1110}, names: []string{"nintendo 3ds", "new nintendo 3ds"},
		tokens: []string{"3ds", "cia"}},
	{Slug: "nds", Label: "Nintendo DS", Folder: "Nintendo DS", Categories: []int{1010}, names: []string{"nintendo ds", "nintendo dsi"},
		tokens: []string{"nds", "dsi"}},
	{Slug: "gba", Label: "Game Boy Advance", Folder: "Game Boy Advance", Categories: []int{1000, 1090}, names: []string{"game boy advance"},
		tokens: []string{"gba", "game boy advance"}, shared: true},
	{Slug: "gbc", Label: "Game Boy Color", Folder: "Game Boy Color", Categories: []int{1000, 1090}, names: []string{"game boy color"},
		tokens: []string{"gbc", "game boy color"}, shared: true},
	{Slug: "gb", Label: "Game Boy", Folder: "Game Boy", Categories: []int{1000, 1090}, names: []string{"game boy"}, tokens: []string{"gameboy", "game boy"}, shared: true},
	{Slug: "genesis", Label: "Sega Genesis", Folder: "Sega Genesis", Categories: []int{1000, 1090}, names: []string{"sega mega drive genesis", "sega genesis", "genesis", "mega drive", "sega mega drive"},
		tokens: []string{"genesis", "megadrive", "mega drive", "smd"}, shared: true},
	{Slug: "dreamcast", Label: "Dreamcast", Folder: "Dreamcast", Categories: []int{1000, 1090}, names: []string{"dreamcast", "sega dreamcast"},
		tokens: []string{"dreamcast"}, shared: true},
}

// Platforms lists every platform in the order screens show them.
func Platforms() []Platform { return slices.Clone(platforms) }

// PlatformBySlug finds a platform; ok is false for an unknown slug.
func PlatformBySlug(slug string) (Platform, bool) {
	for _, p := range platforms {
		if p.Slug == slug {
			return p, true
		}
	}
	return Platform{}, false
}

// PlatformFromName maps a platform name as IGDB or RAWG write it ("PC
// (Microsoft Windows)", "PlayStation 5", "Xbox Series S/X") to a slug; ""
// when it is none of ours (phones, browsers, arcade boards).
func PlatformFromName(name string) string {
	f := fold(name)
	for _, p := range platforms {
		if slices.Contains(p.names, f) {
			return p.Slug
		}
	}
	return ""
}

// platformsIn lists the slugs of the platforms a provider's names map to,
// once each, in our order.
func platformsIn(names []string) []string {
	seen := map[string]bool{}
	for _, n := range names {
		if s := PlatformFromName(n); s != "" {
			seen[s] = true
		}
	}
	var out []string
	for _, p := range platforms {
		if seen[p.Slug] {
			out = append(out, p.Slug)
		}
	}
	return out
}

// namedPlatforms lists the platforms a Release name names, most specific
// first: a name with "Xbox 360" names xbox360 and not xbox.
func namedPlatforms(words []string) []string {
	var out []string
	has := func(tok string) bool {
		parts := strings.Fields(tok)
		for i := 0; i+len(parts) <= len(words); i++ {
			if slices.Equal(words[i:i+len(parts)], parts) {
				return true
			}
		}
		return false
	}
	for _, p := range platforms {
		for _, tok := range p.tokens {
			if has(tok) {
				out = append(out, p.Slug)
				break
			}
		}
	}
	// A name that says "Xbox 360" or "Xbox One" is not also for the first Xbox,
	// and "Switch 2" is not the first Switch.
	drop := map[string][]string{"xbox": {"xbox360", "xboxone", "xboxseries"}, "switch": {"switch2"}, "wii": {"wiiu"}, "gb": {"gba", "gbc"}}
	for base, more := range drop {
		if slices.Contains(out, base) && slices.ContainsFunc(more, func(m string) bool { return slices.Contains(out, m) }) {
			out = slices.DeleteFunc(out, func(s string) bool { return s == base })
		}
	}
	return out
}
