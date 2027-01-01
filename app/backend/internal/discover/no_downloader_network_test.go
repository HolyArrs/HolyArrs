package discover

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A plugin's own network is named as it is, not as torrent, and only a
// Downloader of that network ends the note (#3567).
func TestTitleNoDownloaderNamesTheNetwork(t *testing.T) {
	ctx := context.Background()
	for _, why := range []string{"no soulseek Downloader is set up", "not sent: no soulseek Downloader is set up"} {
		s := homeStore(t)
		var titleID int64
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			ins := func(table string, v any) error { _, err := database.Insert(tx, table, v, domain.System); return err }
			ti := mediafiles.Title{Kind: "movie", Name: "Wanted", SortName: "wanted", MetadataSource: "tmdb", WhyAdded: "by_hand", State: "active", NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", Status: "released"}
			if err := ins("titles", &ti); err != nil {
				return err
			}
			titleID = ti.ID
			item := mediafiles.Item{TitleID: ti.ID, Kind: "movie", Name: &ti.Name}
			if err := ins("items", &item); err != nil {
				return err
			}
			v := mediafiles.Version{TitleID: ti.ID, Label: "Main", IsMain: true, LibraryFolderID: 1, PickRulesID: 1, FolderName: ti.Name}
			if err := ins("versions", &v); err != nil {
				return err
			}
			return ins("slots", &mediafiles.Slot{ItemID: item.ID, VersionID: v.ID, State: "wanted", LastReason: &why})
		}); err != nil {
			t.Fatal(err)
		}
		add := func(name, protocol string) {
			t.Helper()
			if err := s.Write(ctx, func(tx *sql.Tx) error {
				_, err := database.Insert(tx, "downloaders", &domain.Downloader{Name: name, Adapter: "qbittorrent", Protocol: protocol, URL: "http://" + protocol, Category: "c",
					PathMap: []domain.PathMap{}, AfterImport: "leave", State: "ok"}, domain.System)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		if got := titleNoDownloader(ctx, s.Read(), titleID); got != "soulseek" {
			t.Errorf("%q, no Downloader: got %q, want soulseek", why, got)
		}
		add("Torrents", "torrent")
		if got := titleNoDownloader(ctx, s.Read(), titleID); got != "soulseek" {
			t.Errorf("%q, only a torrent Downloader: got %q, want soulseek", why, got)
		}
		add("Slsk", "soulseek")
		if got := titleNoDownloader(ctx, s.Read(), titleID); got != "" {
			t.Errorf("%q, a soulseek Downloader: got %q, want none", why, got)
		}
	}
}
