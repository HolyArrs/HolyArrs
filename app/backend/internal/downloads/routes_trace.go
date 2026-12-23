package downloads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles"
)

const (
	traceEventLimit = 100

	traceStateDone    = "done"
	traceStateBlocked = "blocked"
	traceStateWarn    = "warn"
	traceStatePending = "pending"

	traceStageRequest     = "request"
	traceStageSearch      = "search"
	traceStageScoring     = "scoring"
	traceStageDownload    = "download"
	traceStageImport      = "import"
	traceStageSubtitles   = "subtitles"
	traceStageMediaServer = "media_server"

	liveTitleDownloadSQL = `SELECT d.id, d.state, d.progress, COALESCE(d.state_reason, ''), COALESCE(p.paused_at, '')
		FROM slots s
		JOIN items i ON i.id = s.item_id
		JOIN downloads d ON d.id = s.active_download_id
		LEFT JOIN download_space_pauses p ON p.download_id = d.id
		WHERE i.title_id = ?
		ORDER BY d.id DESC
		LIMIT 1`

	liveSlotDownloadSQL = `SELECT d.id, d.state, d.progress, COALESCE(d.state_reason, ''), COALESCE(p.paused_at, '')
		FROM slots s
		JOIN items i ON i.id = s.item_id
		JOIN downloads d ON d.id = s.active_download_id
		LEFT JOIN download_space_pauses p ON p.download_id = d.id
		WHERE i.title_id = ? AND s.id = ?
		LIMIT 1`
)

// TraceVerdict names the stage that currently explains a title's state.
type TraceVerdict struct {
	Stage    string     `json:"stage"`
	Status   string     `json:"status"`
	Headline string     `json:"headline"`
	Since    *time.Time `json:"since,omitempty"`
}

// TraceAction is one follow-up action shown to admins in the trace sheet.
type TraceAction struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Kind    string `json:"kind"` // "search" or "link"
	Href    string `json:"href,omitempty"`
	Primary bool   `json:"primary,omitempty"`
}

// TraceStep is one stage in the ordered lifecycle view.
type TraceStep struct {
	Stage         string     `json:"stage"`
	State         string     `json:"state"`
	At            *time.Time `json:"at,omitempty"`
	Summary       string     `json:"summary"`
	Note          string     `json:"note,omitempty"`
	Sources       []any      `json:"sources,omitempty"`
	RejectSummary []any      `json:"reject_summary,omitempty"`
	Candidates    []any      `json:"candidates,omitempty"`
}

// TitleTrace is the read-only lifecycle summary for a title or single slot.
type TitleTrace struct {
	TitleID int64         `json:"title_id"`
	SlotID  int64         `json:"slot_id,omitempty"`
	Admin   bool          `json:"admin"`
	Verdict TraceVerdict  `json:"verdict"`
	Actions []TraceAction `json:"actions,omitempty"`
	Steps   []TraceStep   `json:"steps"`
}

type liveDownloadState struct {
	ID          int64
	State       string
	Progress    float64
	StateReason string
	PausedAt    *time.Time
}

// titleTrace returns a unified, plain-language timeline built from existing
// events and live download state. Owners and admins with settings permission
// receive source names, reject breakdowns, candidates, notes, and actions.
func (h *Handlers) titleTrace(w http.ResponseWriter, r *http.Request) {
	t, ok := h.TitleID(w, r)
	if !ok {
		return
	}
	var slotID int64
	if raw := r.URL.Query().Get("slot_id"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			webserver.Fail(w, http.StatusBadRequest, "choose a valid slot")
			return
		}
		slotID = v
	}
	filter := database.EventFilter{TitleID: t.ID, Limit: traceEventLimit}
	if slotID > 0 {
		filter.SlotIDs = []int64{slotID}
	}
	es, _, err := h.Store.Events(r.Context(), filter)
	if err != nil {
		webserver.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	live, err := loadLiveDownload(r.Context(), h.Store.Read(), t.ID, slotID)
	if err != nil {
		webserver.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	who, signed := webserver.From(r.Context())
	isAdmin := signed && who.Has(webserver.PermSettings)
	webserver.WriteJSON(w, http.StatusOK, buildTitleTraceWithLive(t.ID, slotID, es, live, isAdmin))
}

func loadLiveDownload(ctx context.Context, db *sql.DB, titleID, slotID int64) (*liveDownloadState, error) {
	var row *sql.Row
	if slotID > 0 {
		row = db.QueryRowContext(ctx, liveSlotDownloadSQL, titleID, slotID)
	} else {
		row = db.QueryRowContext(ctx, liveTitleDownloadSQL, titleID)
	}
	var st liveDownloadState
	var pausedRaw string
	if err := row.Scan(&st.ID, &st.State, &st.Progress, &st.StateReason, &pausedRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if pausedRaw != "" {
		if parsed, err := time.Parse(time.RFC3339, pausedRaw); err == nil {
			st.PausedAt = &parsed
		}
	}
	return &st, nil
}

func buildTitleTrace(titleID, slotID int64, es []database.Event, isAdmin bool) TitleTrace {
	return buildTitleTraceWithLive(titleID, slotID, es, nil, isAdmin)
}

func buildTitleTraceWithLive(titleID, slotID int64, es []database.Event, live *liveDownloadState, isAdmin bool) TitleTrace {
	latest := make(map[string]database.Event, 7)
	for _, e := range es {
		stage := traceStageForKind(e.Kind)
		if stage == "" {
			continue
		}
		if _, seen := latest[stage]; !seen {
			latest[stage] = e
		}
	}

	steps := []TraceStep{
		buildRequestStep(latest, isAdmin),
		buildSearchStep(latest, isAdmin),
		buildScoringStep(latest, isAdmin),
		buildDownloadStep(latest, live, isAdmin),
		buildImportStep(latest, isAdmin),
		buildSubtitlesStep(latest, isAdmin),
		buildMediaServerStep(latest, isAdmin),
	}

	verdict := buildTraceVerdict(steps)
	var actions []TraceAction
	if isAdmin {
		actions = buildTraceActions(verdict)
	}
	return TitleTrace{
		TitleID: titleID,
		SlotID:  slotID,
		Admin:   isAdmin,
		Verdict: verdict,
		Actions: actions,
		Steps:   steps,
	}
}

func traceStageForKind(kind string) string {
	switch kind {
	case domain.EventAskMade, domain.EventAskApproved, domain.EventAskTurnedDown, domain.EventTitleAdded, domain.EventGateOpened:
		return traceStageRequest
	case sources.EventSearchDone, sources.EventSearchFailed:
		return traceStageSearch
	case sources.EventReleaseChosen, sources.EventChosenByHand, sources.EventReleaseHeld, sources.EventReleaseTurnedDown:
		return traceStageScoring
	case domain.EventNeedsDecision, domain.EventFreeSpaceLow:
		return traceStageDownload
	case domain.EventAdopted, domain.EventFileMissing, domain.EventFileHeld:
		return traceStageImport
	case subtitles.EventSaved, subtitles.EventUpgraded, subtitles.EventNoneGood, subtitles.EventFailed, subtitles.EventSitePaused, subtitles.EventTurnedDown, subtitles.EventHeldWithVideo:
		return traceStageSubtitles
	case domain.EventMediaRefreshed, domain.EventMediaFailed:
		return traceStageMediaServer
	}
	if strings.HasPrefix(kind, "download_") {
		return traceStageDownload
	}
	if strings.HasPrefix(kind, "import_") {
		return traceStageImport
	}
	return ""
}

func stepTime(e database.Event) *time.Time {
	t := e.At
	return &t
}

func buildRequestStep(latest map[string]database.Event, isAdmin bool) TraceStep {
	e, ok := latest[traceStageRequest]
	if !ok {
		return TraceStep{Stage: traceStageRequest, State: traceStatePending, Summary: "No request recorded"}
	}
	state := traceStateDone
	summary := e.Summary
	if e.Kind == domain.EventAskTurnedDown {
		state = traceStateBlocked
		if !isAdmin {
			summary = "Request was turned down."
		}
	} else if !isAdmin || summary == "" {
		summary = "Requested and added"
	}
	return TraceStep{Stage: traceStageRequest, State: state, At: stepTime(e), Summary: summary}
}

func buildSearchStep(latest map[string]database.Event, isAdmin bool) TraceStep {
	e, ok := latest[traceStageSearch]
	if !ok {
		return TraceStep{Stage: traceStageSearch, State: traceStatePending, Summary: "Not searched yet"}
	}
	step := TraceStep{Stage: traceStageSearch, State: traceStateDone, At: stepTime(e)}
	if e.Kind == sources.EventSearchFailed {
		step.State = traceStateBlocked
		step.Summary = "Search failed"
		if isAdmin && e.Summary != "" {
			step.Summary = e.Summary
		}
	} else if n, has := e.Data["found"].(float64); has {
		if n == 0 {
			step.Summary = "No releases found"
		} else {
			step.Summary = strconv.Itoa(int(n)) + " releases found"
		}
	} else if isAdmin && e.Summary != "" {
		step.Summary = e.Summary
	} else {
		step.Summary = "Search finished"
	}
	if isAdmin {
		if list, has := e.Data["sources"].([]any); has && len(list) > 0 {
			step.Sources = list
		}
		if note, has := e.Data["sources_note"].(string); has && note != "" {
			step.Note = note
		}
	}
	return step
}

func buildScoringStep(latest map[string]database.Event, isAdmin bool) TraceStep {
	if e, ok := latest[traceStageScoring]; ok {
		switch e.Kind {
		case sources.EventReleaseChosen, sources.EventChosenByHand:
			sum := "Release picked"
			if isAdmin && e.Summary != "" {
				sum = e.Summary
			}
			return TraceStep{Stage: traceStageScoring, State: traceStateDone, At: stepTime(e), Summary: sum}
		case sources.EventReleaseHeld:
			sum := "Release is held for review"
			if isAdmin && e.Summary != "" {
				sum = e.Summary
			}
			return TraceStep{Stage: traceStageScoring, State: traceStateWarn, At: stepTime(e), Summary: sum}
		case sources.EventReleaseTurnedDown:
			sum := "Release was turned down"
			if isAdmin && e.Summary != "" {
				sum = e.Summary
			}
			return TraceStep{Stage: traceStageScoring, State: traceStateBlocked, At: stepTime(e), Summary: sum}
		}
	}
	if se, ok := latest[traceStageSearch]; ok && se.Kind == sources.EventSearchDone {
		if n, has := se.Data["found"].(float64); has && n > 0 {
			step := TraceStep{
				Stage:   traceStageScoring,
				State:   traceStateBlocked,
				At:      stepTime(se),
				Summary: "None of the found releases matched your rules",
			}
			if isAdmin {
				if rs, ok := se.Data["reject_summary"].([]any); ok && len(rs) > 0 {
					step.RejectSummary = rs
				}
				if cs, ok := se.Data["candidates"].([]any); ok && len(cs) > 0 {
					step.Candidates = cs
				}
			}
			return step
		}
	}
	return TraceStep{Stage: traceStageScoring, State: traceStatePending, Summary: "Waiting for search results"}
}

func buildDownloadStep(latest map[string]database.Event, live *liveDownloadState, isAdmin bool) TraceStep {
	if live != nil {
		if live.PausedAt != nil {
			step := TraceStep{
				Stage:   traceStageDownload,
				State:   traceStateBlocked,
				At:      live.PausedAt,
				Summary: "Paused due to low free disk space",
			}
			if isAdmin && live.StateReason != "" {
				step.Note = live.StateReason
			}
			return step
		}
		if live.State == "downloading" || live.State == "queued" || live.State == "sent" || live.State == "stalled" || live.State == "paused" {
			pct := int(live.Progress * 100)
			state := traceStateWarn
			sum := fmt.Sprintf("Download %s (%d%%)", live.State, pct)
			if live.State == "stalled" {
				sum = fmt.Sprintf("Download stalled (%d%%)", pct)
			} else if live.State == "paused" {
				sum = fmt.Sprintf("Download paused (%d%%)", pct)
			}
			step := TraceStep{Stage: traceStageDownload, State: state, Summary: sum}
			if isAdmin && live.StateReason != "" {
				step.Note = live.StateReason
			}
			return step
		}
	}

	e, ok := latest[traceStageDownload]
	if !ok {
		return TraceStep{Stage: traceStageDownload, State: traceStatePending, Summary: "Not sent yet"}
	}
	step := TraceStep{Stage: traceStageDownload, At: stepTime(e), State: traceStateDone}
	switch e.Kind {
	case domain.EventNeedsDecision:
		step.State = traceStateBlocked
		step.Summary = "Waiting for an admin to confirm the match"
		if isAdmin && e.Summary != "" {
			step.Note = e.Summary
		}
	case domain.EventFreeSpaceLow:
		step.State = traceStateBlocked
		step.Summary = "Paused due to low free disk space"
		if isAdmin && e.Summary != "" {
			step.Note = e.Summary
		}
	case "download_failed", "download_vanished", "download_shortcut":
		step.State = traceStateBlocked
		step.Summary = "Download did not finish"
		if isAdmin && e.Summary != "" {
			step.Note = e.Summary
		}
	default:
		if isAdmin && e.Summary != "" {
			step.Summary = e.Summary
		} else {
			step.Summary = "Download tracked"
		}
	}
	return step
}

func buildImportStep(latest map[string]database.Event, isAdmin bool) TraceStep {
	e, ok := latest[traceStageImport]
	if !ok {
		return TraceStep{Stage: traceStageImport, State: traceStatePending, Summary: "Waiting for download"}
	}
	step := TraceStep{Stage: traceStageImport, At: stepTime(e), State: traceStateDone}
	switch e.Kind {
	case domain.EventFileMissing:
		step.State = traceStateBlocked
		step.Summary = "Library file is missing"
	case domain.EventFileHeld:
		step.State = traceStateWarn
		step.Summary = "File is in the holding folder"
	default:
		if strings.Contains(e.Kind, "failed") || strings.Contains(e.Kind, "refused") {
			step.State = traceStateBlocked
			step.Summary = "Import did not complete"
		} else {
			step.Summary = "Added to library"
		}
	}
	if isAdmin && e.Summary != "" {
		if step.State == traceStateDone {
			step.Summary = e.Summary
		} else {
			step.Note = e.Summary
		}
	}
	return step
}

func buildSubtitlesStep(latest map[string]database.Event, isAdmin bool) TraceStep {
	e, ok := latest[traceStageSubtitles]
	if !ok {
		return TraceStep{Stage: traceStageSubtitles, State: traceStatePending, Summary: "No subtitle check yet"}
	}
	step := TraceStep{Stage: traceStageSubtitles, At: stepTime(e), State: traceStateDone}
	switch e.Kind {
	case subtitles.EventNoneGood, subtitles.EventSitePaused, subtitles.EventTurnedDown, subtitles.EventFailed:
		step.State = traceStateWarn
		step.Summary = "Matching subtitles not found yet"
		if isAdmin && e.Summary != "" {
			step.Note = e.Summary
		}
	default:
		if isAdmin && e.Summary != "" {
			step.Summary = e.Summary
		} else {
			step.Summary = "Subtitles ready"
		}
	}
	return step
}

func buildMediaServerStep(latest map[string]database.Event, isAdmin bool) TraceStep {
	e, ok := latest[traceStageMediaServer]
	if !ok {
		return TraceStep{Stage: traceStageMediaServer, State: traceStatePending, Summary: "Not notified yet"}
	}
	step := TraceStep{Stage: traceStageMediaServer, At: stepTime(e)}
	if e.Kind == domain.EventMediaFailed {
		step.State = traceStateWarn
		step.Summary = "Media server refresh failed"
		if isAdmin && e.Summary != "" {
			step.Note = e.Summary
		}
		return step
	}
	step.State = traceStateDone
	step.Summary = "Ready on media server"
	if isAdmin && e.Summary != "" {
		step.Summary = e.Summary
	}
	return step
}

func buildTraceVerdict(steps []TraceStep) TraceVerdict {
	for _, s := range steps {
		if s.State == traceStateBlocked {
			return TraceVerdict{Stage: s.Stage, Status: traceStateBlocked, Headline: s.Summary, Since: s.At}
		}
	}
	for _, s := range steps {
		if s.State == traceStateWarn {
			return TraceVerdict{Stage: s.Stage, Status: traceStateWarn, Headline: s.Summary, Since: s.At}
		}
	}
	for _, s := range steps {
		if s.State == traceStateDone {
			continue
		}
		return TraceVerdict{Stage: s.Stage, Status: traceStatePending, Headline: s.Summary}
	}
	last := steps[len(steps)-1]
	return TraceVerdict{Stage: last.Stage, Status: traceStateDone, Headline: "Landed and ready", Since: last.At}
}

func buildTraceActions(v TraceVerdict) []TraceAction {
	switch v.Stage {
	case traceStageScoring:
		return []TraceAction{
			{ID: "search_again", Label: "Search again now", Kind: "search", Primary: true},
			{ID: "edit_rules", Label: "Edit pick rules", Kind: "link", Href: "/settings/pick-rules"},
		}
	case traceStageSearch:
		return []TraceAction{
			{ID: "search_again", Label: "Search again now", Kind: "search", Primary: true},
			{ID: "open_sources", Label: "Open sources", Kind: "link", Href: "/settings/sources"},
		}
	case traceStageDownload:
		if strings.Contains(strings.ToLower(v.Headline), "disk space") {
			return []TraceAction{
				{ID: "open_storage", Label: "Open storage", Kind: "link", Href: "/settings/storage", Primary: true},
				{ID: "open_downloads", Label: "Open downloads", Kind: "link", Href: "/downloads"},
			}
		}
		return []TraceAction{
			{ID: "open_downloads", Label: "Open downloads", Kind: "link", Href: "/downloads", Primary: true},
			{ID: "search_again", Label: "Search again now", Kind: "search"},
		}
	case traceStageImport:
		return []TraceAction{
			{ID: "open_downloads", Label: "Open downloads", Kind: "link", Href: "/downloads", Primary: true},
		}
	case traceStageSubtitles:
		return []TraceAction{
			{ID: "open_subtitles", Label: "Open subtitle settings", Kind: "link", Href: "/settings/subtitles", Primary: true},
		}
	case traceStageMediaServer:
		return []TraceAction{
			{ID: "open_media_servers", Label: "Open media servers", Kind: "link", Href: "/settings/media-servers", Primary: true},
		}
	default:
		return []TraceAction{
			{ID: "search_again", Label: "Search again now", Kind: "search"},
		}
	}
}
