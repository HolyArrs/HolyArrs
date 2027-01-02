package ai

import (
	"slices"
	"strings"
)

// decisionParts names what of the title a choice covers, so the person does
// not take one episode for the whole show: the episode or tracks, or a movie's
// Version when it has several.
func decisionParts(slot map[string]any, pack bool) string {
	if slot["kind"] == "movie" {
		if n, _ := slot["versions"].(float64); n > 1 {
			v, _ := slot["version"].(string)
			return v
		}
		return ""
	}
	var out []string
	if album, _ := slot["album"].(string); album != "" {
		out = append(out, album)
	}
	if pack {
		// Only the ones of the pack that wait for a decision too.
		waiting, _ := slot["pack_slot_ids"].([]any)
		for _, e := range rows(slot, "pack") {
			if l, _ := e["label"].(string); l != "" && slices.Contains(waiting, e["slot_id"]) {
				out = append(out, l)
			}
		}
	} else if e, _ := slot["episode"].(map[string]any); e != nil {
		if l, _ := e["label"].(string); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, " · ")
}
