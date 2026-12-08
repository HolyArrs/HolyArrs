package ai

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// askPartsMax caps the seasons and episodes of one ask_for_title call, so
// the person can read all of them before approving.
const askPartsMax = 50

var episodeCode = regexp.MustCompile(`^[Ss](\d{1,4})[Ee](\d{1,4})$`)

// askParts reads the seasons and episodes of a show an AI app chose, tidied
// the way the Requests page keeps them: sorted, once each, and no single
// episodes of a season asked for whole. Anything unreadable is refused, so
// a mistake never turns into the whole show.
func askParts(args map[string]any) ([]int, []domain.AskEpisodes, error) {
	for _, k := range []string{"season", "episode"} {
		if _, ok := args[k]; ok {
			return nil, nil, failure{"send seasons or episodes, as lists"}
		}
	}
	list := func(k string) ([]any, error) {
		l, ok := args[k].([]any)
		if !ok && args[k] != nil {
			return nil, failure{k + " is a list"}
		}
		return l, nil
	}
	rawSeasons, err := list("seasons")
	if err != nil {
		return nil, nil, err
	}
	rawEpisodes, err := list("episodes")
	if err != nil {
		return nil, nil, err
	}
	if len(rawSeasons)+len(rawEpisodes) > askPartsMax {
		return nil, nil, failure{fmt.Sprintf("choose at most %d seasons and episodes in one request", askPartsMax)}
	}
	var seasons []int
	for _, v := range rawSeasons {
		n, ok := v.(float64)
		if !ok || n != math.Trunc(n) || n < 0 || n > 9999 {
			return nil, nil, failure{"seasons are season numbers, like [1, 2]"}
		}
		seasons = append(seasons, int(n))
	}
	slices.Sort(seasons)
	seasons = slices.Compact(seasons)
	by := map[int][]int{}
	for _, v := range rawEpisodes {
		s, _ := v.(string)
		m := episodeCode.FindStringSubmatch(strings.TrimSpace(s))
		if m == nil {
			return nil, nil, failure{`episodes are written like "S01E02"`}
		}
		season, _ := strconv.Atoi(m[1])
		episode, _ := strconv.Atoi(m[2])
		if episode < 1 {
			return nil, nil, failure{"episode numbers start at 1"}
		}
		if !slices.Contains(seasons, season) {
			by[season] = append(by[season], episode)
		}
	}
	var episodes []domain.AskEpisodes
	for season, eps := range by {
		slices.Sort(eps)
		episodes = append(episodes, domain.AskEpisodes{Season: season, Episodes: slices.Compact(eps)})
	}
	slices.SortFunc(episodes, func(a, b domain.AskEpisodes) int { return a.Season - b.Season })
	return seasons, episodes, nil
}

// partCodes writes a choice as "S01 · S02E03", the same in every language;
// "" is the whole show.
func partCodes(seasons []int, episodes []domain.AskEpisodes) string {
	var out []string
	for _, n := range seasons {
		out = append(out, fmt.Sprintf("S%02d", n))
	}
	for _, e := range episodes {
		for _, n := range e.Episodes {
			out = append(out, fmt.Sprintf("S%02dE%02d", e.Season, n))
		}
	}
	return strings.Join(out, " · ")
}
