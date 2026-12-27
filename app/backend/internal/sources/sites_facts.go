package sources

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"
)

// The Indexers tab shows each built-in site as the indexers website does:
// a one-line description, its languages and whether it answered the site's
// last check. Carded sites carry their own words; the sites written into the
// app use the website's lines.

// SiteFacts is what the Indexers tab shows beside a built-in site.
type SiteFacts struct {
	About     string   `json:"about"`
	Languages []string `json:"languages"`
}

var builtinFacts = map[string]SiteFacts{
	"unit3d":          {"Any tracker that runs UNIT3D, read with your own API token there.", []string{}},
	"iptorrents":      {"A large private tracker. You sign in with your own account.", []string{"en"}},
	"thepiratebay":    {"The oldest big public torrent index, searched through its own API.", []string{"en"}},
	"limetorrents":    {"A public torrent index with verified uploads and health scores.", []string{"en"}},
	"tokyotoshokan":   {"A long-running public index of Japanese releases and fansubs.", []string{"ja", "en"}},
	"bangumimoe":      {"Anime releases from Chinese and Japanese groups, tagged by show.", []string{"zh", "ja"}},
	"torrentdownload": {"A public torrent search that gathers results from many sites.", []string{"en"}},
	"1337x":           {"A large public torrent index for films, shows and music.", []string{"en"}},
	"torrent9":        {"A French public torrent site for films and shows.", []string{"fr"}},
	"bigfangroup":     {"A Russian public tracker for films, shows and music.", []string{"ru"}},
}

// siteFacts gives every built-in site's facts, a carded site's from its card.
func siteFacts() map[string]SiteFacts {
	sites := Sites()
	out := make(map[string]SiteFacts, len(sites))
	for _, s := range sites {
		if c := siteCard(s.ID); c != nil {
			out[s.ID] = SiteFacts{About: c.About, Languages: once(c.Languages)}
		} else if f, ok := builtinFacts[s.ID]; ok {
			out[s.ID] = f
		}
	}
	return out
}

// once is list with each entry kept once, in its order.
func once(list []string) []string {
	out := make([]string, 0, len(list))
	for _, v := range list {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// SiteStatus is one site's answer to the indexers website's check, run there every 6 hours.
type SiteStatus struct {
	OK   bool   `json:"ok"`
	Code int    `json:"code"`
	At   string `json:"at"`
}

// statusURL is the public site check results, next to the card list.
var statusURL = "https://api.holyarrs.com/addons/indexers/status.json"

var siteStatusCache struct {
	sync.Mutex
	at   time.Time
	data map[string]SiteStatus
	busy bool
}

// siteStatuses gives the website's check results so far. They are read at most
// once an hour in the background, and changed is called when that brought new
// ones; a failed read keeps the last good copy.
func siteStatuses(ctx context.Context, changed func()) map[string]SiteStatus {
	c := &siteStatusCache
	c.Lock()
	defer c.Unlock()
	if statusURL != "" && !c.busy && (c.at.IsZero() || time.Since(c.at) >= time.Hour) {
		c.busy = true
		// The answer is for everyone, so leaving the page does not cancel it.
		go readSiteStatuses(context.WithoutCancel(ctx), statusURL, changed)
	}
	return c.data
}

func readSiteStatuses(ctx context.Context, url string, changed func()) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var out map[string]SiteStatus
	ok := false
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil); err == nil {
		if resp, err := http.DefaultClient.Do(req); err == nil {
			defer resp.Body.Close()
			ok = resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out) == nil
		}
	}
	c := &siteStatusCache
	c.Lock()
	news := ok && !maps.Equal(c.data, out)
	if ok {
		c.at, c.data = time.Now(), out
	} else {
		c.at = time.Now().Add(-50 * time.Minute) // try again in 10 minutes
	}
	c.busy = false
	c.Unlock()
	if news && changed != nil {
		changed()
	}
}
