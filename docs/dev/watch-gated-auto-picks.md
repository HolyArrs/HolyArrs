# Watch-gated auto-picks (design spec)

Status: Draft proposal

## Why

HolyArrs already combines per-member watch history from Plex, Silo, Jellyfin, Emby, Kodi, Trakt, and Simkl (`internal/mediaservers`), builds daily personalized Explore rows (`internal/suggest`, `internal/discover`), and handles automated requests with approval gates and blocklists (`internal/requests/outside_lists_requests.go`).

What is missing for households moving off SuggestArr is a small, optional scheduled job that turns the top personalized picks into requests **only when someone has actually watched something new** since the last run.

## Goals

- Opt-in per member (off by default).
- Reuse HolyArrs' existing recommendation pool (`suggest.Build` / `Explore.Page`), watch state (`mediaservers`), and request path (`requests/outside_lists_requests.go` patterns) with no new external services or LLM dependency.
- Prevent runaway backlogs: require at least one new completed watch event across linked media servers (Plex, Silo, etc.) since the member's last auto-pick run before submitting anything.
- Respect every existing safety guard: `never_add`, `hidden` (title/genre), `asks.state = 'turned_down'`, already owned/requested titles, Kid age ratings, weekly ask limits, and per-member auto-approve switches.
- For TV shows, default to un-kept / first season only (matching `ask_shows.go`).

## Non-goals

- Replacing Explore rows or adding an LLM caller inside HolyArrs.
- Adding thumbs-up/down onboarding or recap pages in the first slice.
- Changing watch-history sync behavior across media servers.

## Proposed design

### 1. Settings (per member, opt-in)

Minimal config fields (storage via migration after checking the active release branch):

- `enabled` (bool, default `false`)
- `max_per_run` (int, default `2`, capped small)
- `kinds` (`movie`, `show`, or `both`)
- `min_rating` (float, e.g. `7.0`) and `min_votes` (int, e.g. `100`)
- `first_season_only` (bool, default `true`)
- `require_new_watch` (bool, default `true`)
- `schedule` (cron/interval, default daily)
- `last_watch_at` / `last_run_at` (RFC3339 timestamps; persisted so restarts preserve the gate)

### 2. Candidate selection

1. Check the watch gate: query the member's latest completed watch timestamp across all linked media servers. If `require_new_watch` is true and no play is newer than `last_watch_at`, skip and record a skip reason in run history.
2. Read the member's current `top_picks` row from `Explore.Page` (built by `suggest.Build`). Do not trigger extra external API sweeps just for this job.
3. Filter out:
   - owned or already-requested titles
   - `never_add`, member/household `hidden`, and `turned_down` asks
   - titles below `min_rating` / `min_votes`
   - titles that violate the member's Kid rating policy
4. Take up to `max_per_run` items and submit them via the standard request path (reusing the same `skipRequested` / `never_add` / auto-approve semantics used in `internal/requests/outside_lists_requests.go`).
5. Only advance `last_watch_at` when a run actually submits at least one item (or completes cleanly with zero eligible candidates); leave it untouched on transient errors.

### 3. Optional plugin hook / MCP tie-in (later slice)

Once the deterministic path works, an optional plugin or MCP tool could re-rank the candidate slice with an external/local LLM and attach a short "why" note to each ask. Keeping this out of core preserves zero external dependencies.

### 4. SQL, locking, and test plan

- Any new watch-gate query must be checked with `EXPLAIN QUERY PLAN` using the shared production SQL (no whole-table scans on large watch history tables; prefer an indexed lookup by `(user_id, watched_at DESC)` or existing index).
- Run `go test -race` on touched packages and register any new `jobs.Pool` in `internal/core/parts/table_screens.go` and `cmd/holyarrs/supervise_test.go`.
- Unit tests (red-green):
  - skips when no new watch occurred since `last_watch_at`
  - fires after a new Silo or Plex watch
  - honors `never_add`, `hidden`, `turned_down`, `min_rating`, `min_votes`, and `first_season_only`
  - preserves gate across restarts and does not advance on request failure
- Full shadow smoke sweep (`holyarrs-dev`) before moving out of draft.

## Open questions

1. Should this live inside `internal/requests` alongside `outside_lists.go`, or as its own small package/loop?
2. Should the watch gate key on **any** household member's new watch or strictly the opted-in member's own watch history?
3. When `require_new_watch` skips a run, should it surface in Activity / Health or stay quiet unless manually run?
