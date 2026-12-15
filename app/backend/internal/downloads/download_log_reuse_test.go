package downloads

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A Download row that starts afresh (the Downloader gave back an id whose row was over) keeps
// its older Events for History, but its Log shows only the new send onward (#2265).
func TestDownloadLogStartsAtLatestSend(t *testing.T) {
	t.Parallel()
	x := seed41(t, mediafiles.SlotDownloading, "downloading")
	ctx := context.Background()
	add := func(kind, summary string) {
		id := x.dlID
		if err := x.s.AddEvent(ctx, &database.Event{Kind: kind, DownloadID: &id, Summary: summary}); err != nil {
			t.Fatal(err)
		}
	}
	add("download_sent", "Sent Old.Release to SABnzbd")
	add("download_failed", "Import failed")
	add("download_sent", "Sent New.Release to SABnzbd")
	add("download_queued", "Queued")
	var d DownloadDetailView
	_ = json.Unmarshal(do(t, "GET", x.srv.URL+"/api/v1/downloads/"+itoa(x.dlID)+"/detail", "", 200), &d)
	if len(d.Log) != 2 || d.Log[1].Summary != "Sent New.Release to SABnzbd" {
		t.Fatalf("log %+v", d.Log)
	}
}
