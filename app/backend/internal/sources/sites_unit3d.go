package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// A UNIT3D Source is any tracker that runs UNIT3D: the person gives its
// address and API token, and one reader serves them all.
const siteUnit3D = "unit3d"

type unit3dAnswer struct {
	Data []struct {
		Attributes unit3dAttrs `json:"attributes"`
	} `json:"data"`
}

type unit3dAttrs struct {
	Name         string  `json:"name"`
	MediaInfo    string  `json:"media_info"`
	Size         float64 `json:"size"`
	NumFile      int     `json:"num_file"`
	Freeleech    string  `json:"freeleech"`
	DoubleUpload any     `json:"double_upload"`
	Seeders      *int    `json:"seeders"`
	Leechers     *int    `json:"leechers"`
	TMDb         int     `json:"tmdb_id"`
	IMDb         int     `json:"imdb_id"`
	TVDB         int     `json:"tvdb_id"`
	CreatedAt    string  `json:"created_at"`
	DownloadLink string  `json:"download_link"`
	MagnetLink   any     `json:"magnet_link"`
	DetailsLink  string  `json:"details_link"`
}

// unit3dSearch asks by one id first, since the site's filters all have to
// match and a release may lack any of them, then by name when that finds
// nothing.
func (c *Client) unit3dSearch(ctx context.Context, base string, q Query) ([]Item, error) {
	if c.cfg.APIKey == "" {
		return nil, &Error{Kind: KindLoginRefused, Msg: "UNIT3D needs your API token"}
	}
	if q.feed {
		return c.unit3dFilter(ctx, base, url.Values{"sortField": {"created_at"}, "sortDirection": {"desc"}})
	}
	if v := unit3dByID(q); v != nil {
		items, err := c.unit3dFilter(ctx, base, v)
		if err != nil || len(items) > 0 {
			return items, err
		}
		if err := c.wait(ctx); err != nil {
			return nil, err
		}
	}
	name := siteText(q)
	if name == "" {
		return nil, ErrNothingToSearch
	}
	return c.unit3dFilter(ctx, base, url.Values{"name": {name}})
}

// unit3dByID is the id search for q, or nil when q has no id the site takes or
// asks for an episode by words or by date.
func unit3dByID(q Query) url.Values {
	if q.Music || q.Words != "" || strings.Contains(q.Episode, "/") {
		return nil
	}
	v := url.Values{}
	imdb := strings.TrimLeft(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(q.IMDb)), "tt"), "0")
	switch {
	case q.TMDb > 0:
		v.Set("tmdbId", strconv.Itoa(q.TMDb))
	case q.TV && q.TVDB > 0:
		v.Set("tvdbId", strconv.Itoa(q.TVDB))
	case imdb != "":
		v.Set("imdbId", imdb)
	default:
		return nil
	}
	if q.TV && (q.Season > 0 || q.Episode != "") {
		v.Set("seasonNumber", strconv.Itoa(q.Season))
		if n, err := strconv.Atoi(q.Episode); err == nil {
			v.Set("episodeNumber", strconv.Itoa(n))
		}
	}
	return v
}

func (c *Client) unit3dFilter(ctx context.Context, base string, v url.Values) ([]Item, error) {
	v.Set("perPage", "100")
	// The token goes in a header so no address ever holds it.
	head := http.Header{"Authorization": {"Bearer " + c.cfg.APIKey}, "Accept": {"application/json"}}
	body, err := c.send(ctx, http.MethodGet, base+"/api/torrents/filter?"+v.Encode(), nil, head)
	if err != nil {
		return nil, err
	}
	return parseUnit3D(body)
}

func parseUnit3D(body []byte) ([]Item, error) {
	var a unit3dAnswer
	if err := json.Unmarshal(body, &a); err != nil || a.Data == nil {
		return nil, &Error{Kind: KindBroken, Msg: "the answer is not a UNIT3D torrent list"}
	}
	out := make([]Item, 0, len(a.Data))
	for _, d := range a.Data {
		x := d.Attributes
		it := Item{
			Title: strings.TrimSpace(x.Name), Link: x.DownloadLink, InfoURL: webLink(x.DetailsLink), GUID: x.DetailsLink,
			Protocol: "torrent", Size: int64(x.Size), Files: x.NumFile, Seeders: x.Seeders,
			TMDb: x.TMDb, TVDB: x.TVDB, Freeleech: x.Freeleech == "100%",
			DoubleUpload: x.DoubleUpload == true || x.DoubleUpload == float64(1),
			Languages:    mediaInfoLanguages(x.MediaInfo),
		}
		if x.IMDb > 0 {
			it.IMDb = strconv.Itoa(x.IMDb)
		}
		if x.Seeders != nil && x.Leechers != nil {
			it.Peers = intPtr(*x.Seeders + *x.Leechers)
		}
		if t, err := time.Parse(time.RFC3339Nano, x.CreatedAt); err == nil {
			it.Published = t.UTC()
		}
		// Sites with magnet links on give the hash there; the .torrent link is still the one to fetch.
		if magnet, ok := x.MagnetLink.(string); ok {
			it.InfoHash = MagnetHash(magnet)
		}
		if it.Title == "" || it.Link == "" {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

// mediaInfoLanguages reads the audio tracks' languages from a MediaInfo text
// report. A commentary track says nothing about the film's languages.
func mediaInfoLanguages(report string) []string {
	var langs []string
	audio, commentary, language := false, false, ""
	end := func() {
		if audio && !commentary {
			langs = addLanguages(langs, language)
		}
		audio, commentary, language = false, false, ""
	}
	for _, line := range strings.Split(report, "\n") {
		line = strings.TrimSpace(line)
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			// A section name ("Audio", "Audio #2", "Text #1") or a blank line.
			if line != "" {
				end()
				audio = line == "Audio" || strings.HasPrefix(line, "Audio #")
			}
			continue
		}
		switch strings.TrimSpace(key) {
		case "Language":
			language = strings.TrimSpace(value)
		case "Title":
			commentary = strings.Contains(strings.ToLower(value), "commentary")
		}
	}
	end()
	return langs
}
