package downloads

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A download's Log shows only its own current life (#2265). Older lines under the same number
// stay in History: a row that started afresh for a new send, or a number handed out again after
// the main database went back to an older copy while History kept its lines.
func TestDownloadLogShowsOnlyThisLife(t *testing.T) {
	t.Parallel()
	type line struct {
		ago     time.Duration // before the row was made when negative
		kind    string
		summary string
	}
	for _, c := range []struct {
		name  string
		lines []line
		want  []string // newest first
	}{
		{"started afresh for a new send", []line{
			{1 * time.Second, "download_sent", "Sent Old.Release to SABnzbd"},
			{2 * time.Second, "download_failed", "Import failed"},
			{3 * time.Second, "download_sent", "Sent New.Release to SABnzbd"},
			{4 * time.Second, "download_queued", "Queued"},
		}, []string{"Queued", "Sent New.Release to SABnzbd"}},
		{"number handed out again", []line{
			{-time.Hour, "download_sent", "Sent Other.Release to SABnzbd"},
			{-time.Hour + time.Second, "download_finished", "Finished"},
			{time.Second, "download_queued", "Queued"},
		}, []string{"Queued"}},
		{"never sent by HolyArrs", []line{
			{time.Second, "download_queued", "Queued"},
			{2 * time.Second, "download_finished", "Finished"},
		}, []string{"Finished", "Queued"}},
		{"nothing logged yet", nil, []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := seed41(t, mediafiles.SlotDownloading, "downloading")
			ctx := context.Background()
			var made string
			if err := x.s.Read().QueryRow("SELECT created_at FROM downloads WHERE id = ?", x.dlID).Scan(&made); err != nil {
				t.Fatal(err)
			}
			born, err := time.Parse(database.TimeLayout, made)
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range c.lines {
				id := x.dlID
				if err := x.s.AddEvent(ctx, &database.Event{At: born.Add(l.ago), Kind: l.kind, DownloadID: &id, Summary: l.summary}); err != nil {
					t.Fatal(err)
				}
			}
			var d DownloadDetailView
			_ = json.Unmarshal(do(t, "GET", x.srv.URL+"/api/v1/downloads/"+itoa(x.dlID)+"/detail", "", 200), &d)
			got := []string{}
			for _, l := range d.Log {
				got = append(got, l.Summary)
			}
			if len(got) != len(c.want) {
				t.Fatalf("log %q, want %q", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Fatalf("log %q, want %q", got, c.want)
				}
			}
		})
	}
}
