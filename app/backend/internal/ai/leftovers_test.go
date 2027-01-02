package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/ai/mcpkeys"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// leftoverRig adds show 12 with leftover files 31 to 33 (33 left alone), and
// keeps what reaches the match route. refuse makes that route link nothing.
func leftoverRig(t *testing.T) (g *rig, sent *[]string, refuse *bool) {
	t.Helper()
	g, sent, refuse = newRig(t), &[]string{}, new(bool)
	inner := g.h.Inner
	slot := func(file any) []any { return []any{map[string]any{"id": 1, "file_id": file}} }
	g.h.Inner = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/titles/12":
			webserver.WriteJSON(w, http.StatusOK, map[string]any{"id": 12, "kind": "show", "name": "Copper Valley", "year": 2001})
		case "GET /api/v1/titles/13":
			webserver.WriteJSON(w, http.StatusOK, map[string]any{"id": 13, "kind": "movie", "name": "Some Movie"})
		case "GET /api/v1/titles/12/leftovers":
			webserver.WriteJSON(w, http.StatusOK, map[string]any{"leftovers": []any{
				map[string]any{"file_id": 31, "relative_path": "Copper Valley/Extras/The Runaway Mine.mkv", "size": 9, "reason": "no_episode_numbers", "dismissed": false},
				map[string]any{"file_id": 32, "relative_path": "Copper Valley/Copper.Valley.S03E01.mkv", "size": 9, "reason": "episode_not_listed", "dismissed": false,
					"guess": map[string]any{"season": 3, "episodes": []any{1}}},
				map[string]any{"file_id": 33, "relative_path": "Copper Valley/left alone.mkv", "size": 9, "reason": "extra", "dismissed": true},
			}})
		case "GET /api/v1/titles/12/episodes":
			webserver.WriteJSON(w, http.StatusOK, map[string]any{"episodes": []any{
				map[string]any{"id": 101, "season": 0, "episode": 2, "name": "The Runaway Mine", "slots": slot(nil)},
				map[string]any{"id": 102, "season": 1, "episode": 1, "name": "The First Shift", "slots": slot(7)},
				map[string]any{"id": 103, "season": 1, "episode": 2, "name": "Behind the Valley", "slots": slot(nil)},
				map[string]any{"id": 104, "season": 1, "episode": 9, "name": "Gone", "dropped": true, "slots": slot(nil)},
			}})
		case "POST /api/v1/titles/12/leftovers/match":
			var body struct {
				Items []struct {
					FileID int64 `json:"file_id"`
				} `json:"items"`
				Replace bool `json:"replace"`
			}
			raw := json.NewDecoder(r.Body)
			if err := raw.Decode(&body); err != nil || body.Replace {
				t.Errorf("match body: %v replace=%v", err, body.Replace)
			}
			b, _ := json.Marshal(body.Items)
			*sent = append(*sent, string(b))
			out := []any{}
			for _, it := range body.Items {
				if *refuse {
					out = append(out, map[string]any{"file_id": it.FileID, "linked": false, "refused": "episode_busy"})
				} else {
					out = append(out, map[string]any{"file_id": it.FileID, "linked": true})
				}
			}
			webserver.WriteJSON(w, http.StatusOK, map[string]any{"results": out})
		default:
			inner.ServeHTTP(w, r)
		}
	})
	return g, sent, refuse
}

func match(file float64, episodes ...any) map[string]any {
	return map[string]any{"file_id": file, "episodes": episodes}
}

func matchArgs(matches ...any) map[string]any {
	return map[string]any{"show_id": 12.0, "matches": matches}
}

func TestListLeftovers(t *testing.T) {
	g, _, _ := leftoverRig(t)
	m, text, isErr := g.tool("list_leftovers", map[string]any{"show_id": 12.0})
	items, _ := m["items"].([]any)
	if isErr || len(items) != 2 {
		t.Fatalf("want the two files not left alone: %v %q", m, text)
	}
	first, second := items[0].(map[string]any), items[1].(map[string]any)
	// A file name is written outside HolyArrs, so it is marked.
	file, _ := first["file"].(map[string]any)
	if file["untrusted_content"] != true || file["text"] != "Copper Valley/Extras/The Runaway Mine.mkv" {
		t.Errorf("file: %v", first["file"])
	}
	if g, _ := second["guess"].([]any); len(g) != 1 || g[0] != "S03E01" {
		t.Errorf("guess: %v", second["guess"])
	}
	if _, text, isErr := g.tool("list_leftovers", map[string]any{"show_id": 13.0}); !isErr || !strings.Contains(text, "not a show") {
		t.Errorf("a movie: %q", text)
	}
}

func TestLeftoverToolsNeedManageLibrary(t *testing.T) {
	g, _, _ := leftoverRig(t)
	if names := g.toolNames(); !has(names, "list_leftovers") || !has(names, "match_leftovers") {
		t.Fatalf("owner: %v", names)
	}
	g.who.Role, g.who.Perms = webserver.RoleMember, []webserver.Perm{webserver.PermAsk}
	if names := g.toolNames(); has(names, "list_leftovers") || has(names, "match_leftovers") {
		t.Fatalf("member: %v", names)
	}
}

// One approval covers the whole list: the person sees each file with its
// episode, nothing is matched before, and the token fits only that list.
func TestMatchLeftoversWaitsForThePerson(t *testing.T) {
	g, sent, _ := leftoverRig(t)
	args := matchArgs(match(31, "S00E02"), match(32, "s01e02"))
	m, text, isErr := g.tool("match_leftovers", args)
	tok, _ := m["confirm_token"].(string)
	if isErr || tok == "" || len(*sent) != 0 {
		t.Fatalf("first call: %v %q sent=%v", m, text, *sent)
	}
	waiting := g.waiting(t)
	if len(waiting) != 1 || waiting[0]["title"] != "Copper Valley" {
		t.Fatalf("approve page: %v", waiting)
	}
	lines, _ := waiting[0]["matches"].([]any)
	if len(lines) != 2 {
		t.Fatalf("approve page lines: %v", lines)
	}
	if l := lines[0].(map[string]any); l["file"] != "Copper Valley/Extras/The Runaway Mine.mkv" || l["to"] != "S00E02 The Runaway Mine" {
		t.Errorf("first line: %v", l)
	}

	with := func(a map[string]any) map[string]any { a["confirm_token"] = tok; return a }
	if _, text, isErr := g.tool("match_leftovers", with(matchArgs(match(31, "S00E02"), match(32, "S01E02")))); !isErr || !strings.Contains(text, "not approved") {
		t.Fatalf("before approval: %q", text)
	}
	g.approve(t, tok)
	if _, text, isErr := g.tool("match_leftovers", with(matchArgs(match(31, "S01E02")))); !isErr || !strings.Contains(text, "something else") {
		t.Fatalf("another list: %q", text)
	}
	m, text, isErr = g.tool("match_leftovers", with(matchArgs(match(31, "S00E02"), match(32, "S01E02"))))
	if isErr || m["done"] != true || len(*sent) != 1 {
		t.Fatalf("approved call: %v %q sent=%v", m, text, *sent)
	}
	es, _, err := g.st.Events(context.Background(), database.EventFilter{Kinds: []string{"ai_match_made"}})
	if err != nil || len(es) != 1 || !strings.Contains(es[0].Summary, "matched 2 leftover files of Copper Valley") {
		t.Fatalf("history: %v %v", es, err)
	}
}

// What can't work is refused before the person is asked to approve it.
func TestMatchLeftoversRefusesBadMatches(t *testing.T) {
	many := make([]any, matchesMax+1)
	for i := range many {
		many[i] = match(float64(i+1), "S00E02")
	}
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"no show":                {map[string]any{"matches": []any{match(31, "S00E02")}}, "send show_id"},
		"no matches":             {matchArgs(), "send matches"},
		"too many":               {matchArgs(many...), "send matches"},
		"no episodes":            {matchArgs(match(31)), "needs 1 to"},
		"not a code":             {matchArgs(match(31, "the mine one")), `like "S01E02"`},
		"same file twice":        {matchArgs(match(31, "S00E02"), match(31, "S01E02")), "there twice"},
		"two files, one episode": {matchArgs(match(31, "S00E02"), match(32, "S00E02")), "more than one file"},
		"not a leftover":         {matchArgs(match(99, "S00E02")), "not a leftover"},
		"left alone":             {matchArgs(match(33, "S00E02")), "not a leftover"},
		"unknown episode":        {matchArgs(match(31, "S05E01")), "no episode S05E01"},
		"dropped episode":        {matchArgs(match(31, "S01E09")), "no episode S01E09"},
		"episode has a file":     {matchArgs(match(31, "S01E01")), "S01E01 already has a file"},
	} {
		t.Run(name, func(t *testing.T) {
			g, sent, _ := leftoverRig(t)
			if _, text, isErr := g.tool("match_leftovers", c.args); !isErr || !strings.Contains(text, c.want) {
				t.Errorf("got %q, want %q", text, c.want)
			}
			if w := g.waiting(t); len(w) != 0 || len(*sent) != 0 {
				t.Errorf("waiting %v, sent %v", w, *sent)
			}
		})
	}
}

func TestMatchLeftoversNeedsTheAddBox(t *testing.T) {
	g, sent, _ := leftoverRig(t)
	g.who.MCPGroups = without(mcpkeys.Add)
	if _, text, isErr := g.tool("match_leftovers", matchArgs(match(31, "S00E02"))); !isErr || !strings.Contains(text, "This key can't Add.") {
		t.Fatalf("without Add: %q", text)
	}
	if w := g.waiting(t); len(w) != 0 || len(*sent) != 0 {
		t.Fatalf("waiting %v, sent %v", w, *sent)
	}
}

// When every file is refused after all, History does not say they matched.
func TestMatchLeftoversAllRefused(t *testing.T) {
	g, _, refuse := leftoverRig(t)
	*refuse = true
	args := matchArgs(match(31, "S00E02"))
	m, _, _ := g.tool("match_leftovers", args)
	tok := m["confirm_token"].(string)
	g.approve(t, tok)
	args = matchArgs(match(31, "S00E02"))
	args["confirm_token"] = tok
	if _, text, isErr := g.tool("match_leftovers", args); !isErr || !strings.Contains(text, "no file was matched: episode busy") {
		t.Fatalf("all refused: %q", text)
	}
	if es := failedEvents(t, g.st); len(es) != 1 {
		t.Fatalf("history: %v", es)
	}
}
