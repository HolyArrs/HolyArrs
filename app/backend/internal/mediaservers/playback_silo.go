package mediaservers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// siloPositionLead is the furthest a position is moved on from when Silo saw
// it. Silo's copy is up to about 25 seconds old while a player reports; one
// that went quiet must not keep moving.
const siloPositionLead = 30 * time.Second

// siloLookupTimeout bounds one lookup about a playing item, so a slow answer
// does not use up the pass the other streams share.
const siloLookupTimeout = time.Second

// siloSession is one stream in Silo's admin sessions list.
type siloSession struct {
	ID            string     `json:"session_id"`
	UserID        string     `json:"user_id"`
	Username      string     `json:"username"`
	ProfileID     string     `json:"profile_id"`
	ProfileName   string     `json:"profile_name"`
	FileID        string     `json:"media_file_id"`
	ItemID        string     `json:"media_item_id"`
	Title         string     `json:"media_title"`
	SeriesTitle   string     `json:"series_title"`
	Type          string     `json:"media_type"`
	Method        string     `json:"effective_play_method"`
	VideoDecision string     `json:"video_decision"`
	AudioDecision string     `json:"audio_decision"`
	Duration      *float64   `json:"file_duration"`
	Position      float64    `json:"position_seconds"`
	PositionAt    *time.Time `json:"position_updated_at"`
	Paused        bool       `json:"is_paused"`
	ClientName    string     `json:"client_name"`
	ClientLabel   string     `json:"client_label"`
	Location      string     `json:"stream_location"`
	BitrateKbps   *int       `json:"stream_bitrate_kbps"`
	SourceVideo   string     `json:"source_video_codec"`
	SourceAudio   string     `json:"source_audio_codec"`
	SourceSize    string     `json:"source_video_resolution"`
	TargetVideo   string     `json:"target_video_codec"`
	TargetAudio   string     `json:"target_audio_codec"`
	TargetSize    string     `json:"target_resolution"`
	Hardware      string     `json:"transcode_hw_accel"`
	Poster        string     `json:"poster_url"`
	Subtitle      *struct {
		Delivery string `json:"delivery"`
	} `json:"subtitle"`
}

// position is where the player is now, in milliseconds. Silo says when it saw
// the position it gives, so a playing stream is moved on by the time since.
func (s siloSession) position(now time.Time) int64 {
	at := int64(max(0, s.Position) * 1000)
	if s.PositionAt != nil && !s.Paused {
		at += min(max(0, now.Sub(*s.PositionAt)), siloPositionLead).Milliseconds()
	}
	if length := s.length(); length > 0 {
		at = min(at, length)
	}
	return at
}

func (s siloSession) length() int64 {
	if s.Duration == nil {
		return 0
	}
	return int64(max(0, *s.Duration) * 1000)
}

// method names how the file plays. Silo's direct stream converts the sound,
// which counts as a transcode here, as it does for the other servers.
func (s siloSession) method() string {
	switch s.Method {
	case "direct":
		return "direct_play"
	case "remux":
		return "direct_stream"
	case "direct_stream", "transcode":
		return "transcode"
	}
	return "unknown"
}

func (s siloSession) details() streamDetails {
	field := func(v string) string { return playbackText(v, 40) }
	decision := func(v string) string {
		switch v {
		case "remux":
			return "copy"
		case "transcode":
			return v
		}
		return ""
	}
	d := streamDetails{SourceVideo: field(s.SourceVideo), SourceAudio: field(s.SourceAudio), SourceResolution: field(s.SourceSize),
		VideoDecision: decision(s.VideoDecision), AudioDecision: decision(s.AudioDecision), NoBuffering: true}
	switch s.Location {
	case "local":
		d.Connection = "lan"
	case "remote":
		d.Connection = "wan"
	}
	if s.BitrateKbps != nil {
		d.BandwidthKbps = max(0, *s.BitrateKbps)
	}
	if d.VideoDecision == "transcode" {
		d.OutputVideo = field(s.TargetVideo)
		if height, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(s.TargetSize), "p")); err == nil {
			d.OutputHeight = min(max(height, 0), 16384)
		}
		if !strings.EqualFold(s.Hardware, "none") {
			d.Hardware = field(s.Hardware)
		}
	}
	if d.AudioDecision == "transcode" {
		d.OutputAudio = field(s.TargetAudio)
	}
	if s.Subtitle != nil && s.Subtitle.Delivery == "burn_in" {
		d.SubtitleDecision = "transcode"
	}
	return d
}

// siloPlayback reads what is streaming on Silo.
func (l *Linker) siloPlayback(ctx context.Context, m domain.MediaServer, now time.Time) (map[playbackKey]playbackSample, error) {
	var sessions []siloSession
	err := l.siloPaged(ctx, m, "/api/v2/admin/sessions", url.Values{}, func(raw json.RawMessage) error {
		var rows []siloSession
		if json.Unmarshal(raw, &rows) != nil {
			return errors.New("the server's answer was not a sessions list")
		}
		sessions = append(sessions, rows...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	plays := make(map[playbackKey]playbackSample)
	for _, s := range sessions {
		if s.Type != "movie" && s.Type != "episode" || s.ID == "" || s.UserID == "" || s.ItemID == "" {
			continue // one odd session does not hide the others
		}
		account, person, err := l.siloViewer(ctx, m, s)
		if err != nil {
			return nil, err
		}
		key := playbackKey{Session: s.ID, Account: account, Item: s.ItemID}
		if len(key.Session) > 160 || len(key.Account) > 160 || len(key.Item) > 160 {
			continue
		}
		sample := playbackSample{key: key, title: s.Title, person: person, device: s.ClientLabel, method: s.method(), details: s.details(),
			state: "playing", position: s.position(now), duration: s.length(), kind: "movie"}
		if s.Paused {
			sample.state = "paused"
		}
		if sample.device == "" {
			sample.device = s.ClientName
		}
		if s.Type == "episode" {
			sample.kind = "show"
			if s.SeriesTitle != "" {
				sample.title = s.SeriesTitle + " · " + s.Title
			}
		}
		if s.Poster != "" {
			sample.thumb = siloThumb + s.ItemID
		}
		item := l.siloPlayingItem(ctx, m, s.ItemID, s.FileID)
		sample.guids, sample.library, sample.file = item.guids, item.library, item.file
		plays[key] = sample
	}
	return plays, nil
}

// siloViewer is the watch account a stream counts for: the same one the watch
// history gives the person's finished plays.
func (l *Linker) siloViewer(ctx context.Context, m domain.MediaServer, s siloSession) (account, name string, err error) {
	var profiles map[string]siloProfile
	if s.ProfileID != "" {
		cacheKey := siloCacheKey(m, "profiles", s.UserID)
		if kept, ok := l.playbackShows.Load(cacheKey); ok {
			profiles = kept.(map[string]siloProfile)
		} else {
			profiles, err = l.siloProfiles(ctx, m, s.UserID)
			if err != nil && !gone(err) {
				return "", "", err
			}
			if profiles != nil {
				l.playbackShows.Store(cacheKey, profiles)
			}
		}
	}
	account, name = siloWatcher(siloPlay{UserID: s.UserID, Username: s.Username, ProfileID: s.ProfileID, ProfileName: s.ProfileName}, profiles)
	if account != s.UserID && s.ProfileName != "" {
		name = s.ProfileName // the list is kept, so a rename shows here first
	}
	return account, name, nil
}

func siloCacheKey(m domain.MediaServer, parts ...string) string {
	return strconv.FormatInt(m.ID, 10) + "|" + m.URL + "|silo|" + strings.Join(parts, "|")
}

// siloPlaying is what a session does not say about the file it plays.
type siloPlaying struct {
	guids         []string
	library, file string
}

// siloPlayingItem reads the ids, library and path of a playing file once. An
// episode gets its show's ids, which the Library matches it by. What cannot be
// read is tried again on the next pass.
func (l *Linker) siloPlayingItem(ctx context.Context, m domain.MediaServer, id, file string) siloPlaying {
	cacheKey := siloCacheKey(m, "item", id, file)
	if kept, ok := l.playbackShows.Load(cacheKey); ok {
		return kept.(siloPlaying)
	}
	if ctx.Err() != nil {
		return siloPlaying{}
	}
	var out siloPlaying
	item, err := l.siloItem(ctx, m, id, l.siloGivesPaths(ctx, m))
	if err != nil {
		return out
	}
	complete := true
	source := item
	if item.SeriesID != "" {
		if source, err = l.siloItem(ctx, m, item.SeriesID, false); err != nil {
			source, complete = siloCatalogItem{}, false
		}
	}
	for _, id := range source.ids() {
		out.guids = append(out.guids, strings.Replace(id, ":", "://", 1))
	}
	library := ""
	if len(item.LibraryIDs) == 1 {
		library = item.LibraryIDs[0]
	}
	for _, v := range item.Versions {
		if v.FileID == file {
			library = v.LibraryID
			if len(v.Path) <= 4096 {
				out.file = v.Path
			}
		}
	}
	if library != "" {
		names, err := l.siloLibraryNames(ctx, m)
		out.library = playbackText(names[library], 160)
		complete = complete && err == nil
	}
	if complete && len(out.guids) > 0 { // a match made later on Silo is still picked up
		l.playbackShows.Store(cacheKey, out)
	}
	return out
}

// siloItem reads one movie, series or episode in Silo's catalog.
func (l *Linker) siloItem(ctx context.Context, m domain.MediaServer, id string, paths bool) (siloCatalogItem, error) {
	ctx, cancel := context.WithTimeout(ctx, siloLookupTimeout)
	defer cancel()
	q := url.Values{"content_ids": {id}}
	if paths {
		q.Set("include_file_paths", "true")
	}
	var found siloCatalogItem
	err := l.siloPaged(ctx, m, "/api/v2/admin/catalog/items", q, func(raw json.RawMessage) error {
		var items []siloCatalogItem
		if json.Unmarshal(raw, &items) != nil {
			return errors.New("the server's answer was not a catalog list")
		}
		for _, it := range items {
			if it.ContentID == id {
				found = it
			}
		}
		return nil
	})
	if err == nil && found.ContentID == "" {
		err = errors.New("the server does not have the item")
	}
	return found, err
}

// siloGivesPaths reports whether Silo tells this key where a file is. An older
// Silo refuses a request that asks for paths, so this is checked first.
func (l *Linker) siloGivesPaths(ctx context.Context, m domain.MediaServer) bool {
	ctx, cancel := context.WithTimeout(ctx, siloLookupTimeout)
	defer cancel()
	b, err := l.do(ctx, m, http.MethodGet, "/api/v2/admin/catalog/capabilities", nil)
	if err != nil {
		return false
	}
	var can struct {
		Paths bool `json:"item_file_paths"`
	}
	return json.Unmarshal(b, &can) == nil && can.Paths
}

// siloLibraryNames maps every library's id to its name, mixed ones too.
func (l *Linker) siloLibraryNames(ctx context.Context, m domain.MediaServer) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, siloLookupTimeout)
	defer cancel()
	b, err := l.do(ctx, m, http.MethodGet, "/api/v2/libraries", nil)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, errors.New("the server did not list its libraries")
	}
	names := make(map[string]string, len(list.Items))
	for _, it := range list.Items {
		names[it.ID] = it.Name
	}
	return names, nil
}

// siloThumb marks a kept poster as the Silo item it belongs to. Silo's poster
// links are signed and expire, so the link itself is never kept.
const siloThumb = "silo:"

// siloPoster asks Silo for a fresh link to the poster of a recorded play.
func (l *Linker) siloPoster(ctx context.Context, m domain.MediaServer, thumb string) (string, bool) {
	id, ok := strings.CutPrefix(thumb, siloThumb)
	if !ok || id == "" {
		return "", false
	}
	item, err := l.siloItem(ctx, m, id, false)
	if err != nil {
		return "", false
	}
	return item.Poster, siloPosterPath(item.Poster)
}

// siloPosterPath reports whether a poster link is a picture on Silo itself:
// the request carries the key, so it goes nowhere else.
func siloPosterPath(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.IsAbs() || u.Host != "" || strings.Contains(u.Path, "..") {
		return false
	}
	return strings.HasPrefix(u.Path, "/api/v2/artwork/") || strings.HasPrefix(u.Path, "/api/v2/item-posters/")
}
