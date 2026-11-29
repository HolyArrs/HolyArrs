package sources

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func torrentFound(hash string, seeders int) found {
	return found{item: Item{Title: "x", Protocol: "torrent", InfoHash: hash, Seeders: ptr(seeders)}}
}

func realSeedersWith(answers []map[string]ScrapeCounts, all ...found) []found {
	s := &Searcher{Scrape: func(context.Context, []string, []string) []map[string]ScrapeCounts { return answers }}
	s.realSeeders(context.Background(), all)
	return all
}

func TestRealSeeders_TrackedTakesTheMostAnyTrackerSaw(t *testing.T) {
	h := hashN(1)
	all := realSeedersWith([]map[string]ScrapeCounts{
		{h: {Seeders: 9, Completed: 50, Leechers: 2}},
		{h: {Seeders: 30, Completed: 50, Leechers: 2}},
		{h: {Seeders: 12, Completed: 50, Leechers: 2}},
	}, torrentFound(h, 203))
	it := all[0].item
	if *it.Seeders != 30 {
		t.Fatalf("seeders %d, want 30", *it.Seeders)
	}
	if it.ClaimedSeeders == nil || *it.ClaimedSeeders != 203 {
		t.Fatalf("claimed %v, want 203", it.ClaimedSeeders)
	}
}

func TestRealSeeders_AnsweredWithNothingMeansZeroSeeders(t *testing.T) {
	h := hashN(1)
	all := realSeedersWith([]map[string]ScrapeCounts{{h: {}}, {}}, torrentFound(h, 4))
	it := all[0].item
	if it.Seeders == nil || *it.Seeders != 0 || it.ClaimedSeeders == nil || *it.ClaimedSeeders != 4 {
		t.Fatalf("seeders %v claimed %v, want 0 and 4", it.Seeders, it.ClaimedSeeders)
	}
}

func TestRealSeeders_AnswerThatLeavesTheHashOutKeepsSiteNumber(t *testing.T) {
	h := hashN(1)
	all := realSeedersWith([]map[string]ScrapeCounts{{hashN(2): {Seeders: 3}}, {}}, torrentFound(h, 80))
	if *all[0].item.Seeders != 80 || all[0].item.ClaimedSeeders != nil {
		t.Fatalf("changed: %+v", all[0].item)
	}
}

func TestRealSeeders_NoAnswerKeepsSiteNumber(t *testing.T) {
	all := realSeedersWith(nil, torrentFound(hashN(1), 80))
	if *all[0].item.Seeders != 80 || all[0].item.ClaimedSeeders != nil {
		t.Fatalf("changed: %+v", all[0].item)
	}
}

func TestRealSeeders_TrackedWithZeroSeedersIsReal(t *testing.T) {
	h := hashN(1)
	all := realSeedersWith([]map[string]ScrapeCounts{{h: {Seeders: 0, Completed: 40, Leechers: 3}}}, torrentFound(h, 80))
	if *all[0].item.Seeders != 0 {
		t.Fatalf("seeders %d, want 0", *all[0].item.Seeders)
	}
}

func TestRealSeeders_SkipsUsenetAndHashless(t *testing.T) {
	asked := false
	s := &Searcher{Scrape: func(context.Context, []string, []string) []map[string]ScrapeCounts { asked = true; return nil }}
	s.realSeeders(context.Background(), []found{
		{item: Item{Protocol: "usenet", InfoHash: hashN(1)}},
		{item: Item{Protocol: "torrent", Link: "http://src/a.torrent"}},
	})
	if asked {
		t.Fatal("scraped something with no torrent hash")
	}
}

func TestRealSeeders_HashFromMagnetLink(t *testing.T) {
	h := hashN(3)
	f := found{item: Item{Protocol: "torrent", Link: "magnet:?xt=urn:btih:" + h + "&dn=x", Seeders: ptr(100)}}
	all := realSeedersWith([]map[string]ScrapeCounts{{h: {Seeders: 4, Leechers: 1}}}, f)
	if *all[0].item.Seeders != 4 {
		t.Fatalf("seeders %d", *all[0].item.Seeders)
	}
}

func scrapeFeed() string {
	row := func(name string, pub time.Time, seeders int, hash string) string {
		return fmt.Sprintf(`<item><title>%s</title><pubDate>%s</pubDate><enclosure url="http://src/%s.torrent" length="29588180" type="application/x-bittorrent"/><torznab:attr name="seeders" value="%d"/><torznab:attr name="infohash" value="%s"/></item>`,
			name, pub.UTC().Format(time.RFC1123Z), hash[:6], seeders, hash)
	}
	at := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	return `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>` +
		row("Dune.Part.Two.2024.1080p.WEB.H264-INVENTED", at, 203, hashN(10)) +
		row("Dune.Part.Two.2024.1080p.WEB.H264-HONEST", at, 171, hashN(11)) +
		`</channel></rss>`
}

func TestHandle_RanksBySeedersTrackersSee(t *testing.T) {
	f := seed(t, feedServer(t, scrapeFeed()))
	a, b := hashN(10), hashN(11)
	sr := &Searcher{Store: f.s, Scrape: func(_ context.Context, trackers, hashes []string) []map[string]ScrapeCounts {
		return []map[string]ScrapeCounts{
			{a: {Seeders: 9, Completed: 100, Leechers: 4}, b: {Seeders: 156, Completed: 900, Leechers: 20}},
		}
	}}
	if j := runSearch(t, f, sr); j.State != "done" {
		t.Fatalf("job %s: %+v", j.State, j.Error)
	}
	rels, err := database.Select[domain.Release](context.Background(), f.s.Read(), "releases", "1=1 ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]domain.Release{}
	for _, r := range rels {
		states[r.Name] = r
	}
	inv, hon := states["Dune.Part.Two.2024.1080p.WEB.H264-INVENTED"], states["Dune.Part.Two.2024.1080p.WEB.H264-HONEST"]
	if hon.State != "chosen" || inv.State != "passed_over" {
		t.Fatalf("honest %s, invented %s; want chosen and passed_over", hon.State, inv.State)
	}
	if inv.Seeders == nil || *inv.Seeders != 9 || hon.Seeders == nil || *hon.Seeders != 156 {
		t.Fatalf("stored seeders invented=%v honest=%v", inv.Seeders, hon.Seeders)
	}
	var said bool
	for _, r := range reasons(t, inv) {
		if r.Rule == "seeders_claimed" {
			said = strings.Contains(r.Detail, "the site said 203 seeders; trackers see 9")
		}
	}
	if !said {
		t.Fatalf("invented release's reasons lack the site-said line: %v", inv.Verdict)
	}
	for _, r := range reasons(t, hon) {
		if r.Rule == "seeders_claimed" {
			t.Fatalf("honest release got a site-said line: %+v", r)
		}
	}
}

func reasons(t *testing.T, r domain.Release) []mediafiles.Reason {
	t.Helper()
	var out []mediafiles.Reason
	raw, _ := r.Verdict["reasons"].([]any)
	for _, x := range raw {
		m, _ := x.(map[string]any)
		out = append(out, mediafiles.Reason{Rule: fmt.Sprint(m["rule"]), Detail: fmt.Sprint(m["detail"])})
	}
	return out
}

func zeroFeed() string {
	at := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	return `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>` +
		fmt.Sprintf(`<item><title>Dune.Part.Two.2024.1080p.WEB.H264-GHOST</title><pubDate>%s</pubDate><enclosure url="http://src/ghost.torrent" length="29588180" type="application/x-bittorrent"/><torznab:attr name="seeders" value="4"/><torznab:attr name="infohash" value="%s"/></item>`,
			at.Format(time.RFC1123Z), hashN(12)) + `</channel></rss>`
}

func TestHandle_ReleaseTheTrackersAnswerEmptyIsRefusedForSeeders(t *testing.T) {
	f := seed(t, feedServer(t, zeroFeed()))
	if err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE sources SET min_seeders = 1`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sr := &Searcher{Store: f.s, Scrape: func(context.Context, []string, []string) []map[string]ScrapeCounts {
		return []map[string]ScrapeCounts{{hashN(12): {}}}
	}}
	if j := runSearch(t, f, sr); j.State != "done" {
		t.Fatalf("job %s: %+v", j.State, j.Error)
	}
	rels, err := database.Select[domain.Release](context.Background(), f.s.Read(), "releases", "1=1 ORDER BY id")
	if err != nil || len(rels) != 1 {
		t.Fatalf("releases %d, err %v", len(rels), err)
	}
	r := rels[0]
	if r.State == "chosen" {
		t.Fatalf("grabbed a release trackers say has no seeders: %v", r.Verdict)
	}
	var failed, said bool
	for _, x := range reasons(t, r) {
		if x.Rule == "seeders" && strings.Contains(x.Detail, "0 seeders, needs at least") {
			failed = true
		}
		if x.Rule == "seeders_claimed" && x.Detail == "the site said 4 seeders; trackers see 0" {
			said = true
		}
	}
	if !failed || !said {
		t.Fatalf("seeders refusal %v, site-said line %v: %v", failed, said, r.Verdict)
	}
}
