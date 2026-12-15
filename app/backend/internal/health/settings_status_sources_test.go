package health

import (
	"slices"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestSettingsStatusSourceWarnings(t *testing.T) {
	t.Parallel()
	a := SettingsStatus(StatusInput{Sources: []NamedState{{"Down", "unreachable"}, {"Slow", "rate_limited"}, {"Lan", "blocked"}, {"Guarded", "bot_check"}, {"Banned", "site_ban"}, {"Off", "disabled"}, {"Ok", "working"}},
		SourcesNear: []string{"The Source Ok is close to its search limit (8 of 10)"}, Now: time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)})
	want := []StatusItem{
		{"copies", "/settings/sources", "The Source Down is not answering", "error"},
		{"copies", "/settings/sources", "The Source Slow asked HolyArrs to slow down, so it waits a while", "warning"},
		{"copies", "/settings/sources", "The Source Lan is blocked from the local network", "warning"},
		{"copies", "/settings/sources", "The Source Guarded is behind a bot check HolyArrs cannot pass", "warning"},
		{"copies", "/settings/sources", "The site behind the Source Banned refuses HolyArrs's address", "warning"},
		{"copies", "/settings/sources", "The Source Ok is close to its search limit (8 of 10)", "warning"},
	}
	if !slices.Equal(a.Items, want) {
		t.Fatalf("got  %+v\nwant %+v", a.Items, want)
	}
}

// Titles no Source would search for because of tags get one warning on the Sources page.
func TestSettingsStatusStrandedTitles(t *testing.T) {
	t.Parallel()
	line := "2 titles have no Source that searches for them: every Source they could use has a tag they do not share, or their Pick rules leave the Source out"
	a := SettingsStatus(StatusInput{Sources: []NamedState{{"Toloka", "working"}}, SourcesStranded: line, Now: time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)})
	want := []StatusItem{{"copies", "/settings/sources", line, "warning"}}
	if !slices.Equal(a.Items, want) {
		t.Fatalf("got  %+v\nwant %+v", a.Items, want)
	}
	// With the Sources part off there are no Sources to read, and nothing is said.
	if a := SettingsStatus(StatusInput{SourcesStranded: line, Now: time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)}); slices.ContainsFunc(a.Items, func(i StatusItem) bool { return i.Text == line }) {
		t.Fatalf("said with no Sources: %+v", a.Items)
	}
}

// #2046: a Downloader that stalled and moved no byte since is a warning, not Working.
func TestSettingsStatusStalledDownloader(t *testing.T) {
	t.Parallel()
	a := SettingsStatus(StatusInput{Downloaders: []NamedState{{"Vpn", "stalled"}, {"Ok", "working"}}, Now: time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)})
	want := []StatusItem{{"copies", "/settings/downloaders", "The Downloader Vpn stalled and has not moved since", "warning"}}
	if !slices.Equal(a.Items, want) {
		t.Fatalf("got  %+v\nwant %+v", a.Items, want)
	}
}

func TestSettingsStatusSourceRecovery(t *testing.T) {
	w := newWorld(t)
	w.exec(t, `INSERT INTO sources (created_at, created_by, updated_at, updated_by, name, protocol, format, url, use_for, kinds, categories, limits, priority, state, pause_reason, extra)
		VALUES ('2026-10-01T00:00:00Z', '{}', '2026-10-01T00:00:00Z', '{}', 'Lab', 'torrent', 'torznab', 'http://x/api', '{}', '[]', '{}', '{}', 25, 'paused', 'down', '{}')`)
	if c := w.run(t)["source:1"]; c.State != Warning {
		t.Fatalf("expected saved failure, got %+v", c)
	}
	st := &StatusHandlers{Store: w.s, Engine: w.e}
	status := func() []StatusItem {
		t.Helper()
		in, err := st.statusInput(t.Context(), w.now)
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(SettingsStatus(in).Items, func(i StatusItem) bool { return i.Page != "/settings/sources" })
	}
	if got := status(); len(got) != 1 || got[0].Text != "The Source Lab is not answering" {
		t.Fatalf("active failure: %+v", got)
	}
	// The live read can precede the asynchronous update to the saved check.
	w.exec(t, "UPDATE sources SET state = 'enabled', pause_reason = NULL")
	if got := status(); len(got) != 2 || !strings.Contains(got[0].Text, "newest list") || !strings.Contains(got[1].Text, "automatic search") {
		t.Fatalf("expected just the two configuration warnings: %+v", got)
	}
	w.e.Status.answer = &StatusAnswer{}
	w.e.Recovered(t.Context(), "source")
	w.e.Wait()
	checks, err := List(t.Context(), w.s)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(checks, func(c domain.HealthCheck) bool { return c.Key == "source:1" && c.State == OK }) {
		t.Fatalf("recovery left the saved check unhealthy: %+v", checks)
	}
	if w.e.Status.answer != nil {
		t.Fatal("recovery kept the old Settings answer")
	}
	w.run(t)
	w.exec(t, `UPDATE sources SET use_for = '{"feed":true,"auto_search":true}'`)
	if got := status(); len(got) != 0 {
		t.Fatalf("restored coverage: %+v", got)
	}
}
