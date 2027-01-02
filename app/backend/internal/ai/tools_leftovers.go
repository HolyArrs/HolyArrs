package ai

import (
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

const (
	// matchesMax caps the files of one match_leftovers call, so the person
	// can read all of them before approving.
	matchesMax = 50
	// matchEpisodesMax is how many episodes the match route takes for one file.
	matchEpisodesMax = 20
)

// leftoverTools list a show's leftover files and match them to episodes.
func leftoverTools() []toolSpec {
	off := needPerm(webserver.PermManageLibrary, partOff(parts.Shows, "TV shows is off"))
	return []toolSpec{
		{name: "list_leftovers", title: "List a show's leftover files", about: "List the video files in a show's folder that fill no episode, why, and the episodes their names give, if any. Files the person chose to leave alone are not listed. The show's id comes from list_library. Read only.",
			schema: object(map[string]any{"show_id": intProp("The show's id."), "page": pageProp}, "show_id"),
			off:    off, run: toolListLeftovers, long: true, outside: outside{names: []string{"items.file"}}},
		{name: "match_leftovers", title: "Match leftover files", action: true,
			about: "Match a show's leftover files to its episodes. Compare the names from list_leftovers with list_episodes (missing true), and leave a file out when its name does not say which episode it is. Files stay where they are on disk, and an episode that has a file is refused. The first call returns a summary and a confirm_token; call again with the token after the person approves it at the approve_at link.",
			schema: object(map[string]any{"show_id": intProp("The show's id."),
				"matches": map[string]any{"type": "array", "minItems": 1, "maxItems": matchesMax, "description": "The files to match, each one once.",
					"items": object(map[string]any{
						"file_id":  intProp("The file_id from list_leftovers."),
						"episodes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": matchEpisodesMax, "description": "The episodes the file holds, like [\"S01E01\"]. Season 0 is the specials."},
					}, "file_id", "episodes")},
				"confirm_token": tokProp}, "show_id", "matches"),
			off: off, run: toolMatchLeftovers, long: true, outside: outside{names: []string{"matches.file"}}},
	}
}

// showLeftovers is the show an AI app named and its leftover files, without
// the ones the person chose to leave alone.
func (h *Handlers) showLeftovers(r *http.Request, who webserver.Caller, args map[string]any) (map[string]any, []map[string]any, error) {
	id := num(args, "show_id")
	if id <= 0 {
		return nil, nil, failure{"send show_id, the id of a show from list_library"}
	}
	v, err := h.read(r, who, fmt.Sprintf("/api/v1/titles/%d", id))
	if err != nil {
		return nil, nil, err
	}
	show, _ := v.(map[string]any)
	if show["kind"] != "show" {
		return nil, nil, failure{"that id is not a show"}
	}
	if v, err = h.read(r, who, fmt.Sprintf("/api/v1/titles/%d/leftovers?brief=1", id)); err != nil {
		return nil, nil, err
	}
	files := slices.DeleteFunc(rows(v, "leftovers"), func(f map[string]any) bool { return f["dismissed"] == true })
	return show, files, nil
}

func toolListLeftovers(h *Handlers, r *http.Request, who webserver.Caller, args map[string]any) (any, error) {
	_, files, err := h.showLeftovers(r, who, args)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, f := range files {
		item := pick(f, "file_id", "size", "resolution", "reason", "dropped_season")
		// The path inside the Library folder, never the full one: the folder
		// often says what the file name does not.
		item["file"] = f["relative_path"]
		if g, _ := f["guess"].(map[string]any); g != nil {
			season, _ := g["season"].(float64)
			codes := []any{}
			eps, _ := g["episodes"].([]any)
			for _, e := range eps {
				n, _ := e.(float64)
				codes = append(codes, fmt.Sprintf("S%02dE%02d", int(season), int(n)))
			}
			item["guess"] = codes
		}
		out = append(out, item)
	}
	return paged(out, args), nil
}

// leftoverMatch is one file and the episodes an AI app picked for it.
type leftoverMatch struct {
	file     int64
	episodes [][2]int // season and number
}

func leftoverMatches(args map[string]any) ([]leftoverMatch, error) {
	list, _ := args["matches"].([]any)
	if len(list) == 0 || len(list) > matchesMax {
		return nil, failure{fmt.Sprintf(`send matches, 1 to %d files like {"file_id": 12, "episodes": ["S01E01"]}`, matchesMax)}
	}
	var out []leftoverMatch
	seen := map[int64]bool{}
	for _, x := range list {
		m, _ := x.(map[string]any)
		id, _ := m["file_id"].(float64)
		if id < 1 || id != math.Trunc(id) {
			return nil, failure{"each match needs a file_id from list_leftovers"}
		}
		one := leftoverMatch{file: int64(id)}
		if seen[one.file] {
			return nil, failure{fmt.Sprintf("file %d is there twice; send each file once, with all its episodes", one.file)}
		}
		seen[one.file] = true
		codes, _ := m["episodes"].([]any)
		if len(codes) == 0 || len(codes) > matchEpisodesMax {
			return nil, failure{fmt.Sprintf("file %d needs 1 to %d episodes", one.file, matchEpisodesMax)}
		}
		for _, c := range codes {
			s, _ := c.(string)
			p := episodeCode.FindStringSubmatch(strings.TrimSpace(s))
			if p == nil {
				return nil, failure{`episodes are written like "S01E02"`}
			}
			season, _ := strconv.Atoi(p[1])
			episode, _ := strconv.Atoi(p[2])
			if !slices.Contains(one.episodes, [2]int{season, episode}) {
				one.episodes = append(one.episodes, [2]int{season, episode})
			}
		}
		out = append(out, one)
	}
	return out, nil
}

// toolMatchLeftovers matches leftover files to episodes, in the same two calls
// as ask_for_title. What can't work is refused before the person is asked.
func toolMatchLeftovers(h *Handlers, r *http.Request, who webserver.Caller, args map[string]any) (any, error) {
	picked, err := leftoverMatches(args)
	if err != nil {
		return nil, err
	}
	show, files, err := h.showLeftovers(r, who, args)
	if err != nil {
		return nil, err
	}
	id := num(args, "show_id")
	route := fmt.Sprintf("/api/v1/titles/%d/leftovers/match", id)
	// Said now, not after the person went to approve it.
	if why := refused(who, http.MethodPost, route); why != "" {
		return nil, failure{why}
	}
	v, err := h.read(r, who, fmt.Sprintf("/api/v1/titles/%d/episodes", id))
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, f := range files {
		n, _ := f["file_id"].(float64)
		names[int64(n)], _ = f["relative_path"].(string)
	}
	episodes := episodesByNumber(v)
	type line struct{ file, to string }
	var lines []line
	var items []map[string]any
	var bound []string
	taken := map[[2]int]int{}
	for _, m := range picked {
		name, ok := names[m.file]
		if !ok {
			return nil, failure{fmt.Sprintf("file %d is not a leftover file of this show", m.file)}
		}
		var ids []any
		var to []string
		for _, n := range m.episodes {
			code := fmt.Sprintf("S%02dE%02d", n[0], n[1])
			e := episodes[n]
			if e == nil {
				return nil, failure{"the show has no episode " + code}
			}
			free := room(e)
			if free == 0 {
				return nil, failure{code + " already has a file; leave it out"}
			}
			if taken[n]++; taken[n] > free {
				return nil, failure{"more than one file is matched to " + code + "; pick one"}
			}
			ids = append(ids, e["id"])
			title, _ := e["name"].(string)
			to = append(to, strings.TrimSpace(code+" "+title))
		}
		lines = append(lines, line{visible(name), visible(strings.Join(to, ", "))})
		items = append(items, map[string]any{"file_id": m.file, "episode_ids": ids})
		bound = append(bound, fmt.Sprintf("%d=%v", m.file, ids))
	}
	// Built anew each time: the approve page keeps one list while the answer's
	// own is cleaned and marked.
	shown := func() []any {
		out := []any{}
		for _, l := range lines {
			out = append(out, map[string]any{"file": l.file, "to": l.to})
		}
		return out
	}
	title, _ := show["name"].(string)
	summary := map[string]any{"show_id": id, "title": title, "matches": shown(),
		"will_do": fmt.Sprintf("Match %d leftover files of %s to episodes. The files stay where they are.", len(lines), title)}
	if show["year"] != nil {
		summary["year"] = show["year"]
	}
	// Set here, never taken from the app: the token binds the show and the
	// exact episodes, even if the show is renumbered meanwhile.
	args["choice"] = fmt.Sprintf("%d: %s", id, strings.Join(bound, "; "))
	out, goAhead, err := h.confirmStep(r, who, "match_leftovers", args, summary)
	delete(args, "choice")
	if err != nil {
		return nil, err
	}
	if !goAhead {
		out["matches"] = shown()
		return out, nil
	}
	args["title"] = title
	code, v := h.call(r, who, webserver.ScopeWrite, http.MethodPost, route, map[string]any{"items": items})
	matched, why := 0, []string{}
	for _, one := range rows(v, "results") {
		if one["linked"] == true {
			matched++
		} else if s, _ := one["refused"].(string); s != "" && !slices.Contains(why, s) {
			why = append(why, s)
		}
	}
	if code == http.StatusOK && matched == 0 {
		// Nothing changed, so History must not say it did.
		code, v = http.StatusConflict, map[string]any{"error": "no file was matched: " + strings.ReplaceAll(strings.Join(why, ", "), "_", " ")}
	}
	return h.acted(r, who, "match_leftovers", args, "ai_match_made", fmt.Sprintf("matched %d leftover files of", matched), code, v)
}

// episodesByNumber is the show's listed episodes by season and number. An
// episode the show's chosen order leaves out keeps other numbers, so it only
// counts where no episode of the order has them.
func episodesByNumber(v any) map[[2]int]map[string]any {
	out := map[[2]int]map[string]any{}
	for _, e := range rows(v, "episodes") {
		if e["dropped"] == true {
			continue
		}
		season, _ := e["season"].(float64)
		episode, _ := e["episode"].(float64)
		n := [2]int{int(season), int(episode)}
		if out[n] == nil || out[n]["outside_order"] == true {
			out[n] = e
		}
	}
	return out
}

// room is how many files the episode can still take: one in each Version
// that has none. A file found missing fills nothing.
func room(e map[string]any) int {
	n := 0
	for _, s := range rows(e, "slots") {
		if s["file_id"] == nil || s["file_missing"] == true {
			n++
		}
	}
	return n
}
