package sources

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// Nyaa serves anime torrents through its RSS, which gives each torrent's
// seeders, info hash and size. A search asks the anime categories, best
// seeded first; the plain list is the newest uploads.

// nyaaAnime is Nyaa's anime category, with all its sub-categories;
// nyaaMusicVideo (anime music videos) is one of them and is left out.
const (
	nyaaAnime      = "1_0"
	nyaaMusicVideo = "1_1"
)

// nyaaTracker is Nyaa's own tracker, put in each magnet so a Downloader
// finds the swarm without the torrent file.
const nyaaTracker = "http://nyaa.tracker.wf:7777/announce"

// nyaaText is what Nyaa is searched with. Anime episodes are named
// "Show - 05" or "Show S2 - 05", not S01E05, so an episode is asked for by
// the title and its number; a season, a daily show or a movie by the title
// alone (a year would hide the many names without one). The second search
// HolyArrs makes for an episode in absolute order already carries the running
// number in its title ("Show 17").
func nyaaText(q Query) string {
	if q.feed {
		return ""
	}
	t := textQuery(Query{Title: q.Title})
	if q.TV && t != "" && !strings.Contains(q.Episode, "/") {
		if n, err := strconv.Atoi(q.Episode); err == nil && n > 0 {
			return fmt.Sprintf("%s %02d", t, n)
		}
	}
	return t
}

func (c *Client) nyaaSearch(ctx context.Context, base string, q Query) ([]Item, error) {
	if q.Music {
		return nil, nil
	}
	v := url.Values{"page": {"rss"}, "c": {nyaaAnime}, "f": {"0"}}
	if !q.feed {
		text := nyaaText(q)
		if text == "" {
			return nil, ErrNothingToSearch
		}
		v.Set("q", text)
		v.Set("s", "seeders")
		v.Set("o", "desc")
	}
	u := base + "/?" + v.Encode()
	if items, ok := c.nyaaAgain(u); ok {
		return items, nil
	}
	raw, err := c.send(ctx, http.MethodGet, u, nil, nil)
	if err != nil {
		return nil, err
	}
	items, err := parseNyaa(raw)
	if err == nil && !q.feed {
		c.mu.Lock()
		c.nyaaLast = &nyaaAnswer{url: u, at: time.Now(), items: slices.Clone(items)}
		c.mu.Unlock()
	}
	return items, err
}

// nyaaRepeat is how long Nyaa's answer to a search is used again for the
// same words. An episode in absolute order is searched twice, by its number
// in the season and by its running number; in the first season both are the
// same words, and the second would only spend the Source's hourly limit.
const nyaaRepeat = 2 * time.Minute

// nyaaAnswer is the last search a Client sent Nyaa and what it answered.
type nyaaAnswer struct {
	url   string
	at    time.Time
	items []Item
}

// nyaaAgain gives the last answer when the same search was sent within
// nyaaRepeat.
func (c *Client) nyaaAgain(u string) ([]Item, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a := c.nyaaLast; a != nil && a.url == u && time.Since(a.at) < nyaaRepeat {
		return slices.Clone(a.items), true
	}
	return nil, false
}

func parseNyaa(raw []byte) ([]Item, error) {
	var x struct {
		XMLName xml.Name `xml:"rss"`
		Items   []struct {
			Title    string `xml:"title"`
			Link     string `xml:"link"`
			GUID     string `xml:"guid"`
			PubDate  string `xml:"pubDate"`
			Seeders  string `xml:"seeders"`
			Leechers string `xml:"leechers"`
			InfoHash string `xml:"infoHash"`
			Category string `xml:"categoryId"`
			Size     string `xml:"size"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(raw, &x); err != nil {
		return nil, &Error{Kind: KindBroken, Msg: "Nyaa answered with something that is not its RSS list"}
	}
	out := make([]Item, 0, len(x.Items))
	for _, e := range x.Items {
		name := strings.TrimSpace(e.Title)
		if name == "" || strings.TrimSpace(e.Category) == nyaaMusicVideo {
			continue
		}
		it := Item{Title: name, GUID: strings.TrimSpace(e.GUID), Protocol: "torrent", Size: parseSize(e.Size)}
		if hash := strings.ToLower(strings.TrimSpace(e.InfoHash)); releasename.ValidInfoHash(hash) {
			it.InfoHash = hash
			it.Link = "magnet:?xt=urn:btih:" + hash + "&dn=" + url.QueryEscape(name) + "&tr=" + url.QueryEscape(nyaaTracker)
		} else {
			it.Link = webLink(e.Link)
		}
		if it.Link == "" {
			continue
		}
		if it.GUID == "" {
			it.GUID = it.Link
		}
		it.InfoURL = webLink(e.GUID)
		if s, err := strconv.Atoi(strings.TrimSpace(e.Seeders)); err == nil {
			l, _ := strconv.Atoi(strings.TrimSpace(e.Leechers))
			it.Seeders, it.Peers = intPtr(s), intPtr(s+l)
		}
		if t, err := time.Parse(time.RFC1123Z, strings.TrimSpace(e.PubDate)); err == nil {
			it.Published = t.UTC()
		}
		out = append(out, it)
	}
	return out, nil
}
