package ai

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// recentFailures is how many of a Source's failed calls list_sources shows.
const recentFailures = 5

// The outside text in each read tool's answer.
var (
	downloadsOutside = outside{
		names: []string{"downloads.name", "downloads.tags", "downloads.category", "downloads.tracker"},
		lines: []string{"downloads.text", "downloads.refused_why"},
	}
	decisionOutside = outside{names: []string{"items.release_name"}, lines: []string{"items.reason"}}
	detailOutside   = outside{
		names:  []string{"download.name", "download.tags", "download.category", "download.tracker"},
		lines:  []string{"download.text", "download.refused_why", "log.summary"},
		errors: []string{"torrent_error"},
	}
	healthOutside = outside{errors: []string{"states.reason", "checks.message", "downloaders.error"}}
)

// toolDownloadDetail is one download's row from the Downloads screen, with
// the Info and Log its details pane shows.
func toolDownloadDetail(h *Handlers, r *http.Request, who webserver.Caller, args map[string]any) (any, error) {
	id := num(args, "id")
	if id <= 0 {
		return nil, failure{"send id, the number of a download from downloads"}
	}
	// The REST read scope does not reach this route, and widening it would
	// hand it to every read key. This one fixed GET goes through; the key's
	// See box and the person's permission still apply.
	code, v := h.call(r, who, webserver.ScopeAdmin, http.MethodGet, fmt.Sprintf("/api/v1/downloads/%d/detail", id), nil)
	if code != http.StatusOK {
		return nil, failure{routeError(code, v)}
	}
	out, ok := v.(map[string]any)
	if !ok {
		return v, nil
	}
	view, err := h.read(r, who, "/api/v1/downloads/view")
	if err != nil {
		return nil, err
	}
	// An old download may be past the screen's list; its detail still answers.
	all := rows(view, "downloads")
	if i := slices.IndexFunc(all, func(row map[string]any) bool { n, _ := row["id"].(float64); return int64(n) == id }); i >= 0 {
		out["download"] = all[i]
	} else if len(who.HiddenParts) > 0 {
		// The screen leaves a hidden part's downloads out; so does this.
		return nil, failure{"no such download"}
	}
	return out, nil
}

// toolListSources is each Source's health and recent failures. Its
// addresses, keys and proxy stay out.
func toolListSources(h *Handlers, r *http.Request, who webserver.Caller, _ map[string]any) (any, error) {
	v, err := h.read(r, who, "/api/v1/sources")
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, s := range rows(v, "sources") {
		item := pick(s, "id", "name", "protocol", "format", "state", "health", "summary")
		sum, _ := s["summary"].(map[string]any)
		if n, _ := sum["failures_24h"].(float64); n > 0 {
			st, err := h.read(r, who, fmt.Sprintf("/api/v1/sources/%v/stats", s["id"]))
			if err != nil {
				return nil, err
			}
			failed := []any{}
			for _, c := range rows(st, "recent") {
				if c["ok"] == false && len(failed) < recentFailures {
					failed = append(failed, pick(c, "at", "op", "error_kind"))
				}
			}
			item["recent_failures"] = failed
		}
		out = append(out, item)
	}
	return map[string]any{"sources": out}, nil
}

// toolHealth is the parts' states, with the metadata server's.
func toolHealth(h *Handlers, r *http.Request, who webserver.Caller, args map[string]any) (any, error) {
	v, err := h.read(r, who, "/api/v1/health/states")
	out, ok := v.(map[string]any)
	if err != nil || !ok {
		return v, err
	}
	if m, err := h.read(r, who, "/api/v1/metadata/health"); err == nil {
		out["metadata_server"] = m
	}
	if args["detail"] == true {
		if err := healthDetail(h, r, who, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// healthDetail adds what the Health page shows: each check, each Downloader
// and each Library folder's disk.
func healthDetail(h *Handlers, r *http.Request, who webserver.Caller, out map[string]any) error {
	checks, err := h.read(r, who, "/api/v1/health/checks")
	if err != nil {
		return err
	}
	list := []any{}
	for _, c := range rows(checks, "checks") {
		list = append(list, pick(c, "kind", "subject", "state", "message", "since"))
	}
	out["checks"] = list

	clients, err := h.read(r, who, "/api/v1/downloads/clients")
	if err != nil {
		return err
	}
	list = []any{}
	for _, c := range rows(clients, "clients") {
		item := pick(c, "id", "name", "kind", "protocol", "error")
		item["reachable"] = item["error"] == nil
		if s, ok := c["status"].(map[string]any); ok {
			for k, v := range pick(s, "paused", "speed", "up_speed", "free_space", "connection") {
				item[k] = v
			}
		}
		list = append(list, item)
	}
	out["downloaders"] = list

	disks, err := h.read(r, who, "/api/v1/health/disks")
	if err != nil {
		return err
	}
	list = []any{}
	for _, d := range rows(disks, "disks") {
		list = append(list, pick(d, "label", "kind", "free_bytes", "total_bytes", "full_on"))
	}
	out["library_disks"] = list
	return nil
}
