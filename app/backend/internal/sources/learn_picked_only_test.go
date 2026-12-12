package sources

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// hashlessFeed is a Torznab answer like Prowlarr's for a site that sends no info hash. extra goes into every item.
func hashlessFeed(extra string) string {
	at := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC).Format(time.RFC1123Z)
	item := func(name string, seeders int, link string) string {
		return fmt.Sprintf(`<item><title>%s</title><pubDate>%s</pubDate><enclosure url="http://src/%s.torrent" length="8589934592" type="application/x-bittorrent"/><torznab:attr name="seeders" value="%d"/>%s</item>`,
			name, at, link, seeders, extra)
	}
	return `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>` +
		item("Dune.Part.Two.2024.2160p.WEB.H265-BIG", 90, "uhd") +
		item("Dune.Part.Two.2024.1080p.WEB.H264-GOOD", 20, "good") +
		item("Dune.Part.Two.2024.1080p.WEB.H264-ZERO", 0, "zero") +
		item("Some.Other.Film.2024.1080p.WEB.H264-NOPE", 80, "other") +
		`</channel></rss>`
}

// A .torrent read counts against a private site's daily limit (#2048), so only a
// listing the Pick rules could take is read.
func TestSearch_ReadsOnlyLinksThePickRulesCouldTake(t *testing.T) {
	f := seed(t, feedServer(t, hashlessFeed("")))
	if err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE sources SET min_seeders = 1`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var lg linkLog
	sr := &Searcher{Store: f.s,
		LinkHash: func(_ context.Context, l string, _ domain.Source) (string, bool, error) {
			lg.add(l)
			return hashN(len(l)), false, nil
		},
		Scrape: scrapeSaying(map[string]int{}),
	}
	if j := runSearch(t, f, sr); j.State != "done" {
		t.Fatalf("job %s: %+v", j.State, j.Error)
	}
	slices.Sort(lg.links)
	// The one listed with 0 seeders is still read: its real count can pass the seeders rule.
	if got := strings.Join(lg.links, " "); got != "http://src/good.torrent http://src/zero.torrent" {
		t.Fatalf("read %v", lg.links)
	}
}

// A listing marked private, or stating a seeding duty, comes from a private site: no public
// tracker knows it, so its link is never read for a hash.
func TestSearch_NeverReadsAPrivateSitesLinks(t *testing.T) {
	for _, mark := range []string{
		`<torznab:attr name="minimumratio" value="1"/>`,
		`<torznab:attr name="minimumseedtime" value="172800"/>`,
		`<prowlarrindexer id="3" type="private">TorrentDay</prowlarrindexer>`,
		`<prowlarrindexer id="4" type="semi-private">Some site</prowlarrindexer>`,
	} {
		f := seed(t, feedServer(t, hashlessFeed(mark)))
		var lg linkLog
		sr := &Searcher{Store: f.s,
			LinkHash: func(_ context.Context, l string, _ domain.Source) (string, bool, error) {
				lg.add(l)
				return "", false, nil
			},
			Scrape: scrapeSaying(map[string]int{}),
		}
		if j := runSearch(t, f, sr); j.State != "done" {
			t.Fatalf("job %s: %+v", j.State, j.Error)
		}
		if len(lg.links) != 0 {
			t.Fatalf("%s: read %v", mark, lg.links)
		}
	}
}
