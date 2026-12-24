package shows

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// OldNumbering is one episode as an older app numbers it: its season and
// episode there, its own episode id when it keeps one, the day it aired and
// its name.
type OldNumbering = library.OldEpisode

// AliasReport says what planning the aliases of one show made of the old
// app's list.
type AliasReport struct {
	Agreed    int      // old episodes with the number the episode has here
	Aliased   int      // old episodes that gave an episode another number
	Unmatched int      // old episodes no episode here is certainly the same as
	Ambiguous int      // old episodes left out because more than one episode fits
	Shadowed  int      // numbers left out because another episode has them as its own
	Examples  []string // a few of the aliases made, as "S04E15 on S04E14"
}

// Note is the report's words for the aliases made, "" when none were.
func (r AliasReport) Note() string {
	if r.Aliased == 0 {
		return ""
	}
	d := fmt.Sprintf("; %d old app episode numbers kept as other names for episodes here (%s", r.Aliased, strings.Join(r.Examples, ", "))
	if r.Aliased > len(r.Examples) {
		d += ", ..."
	}
	d += ")"
	if skipped := r.Ambiguous + r.Shadowed; skipped > 0 {
		d += fmt.Sprintf("; %d more fit more than one episode and were left out", skipped)
	}
	return d
}

// maxAliases is the most alternate numbers one episode keeps. A real split
// has two or three; more means the lists do not describe the same episodes.
const maxAliases = 4

// maxExamples is how many aliases the report names.
const maxExamples = 3

var (
	// reCounting is a name that only counts, so it repeats between seasons
	// and proves nothing about which episode it is.
	reCounting = regexp.MustCompile(`^(episode|part|chapter|day|show|week)?\d*$|^(tba|tbd)$`)
)

// plainText keeps a name's letters and digits, in lower case.
func plainText(n string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(n) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// wholeName is a name set against another source's: lower case letters and
// digits, with the mark of a part cut off. "" says the name proves nothing.
func wholeName(n string) string {
	p := plainText(library.WithoutPartMark(n))
	if reCounting.MatchString(p) {
		return ""
	}
	return p
}

func itemDay(it mediafiles.Item) string {
	if it.AirDay != nil && *it.AirDay != "" {
		return *it.AirDay
	}
	if it.AirDate != nil {
		return it.AirDate.Format("2006-01-02")
	}
	return ""
}

func itemNumbers(it mediafiles.Item) (season, episode int, ok bool) {
	n := it.Numbers
	if n.Season == nil || n.Episode == nil || *n.Episode <= 0 || it.DroppedAt != nil {
		return 0, 0, false
	}
	return *n.Season, *n.Episode, true
}

// oldMatch is one old episode and the episode here it is certainly the same as.
type oldMatch struct {
	old  OldNumbering
	item int // place in the item list
}

// PlanEpisodeAliases says which episodes here also answer to the numbers an
// older app gave them. An old episode is the same as one here only when they
// aired the same day under the same name (a "(Part 1)" mark aside); the two
// sources can number one episode apart, so a number alone never does.
// Anything that is
// not certain makes no alias: an old episode that fits more than one
// episode here, two old episodes that fit one other than a split into
// consecutive parts of one day, and a number another episode has as its
// own (an alias never takes a number from an episode, so it would name
// nothing).
func PlanEpisodeAliases(eps []mediafiles.Item, old []OldNumbering) (map[int64][]mediafiles.EpisodeAlias, AliasReport) {
	var rep AliasReport
	byDay := map[string][]int{}
	for i, it := range eps {
		if _, _, ok := itemNumbers(it); !ok {
			continue
		}
		if d := itemDay(it); d != "" {
			byDay[d] = append(byDay[d], i)
		}
	}
	var matches []oldMatch
	for _, o := range old {
		if o.Number <= 0 || o.AirDate == "" {
			rep.Unmatched++
			continue
		}
		var fit []int
		for _, i := range byDay[o.AirDate] {
			if sameName(o.Title, eps[i]) {
				fit = append(fit, i)
			}
		}
		if len(fit) > 1 {
			// A daily show can air two of one name in a day; the number
			// settles it only when it picks out exactly one.
			fit = slices.DeleteFunc(fit, func(i int) bool { s, e, _ := itemNumbers(eps[i]); return s != o.Season || e != o.Number })
			if len(fit) != 1 {
				rep.Ambiguous++
				continue
			}
		}
		if len(fit) == 0 {
			rep.Unmatched++
			continue
		}
		matches = append(matches, oldMatch{old: o, item: fit[0]})
	}
	want := map[int][]OldNumbering{}
	for _, m := range matches {
		want[m.item] = append(want[m.item], m.old)
	}
	// Each item's alias numbers, then checked as a whole: a number several
	// episodes claim, or one an episode has as its own, is left out.
	claims := map[[2]int][]int{}
	for i := range eps {
		olds := want[i]
		if len(olds) > 1 && !consecutiveParts(olds, eps[i]) {
			rep.Ambiguous += len(olds)
			delete(want, i)
			continue
		}
		for _, o := range olds {
			if hasNumber(eps[i], o.Season, o.Number) {
				rep.Agreed++
				continue
			}
			claims[[2]int{o.Season, o.Number}] = append(claims[[2]int{o.Season, o.Number}], i)
		}
	}
	own := map[[2]int]bool{}
	for _, it := range eps {
		if s, e, ok := itemNumbers(it); ok {
			own[[2]int{s, e}] = true
			if it.Numbers.AltSeason != nil && it.Numbers.AltEpisode != nil {
				own[[2]int{*it.Numbers.AltSeason, *it.Numbers.AltEpisode}] = true
			}
		}
	}
	out := map[int64][]mediafiles.EpisodeAlias{}
	for i := range eps {
		for _, o := range want[i] {
			key := [2]int{o.Season, o.Number}
			who, claimed := claims[key]
			switch {
			case !claimed:
				continue // a number the episode has already
			case len(who) > 1:
				rep.Ambiguous++
			case own[key]:
				rep.Shadowed++
			default:
				id := eps[i].ID
				if len(out[id]) >= maxAliases {
					rep.Ambiguous++
					continue
				}
				out[id] = append(out[id], mediafiles.EpisodeAlias{Season: o.Season, Episode: o.Number, TVDBID: o.TVDBID})
				rep.Aliased++
				if len(rep.Examples) < maxExamples {
					s, e, _ := itemNumbers(eps[i])
					rep.Examples = append(rep.Examples, fmt.Sprintf("S%02dE%02d on S%02dE%02d", o.Season, o.Number, s, e))
				}
			}
		}
	}
	return out, rep
}

// hasNumber says the number is one the episode has as its own: stored, or
// how release names number it in a chosen episode order.
func hasNumber(it mediafiles.Item, season, episode int) bool {
	n := it.Numbers
	return n.Season != nil && n.Episode != nil && *n.Season == season && *n.Episode == episode ||
		n.AltSeason != nil && n.AltEpisode != nil && *n.AltSeason == season && *n.AltEpisode == episode
}

// sameName says the old episode's name and the episode's are one name, a
// part mark aside. A name that only counts ("Episode 5") is no name.
func sameName(old string, it mediafiles.Item) bool {
	if it.Name == nil {
		return false
	}
	a, b := wholeName(old), wholeName(*it.Name)
	return a != "" && a == b
}

// consecutiveParts says olds are the parts of one episode a source keeps
// whole: consecutive numbers in one season, all aired that day (the plan
// matched them by it) and all named as the episode is. Parts of one name
// that are not consecutive are two episodes that happen to share it.
func consecutiveParts(olds []OldNumbering, it mediafiles.Item) bool {
	nums := make([]int, 0, len(olds))
	for _, o := range olds {
		if o.Season != olds[0].Season {
			return false
		}
		nums = append(nums, o.Number)
	}
	slices.Sort(nums)
	for i := 1; i < len(nums); i++ {
		if nums[i] != nums[i-1]+1 {
			return false
		}
	}
	return it.Name != nil
}

// SetEpisodeAliases records the numbers an older app gave a show's episodes
// as aliases (see PlanEpisodeAliases). Episodes the old list says nothing
// certain about keep what they have, and an episode it does name has its
// aliases made again from the list, so a second run leaves the same.
func (s *Service) SetEpisodeAliases(ctx context.Context, titleID int64, old []OldNumbering, by domain.Actor) (AliasReport, error) {
	var rep AliasReport
	err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		items, err := database.Select[mediafiles.Item](ctx, tx, "items", "title_id = ? AND kind = 'episode'", titleID)
		if err != nil {
			return err
		}
		var plan map[int64][]mediafiles.EpisodeAlias
		plan, rep = PlanEpisodeAliases(items, old)
		for i := range items {
			it := &items[i]
			aliases, ok := plan[it.ID]
			if !ok || slices.Equal(aliases, it.Numbers.Aliases) {
				continue
			}
			it.Numbers.Aliases = aliases
			if err := database.Update(tx, "items", it, by); err != nil {
				return err
			}
		}
		return nil
	})
	return rep, err
}

// currentAliases are the aliases an episode keeps when a refresh gives it
// the numbers season and episode (and the alt pair). An alias belongs to
// another provider's list, which a refresh does not read, so it stays; but
// one that has become the episode's own number names nothing more, and is
// dropped. The result is nil when none is left, so the stored numbers stay
// as short as before aliases existed.
func currentAliases(aliases []mediafiles.EpisodeAlias, season, episode int, altSeason, altEpisode *int) []mediafiles.EpisodeAlias {
	var out []mediafiles.EpisodeAlias
	for _, a := range aliases {
		own := a.Season == season && a.Episode == episode || altSeason != nil && altEpisode != nil && a.Season == *altSeason && a.Episode == *altEpisode
		if !own {
			out = append(out, a)
		}
	}
	return out
}
