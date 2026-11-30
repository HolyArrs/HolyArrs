package games

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// fold lowers a name, makes accented letters plain, drops apostrophes and
// makes every other mark a space: "Baldur's Gate 3" -> "baldurs gate 3",
// "Pokémon: Scarlet" -> "pokemon scarlet", "Half-Life 2" -> "half life 2".
func fold(s string) string {
	return strings.Join(words(s), " ")
}

// words splits a name or Release name into folded words. "&" becomes "and",
// so "Ratchet & Clank" and "Ratchet.and.Clank" meet.
func words(s string) []string {
	s = releasename.FoldAccents(s)
	s = strings.NewReplacer("'", "", "’", "", "‘", "", "`", "", "&", " and ", "+", " + ").Replace(strings.ToLower(s))
	return strings.FieldsFunc(s, func(r rune) bool { return r != '+' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// small words a game's name may lose in a Release name.
var small = map[string]bool{"the": true, "a": true, "an": true, "of": true, "and": true}

// nameWords are the words of a game's name that must be in a Release name.
func nameWords(name string) []string {
	var out []string
	for _, w := range words(name) {
		if !small[w] {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		return words(name)
	}
	return out
}

// Words that make a Release something other than the game itself.
var notTheGame = map[string]bool{
	"soundtrack": true, "ost": true, "artbook": true, "trainer": true, "guide": true, "wallpaper": true, "wallpapers": true,
	"manual": true, "comic": true, "novel": true, "movie": true, "mod": true, "mods": true, "cheat": true, "cheats": true, "savegame": true,
}

// Words that say a Release is only an update or add-on, unless it also says
// the game is in it ("incl", "+").
var addOnly = map[string]bool{"update": true, "patch": true, "dlc": true, "hotfix": true, "unlocker": true}
var withGame = map[string]bool{"incl": true, "including": true, "+": true, "complete": true, "goty": true, "bundle": true}

// noise are words a Release name adds that say nothing about which game it
// is: editions, packaging, languages and regions. Other extra words count
// against the Release a little, since "Half-Life 2 Episode Two" is not
// "Half-Life 2".
var noise = map[string]bool{
	"deluxe": true, "gold": true, "goty": true, "complete": true, "definitive": true, "ultimate": true, "premium": true, "standard": true,
	"collectors": true, "digital": true, "edition": true, "game": true, "year": true, "enhanced": true, "remastered": true, "director": true, "directors": true,
	"cut": true, "repack": true, "proper": true, "iso": true, "retail": true, "multi": true, "multilanguage": true, "incl": true, "including": true,
	"dlc": true, "dlcs": true, "update": true, "updates": true, "all": true, "bonus": true, "content": true, "crack": true, "cracked": true, "readnfo": true,
	"usa": true, "eur": true, "europe": true, "jpn": true, "japan": true, "pal": true, "ntsc": true, "ntscu": true, "ntscj": true, "uk": true,
	"english": true, "eng": true, "en": true, "fr": true, "de": true, "es": true, "it": true, "ru": true, "pl": true, "jp": true, "and": true,
	"x64": true, "x86": true, "64bit": true, "32bit": true, "build": true, "rip": true, "ps": true, "dvd": true, "dvd5": true, "dvd9": true,
	"+": true, "the": true, "a": true, "of": true, "edtion": true, "hd": true, "4k": true, "vr": true, "linux": true,
}

var (
	reVersion = regexp.MustCompile(`^(v|u|b|r)\d+$|^\d+(\.\d+)+$|^build\d+$`)
	reMulti   = regexp.MustCompile(`^multi\d+$`)
	reYear    = regexp.MustCompile(`^(19[7-9]\d|20[0-4]\d)$`)
	reNumber  = regexp.MustCompile(`^\d+$`)
)

// PickAt is the lowest score an automatic search sends.
const PickAt = 100

// Verdict is how well one Release fits one game: a score, the reasons in
// plain words, and refused when it must never be picked.
type Verdict struct {
	Score    int      `json:"score"`
	Reasons  []string `json:"reasons"`
	Refused  string   `json:"refused,omitempty"`
	Platform string   `json:"platform,omitempty"`
}

// Rules are the person's choices a score follows (Settings > Games).
type Rules struct {
	Prefer     string // "", "torrent" or "usenet"
	MinSeeders int
	MinSize    int64 // bytes; 0 for none
	MaxSize    int64 // bytes; 0 for none
	Preferred  []string
	Blocked    []string
}

// Candidate is a Release as the score reads it.
type Candidate struct {
	Name     string
	Protocol string
	Size     int64
	Seeders  *int
}

// Judge scores a Release name for a game on a platform. A Release must hold
// every word of the game's name, in order, and say nothing that makes it
// another platform, another year's game, or only an add-on.
func Judge(game Game, c Candidate, rules Rules) Verdict {
	v := Verdict{}
	ws := words(c.Name)
	want := nameWords(game.Name)
	at, end, ok := findInOrder(ws, want)
	if !ok {
		v.Refused = "its name is not " + game.Name
		return v
	}
	// A number right after the name is another game of the series: "Half-Life"
	// is not "Half-Life 2", nor "Dark Souls" "Dark Souls III".
	if end < len(ws) {
		if next := ws[end]; (reNumber.MatchString(next) && !reYear.MatchString(next) || roman(next) != "") && !slices.Contains(words(game.Name), next) {
			v.Refused = "it looks like another game of the series (" + next + ")"
			return v
		}
	}
	// What the name says besides the game's own words is where platforms,
	// years and editions are.
	nameSet := map[string]bool{}
	for _, w := range words(game.Name) {
		nameSet[w] = true
	}
	var extra []string
	for _, w := range ws {
		if !nameSet[w] {
			extra = append(extra, w)
		}
	}
	for _, w := range extra {
		if notTheGame[w] {
			v.Refused = "it is a " + w + ", not the game"
			return v
		}
	}
	if slices.ContainsFunc(extra, func(w string) bool { return addOnly[w] }) && !slices.ContainsFunc(extra, func(w string) bool { return withGame[w] }) {
		v.Refused = "it is only an update or add-on"
		return v
	}
	// Platform: a name for another machine is never this game's copy.
	named := namedPlatforms(extra)
	p, _ := PlatformBySlug(game.Platform)
	switch {
	case slices.Contains(named, game.Platform):
		v.Score += 50
		v.Reasons = append(v.Reasons, "made for "+p.Label)
		v.Platform = game.Platform
	case len(named) > 0:
		other, _ := PlatformBySlug(named[0])
		v.Refused = "it is for " + other.Label
		return v
	case p.shared:
		v.Refused = "its name does not say " + p.Label
		return v
	default:
		v.Score += 20
		v.Reasons = append(v.Reasons, "found in the "+p.Label+" categories")
		v.Platform = game.Platform
	}
	// Year: a Release naming a year far from the game's is a remake or an older game.
	if game.Year > 0 {
		for _, w := range extra {
			if reYear.MatchString(w) {
				y, _ := strconv.Atoi(w)
				if y < game.Year-1 || y > game.Year+1 {
					v.Refused = "it names " + w + ", and the game came out in " + strconv.Itoa(game.Year)
					return v
				}
				v.Score += 10
				v.Reasons = append(v.Reasons, "names the year "+w)
				break
			}
		}
	}
	// The name: its words at the start count most; every word it adds that
	// is not an edition, language, version or platform counts a little
	// against it.
	if at == 0 || allSmall(ws[:at]) {
		v.Score += 100
		v.Reasons = append(v.Reasons, "starts with the game's name")
	} else {
		v.Score += 60
		v.Reasons = append(v.Reasons, "holds the game's name")
	}
	isStray := func(w string) bool {
		return !noise[w] && !reVersion.MatchString(w) && !reNumber.MatchString(w) && !reMulti.MatchString(w) && !isPlatformWord(w)
	}
	// A word of its own right after the name, that is not the group at the
	// end, is most often another game's subtitle: "DOOM Eternal" is not
	// "DOOM". It still shows, for a person to pick.
	if end < len(ws)-1 && isStray(ws[end]) {
		v.Score -= 40
		v.Reasons = append(v.Reasons, "has more words right after the name ("+ws[end]+")")
	}
	stray := 0
	for _, w := range extra {
		if isStray(w) {
			stray++
		}
	}
	// The last word is usually the group that made the Release.
	if stray > 0 {
		stray--
	}
	if stray > 0 {
		pen := min(30, stray*6)
		v.Score -= pen
		v.Reasons = append(v.Reasons, strconv.Itoa(stray)+" other words in the name")
	}
	// The person's own words.
	low := " " + fold(c.Name) + " "
	for _, b := range rules.Blocked {
		if b = fold(b); b != "" && strings.Contains(low, " "+b+" ") {
			v.Refused = "it has the blocked word " + b
			return v
		}
	}
	for _, w := range rules.Preferred {
		if w = fold(w); w != "" && strings.Contains(low, " "+w+" ") {
			v.Score += 25
			v.Reasons = append(v.Reasons, "has the preferred word "+w)
		}
	}
	// Size and seeders.
	if rules.MinSize > 0 && c.Size > 0 && c.Size < rules.MinSize {
		v.Refused = "it is smaller than the smallest size allowed"
		return v
	}
	if rules.MaxSize > 0 && c.Size > rules.MaxSize {
		v.Refused = "it is bigger than the biggest size allowed"
		return v
	}
	if c.Protocol == "torrent" && c.Seeders != nil {
		if *c.Seeders < max(rules.MinSeeders, 1) {
			v.Refused = "it has " + strconv.Itoa(*c.Seeders) + " seeders"
			return v
		}
		bonus := min(20, int(math.Log2(float64(*c.Seeders)+1)*3))
		v.Score += bonus
		v.Reasons = append(v.Reasons, strconv.Itoa(*c.Seeders)+" seeders")
	}
	if rules.Prefer != "" && c.Protocol == rules.Prefer {
		v.Score += 10
		v.Reasons = append(v.Reasons, "on the preferred protocol")
	}
	return v
}

// findInOrder finds want's words in ws in order, from the first word of
// want; it answers where the first one is and where the words after the
// last one start. Only small words ("of", "the") may come between them.
func findInOrder(ws, want []string) (int, int, bool) {
	if len(want) == 0 {
		return 0, 0, false
	}
	for start := range ws {
		if !sameWord(ws[start], want[0]) {
			continue
		}
		i, j := start+1, 1
		for i < len(ws) && j < len(want) {
			if sameWord(ws[i], want[j]) {
				j++
			} else if !small[ws[i]] {
				break
			}
			i++
		}
		if j == len(want) {
			return start, i, true
		}
	}
	return 0, 0, false
}

// sameWord matches words, numbers written as Roman numerals too (2 and ii).
func sameWord(a, b string) bool {
	if a == b {
		return true
	}
	return roman(a) != "" && roman(a) == b || roman(b) != "" && roman(b) == a
}

// roman turns a Roman numeral up to 20 into its number as text; "" when a
// is not one.
func roman(a string) string {
	n := map[string]string{"i": "1", "ii": "2", "iii": "3", "iv": "4", "v": "5", "vi": "6", "vii": "7", "viii": "8", "ix": "9", "x": "10",
		"xi": "11", "xii": "12", "xiii": "13", "xiv": "14", "xv": "15", "xvi": "16", "xvii": "17", "xviii": "18", "xix": "19", "xx": "20"}
	return n[a]
}

func allSmall(ws []string) bool {
	for _, w := range ws {
		if !small[w] {
			return false
		}
	}
	return true
}

func isPlatformWord(w string) bool {
	for _, p := range platforms {
		if slices.Contains(p.tokens, w) {
			return true
		}
	}
	return w == "nsw" || w == "series" || w == "one" || w == "u" || w == "x" || w == "s"
}
