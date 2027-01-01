package arrapi

import (
	"net/http"
)

// hookEvents lists the event switches of one side's webhook record.
func hookEvents(side string) []string {
	events := []string{"onGrab", "onDownload", "onUpgrade", "onRename", "onHealthIssue", "onHealthRestored", "onApplicationUpdate", "onManualInteractionRequired"}
	if side == "sonarr" {
		events = append(events, "onImportComplete", "onSeriesAdd", "onSeriesDelete", "onEpisodeFileDelete", "onEpisodeFileDeleteForUpgrade")
	} else {
		events = append(events, "onMovieAdded", "onMovieDelete", "onMovieFileDelete", "onMovieFileDeleteForUpgrade")
	}
	return events
}

// hookSupports reports whether HolyArrs sends an event to a hook. Every
// event is sent except application updates (HolyArrs is updated with its
// image) and import complete (each file is its own import event).
func hookSupports(event string) bool {
	return event != "onApplicationUpdate" && event != "onImportComplete"
}

// hookSupportKey is the capability flag the old apps read before they
// switch an event on.
func hookSupportKey(event string) string { return "supportsO" + event[1:] }

// hookSchema answers the one kind of record HolyArrs keeps, the webhook,
// in the shape the old apps list their notification kinds. Phone apps
// such as Helmarr read it before they add their own webhook. Every event
// switch is there, with whether HolyArrs sends it.
func (h *handler) hookSchema(w http.ResponseWriter, r *http.Request) {
	m := map[string]any{
		"name": "", "implementation": "Webhook", "implementationName": "Webhook", "configContract": "WebhookSettings",
		"infoLink": "https://github.com/HolyArrs/HolyArrs", "includeHealthWarnings": false, "tags": []int64{}, "presets": []any{},
		"fields": []map[string]any{
			{"order": 0, "name": "url", "label": "Webhook URL", "type": "url", "advanced": false, "privacy": "normal", "isFloat": false},
			{"order": 1, "name": "method", "label": "Method", "helpText": "Which HTTP method to use submit to the Webservice", "value": 1, "type": "select", "advanced": false,
				"selectOptions": []map[string]any{{"value": 1, "name": "POST", "order": 1, "dividerAfter": false}, {"value": 2, "name": "PUT", "order": 2, "dividerAfter": false}},
				"privacy":       "normal", "isFloat": false},
			{"order": 2, "name": "username", "label": "Username", "type": "textbox", "advanced": false, "privacy": "userName", "isFloat": false},
			{"order": 3, "name": "password", "label": "Password", "type": "password", "advanced": false, "privacy": "password", "isFloat": false},
			{"order": 4, "name": "headers", "label": "Headers", "value": []any{}, "type": "keyValueList", "advanced": true, "privacy": "normal", "isFloat": false},
		},
	}
	for _, e := range hookEvents(h.side) {
		m[e] = false
		m[hookSupportKey(e)] = hookSupports(e)
	}
	writeJSON(w, http.StatusOK, []map[string]any{m})
}
