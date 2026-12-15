package sources

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/sources/cards"
)

// The sites added as cards read a made-up answer of their own shape.
func TestNewCardSites(t *testing.T) {
	t.Parallel()
	const hash = "0123456789abcdef0123456789abcdef01234567"
	rss := func(item string) string {
		return `<rss version="2.0"><channel><item>` + item + `</item></channel></rss>`
	}
	for id, c := range map[string]struct{ raw, link string }{
		"acgrip": {rss(`<title>Copper Valley 05</title><link>https://acg.rip/t/1</link><guid>https://acg.rip/t/1</guid>
			<pubDate>Sat, 17 Oct 2026 08:42:45 -0700</pubDate><enclosure url="https://acg.rip/t/1.torrent"/><contentLength>2048</contentLength>`),
			"https://acg.rip/t/1.torrent"},
		"mikan": {rss(`<title>Copper Valley 05</title><link>https://mikanani.me/Home/Episode/` + hash + `</link>
			<pubDate>2026-10-17T23:42:00</pubDate><enclosure length="2048" url="https://mikanani.me/Download/1.torrent"/>`),
			"https://mikanani.me/Download/1.torrent"},
		"eztv": {`{"torrents":[{"title":"Copper Valley 05","hash":"` + hash + `","magnet_url":"magnet:?xt=urn:btih:` + hash + `",
			"size_bytes":"2048","seeds":3,"peers":1,"date_released_unix":1700000000,"imdb_id":"0000001"}]}`,
			"magnet:?xt=urn:btih:" + hash},
		"internetarchive": {`{"response":{"docs":[{"identifier":"copper-valley","title":"Copper Valley 05","btih":"` + hash + `",
			"item_size":2048,"publicdate":"2026-10-17T23:42:00Z"}]}}`,
			"https://archive.org/download/copper-valley/copper-valley_archive.torrent"},
	} {
		items, err := parseCard(cards.Builtin()[id], "https://example.org", []byte(c.raw))
		if err != nil || len(items) != 1 {
			t.Errorf("%s: %+v %v", id, items, err)
			continue
		}
		it := items[0]
		if it.Title != "Copper Valley 05" || it.Link != c.link || it.Size != 2048 || it.Published.IsZero() || it.GUID == "" {
			t.Errorf("%s: %+v", id, it)
		}
	}
	// EZTV is asked by IMDb id only; without one there is no search.
	eztv := cards.Builtin()["eztv"]
	if _, ok, _ := cardRequest(eztv, eztv.Addresses[0], Query{TV: true, Title: "Copper Valley"}, ""); ok {
		t.Error("eztv: searched without an IMDb id")
	}
	b, ok, err := cardRequest(eztv, eztv.Addresses[0], Query{TV: true, Title: "Copper Valley", IMDb: "903747"}, "")
	if !ok || err != nil || b.URL != "https://eztvx.to/api/get-torrents?limit=100&imdb_id=0903747" {
		t.Errorf("eztv: %q %v %v", b.URL, ok, err)
	}
}
