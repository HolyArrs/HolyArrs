package games

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

// The outside services, as constants so tests can point a Lookup elsewhere.
const (
	TwitchTokenURL = "https://id.twitch.tv/oauth2/token"
	IGDBBase       = "https://api.igdb.com/v4"
	RAWGBase       = "https://api.rawg.io/api"
	igdbCover      = "https://images.igdb.com/igdb/image/upload/t_cover_big/"
)

// PictureHosts are the hosts game covers come from, for the page's
// picture rule.
const PictureHosts = "https://images.igdb.com https://media.rawg.io"

// ErrNoKeys is a lookup with neither IGDB nor RAWG keys set.
var ErrNoKeys = errors.New("game lookups need keys: add an IGDB (Twitch) client ID and secret, or a RAWG key, under Settings > Games")

// maxAnswer caps one answer from IGDB, RAWG or Twitch.
const maxAnswer = 4 << 20

// Keys are the keys a lookup uses. IGDB wins when both of its keys are set.
type Keys struct {
	IGDBClientID     string
	IGDBClientSecret string
	RAWGKey          string
}

// Which names the service lookups use with these keys: igdb, rawg or "".
func (k Keys) Which() string {
	switch {
	case k.IGDBClientID != "" && k.IGDBClientSecret != "":
		return "igdb"
	case k.RAWGKey != "":
		return "rawg"
	}
	return ""
}

// Lookup finds games on IGDB or RAWG. Its zero value uses the real services
// over HTTP; tests set the bases and the client.
type Lookup struct {
	HTTP       *http.Client
	TokenURL   string
	IGDB       string
	RAWG       string
	UserAgent  string
	mu         sync.Mutex
	token      string
	tokenFor   string
	tokenUntil time.Time
}

func (l *Lookup) client() *http.Client {
	if l.HTTP != nil {
		return l.HTTP
	}
	return http.DefaultClient
}

func or(v, def string) string {
	if v != "" {
		return v
	}
	return def
}

// Search finds games by name, best match first, at most 20.
func (l *Lookup) Search(ctx context.Context, k Keys, name string) ([]Found, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	switch k.Which() {
	case "igdb":
		q := fmt.Sprintf("search \"%s\"; fields %s; limit 20;", apicalypse(name), igdbFields)
		return l.igdbGames(ctx, k, q)
	case "rawg":
		v := url.Values{"search": {name}, "page_size": {"20"}, "search_precise": {"true"}}
		return l.rawgSearch(ctx, k, v)
	}
	return nil, ErrNoKeys
}

// Get reads one game by the id its service gave. source must be the service
// the keys use now, or one whose keys are still set.
func (l *Lookup) Get(ctx context.Context, k Keys, source, id string) (Found, error) {
	switch {
	case source == "igdb" && k.IGDBClientID != "" && k.IGDBClientSecret != "":
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return Found{}, errors.New("not an IGDB id")
		}
		got, err := l.igdbGames(ctx, k, fmt.Sprintf("fields %s; where id = %d; limit 1;", igdbFields, n))
		if err != nil {
			return Found{}, err
		}
		if len(got) == 0 {
			return Found{}, errNotThere
		}
		return got[0], nil
	case source == "rawg" && k.RAWGKey != "":
		return l.rawgGet(ctx, k, id)
	case source != "igdb" && source != "rawg":
		return Found{}, errors.New("unknown game service " + source)
	}
	return Found{}, fmt.Errorf("the %s keys are not set any more", strings.ToUpper(source))
}

var errNotThere = errors.New("the game service does not have that game")

// apicalypse makes a name safe inside an IGDB query string.
func apicalypse(s string) string {
	return strings.NewReplacer(`\`, " ", `"`, " ", ";", " ").Replace(s)
}

const igdbFields = "name,first_release_date,summary,cover.image_id,platforms.name,genres.name"

type igdbGame struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	First   int64  `json:"first_release_date"`
	Summary string `json:"summary"`
	Cover   *struct {
		ImageID string `json:"image_id"`
	} `json:"cover"`
	Platforms []struct {
		Name string `json:"name"`
	} `json:"platforms"`
	Genres []struct {
		Name string `json:"name"`
	} `json:"genres"`
}

func (l *Lookup) igdbGames(ctx context.Context, k Keys, body string) ([]Found, error) {
	tok, err := l.igdbToken(ctx, k)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, or(l.IGDB, IGDBBase)+"/games", strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Client-ID", k.IGDBClientID)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	b, status, err := l.do(ctx, "games_igdb", req)
	if status == http.StatusUnauthorized {
		l.forgetToken()
	}
	if err != nil {
		return nil, err
	}
	var raw []igdbGame
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("IGDB answered something unreadable: %w", err)
	}
	out := make([]Found, 0, len(raw))
	for _, g := range raw {
		f := Found{Source: "igdb", SourceID: strconv.FormatInt(g.ID, 10), Name: g.Name, Summary: g.Summary}
		if g.First > 0 {
			t := time.Unix(g.First, 0).UTC()
			f.Year, f.Released = t.Year(), t.Format("2006-01-02")
		}
		if g.Cover != nil && g.Cover.ImageID != "" {
			f.CoverURL = igdbCover + url.PathEscape(g.Cover.ImageID) + ".jpg"
		}
		var names []string
		for _, p := range g.Platforms {
			names = append(names, p.Name)
		}
		f.Platforms = platformsIn(names)
		for _, ge := range g.Genres {
			f.Genres = append(f.Genres, ge.Name)
		}
		out = append(out, f)
	}
	return out, nil
}

// igdbToken is the app token Twitch gives for the client ID and secret,
// kept until shortly before it ends.
func (l *Lookup) igdbToken(ctx context.Context, k Keys) (string, error) {
	sum := sha256.Sum256([]byte(k.IGDBClientID + "\x00" + k.IGDBClientSecret))
	who := hex.EncodeToString(sum[:])
	l.mu.Lock()
	if l.token != "" && l.tokenFor == who && time.Now().Before(l.tokenUntil) {
		t := l.token
		l.mu.Unlock()
		return t, nil
	}
	l.mu.Unlock()
	form := url.Values{"client_id": {k.IGDBClientID}, "client_secret": {k.IGDBClientSecret}, "grant_type": {"client_credentials"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, or(l.TokenURL, TwitchTokenURL), strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	b, status, err := l.do(ctx, "games_twitch", req)
	if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "", errors.New("Twitch refused the IGDB client ID or secret; check them under Settings > Games")
	}
	if err != nil {
		return "", err
	}
	var t struct {
		Token   string `json:"access_token"`
		Expires int64  `json:"expires_in"`
	}
	if json.Unmarshal(b, &t) != nil || t.Token == "" {
		return "", errors.New("Twitch gave no IGDB token")
	}
	life := time.Duration(t.Expires) * time.Second
	if life <= 0 || life > 60*24*time.Hour {
		life = 24 * time.Hour
	}
	l.mu.Lock()
	l.token, l.tokenFor, l.tokenUntil = t.Token, who, time.Now().Add(life-5*time.Minute)
	l.mu.Unlock()
	return t.Token, nil
}

func (l *Lookup) forgetToken() {
	l.mu.Lock()
	l.token = ""
	l.mu.Unlock()
}

type rawgGame struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Released   string `json:"released"`
	Background string `json:"background_image"`
	Desc       string `json:"description_raw"`
	Platforms  []struct {
		Platform struct {
			Name string `json:"name"`
		} `json:"platform"`
	} `json:"platforms"`
	Genres []struct {
		Name string `json:"name"`
	} `json:"genres"`
}

func (g rawgGame) found() Found {
	f := Found{Source: "rawg", SourceID: strconv.FormatInt(g.ID, 10), Name: g.Name, Summary: g.Desc, CoverURL: g.Background}
	if len(g.Released) >= 4 {
		f.Released = g.Released
		f.Year, _ = strconv.Atoi(g.Released[:4])
	}
	var names []string
	for _, p := range g.Platforms {
		names = append(names, p.Platform.Name)
	}
	f.Platforms = platformsIn(names)
	for _, ge := range g.Genres {
		f.Genres = append(f.Genres, ge.Name)
	}
	return f
}

func (l *Lookup) rawgSearch(ctx context.Context, k Keys, v url.Values) ([]Found, error) {
	v.Set("key", k.RAWGKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, or(l.RAWG, RAWGBase)+"/games?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	b, _, err := l.do(ctx, "games_rawg", req)
	if err != nil {
		return nil, err
	}
	var page struct {
		Results []rawgGame `json:"results"`
	}
	if err := json.Unmarshal(b, &page); err != nil {
		return nil, fmt.Errorf("RAWG answered something unreadable: %w", err)
	}
	out := make([]Found, 0, len(page.Results))
	for _, g := range page.Results {
		out = append(out, g.found())
	}
	return out, nil
}

func (l *Lookup) rawgGet(ctx context.Context, k Keys, id string) (Found, error) {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return Found{}, errors.New("not a RAWG id")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, or(l.RAWG, RAWGBase)+"/games/"+id+"?"+url.Values{"key": {k.RAWGKey}}.Encode(), nil)
	if err != nil {
		return Found{}, err
	}
	b, status, err := l.do(ctx, "games_rawg", req)
	if status == http.StatusNotFound {
		return Found{}, errNotThere
	}
	if err != nil {
		return Found{}, err
	}
	var g rawgGame
	if err := json.Unmarshal(b, &g); err != nil {
		return Found{}, fmt.Errorf("RAWG answered something unreadable: %w", err)
	}
	return g.found(), nil
}

// do sends one request through the outbound breaker and reads at most
// maxAnswer. A status other than 2xx is an error that names the service
// and never the address, which holds a key for RAWG.
func (l *Lookup) do(ctx context.Context, kind string, req *http.Request) ([]byte, int, error) {
	op, err := outbound.Begin(ctx, outbound.Target{Kind: kind, Identity: []string{req.URL.Host}})
	if err != nil {
		return nil, 0, err
	}
	outcome := outbound.Canceled
	defer func() { op.Finish(outcome) }()
	actx, cancel := op.AttemptContext(ctx, 20*time.Second)
	defer cancel()
	req = req.WithContext(actx)
	req.Header.Set("User-Agent", or(l.UserAgent, "HolyArrs"))
	who := map[string]string{"games_igdb": "IGDB", "games_twitch": "Twitch", "games_rawg": "RAWG"}[kind]
	resp, err := l.client().Do(req)
	if err != nil {
		outcome = outbound.HTTPOutcome(0, err, ctx)
		return nil, 0, fmt.Errorf("%s did not answer", who)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	outcome = outbound.HTTPOutcome(resp.StatusCode, err, ctx)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("%s's answer was cut off", who)
	}
	if len(b) > maxAnswer {
		outcome = outbound.TerminalFailure
		return nil, resp.StatusCode, fmt.Errorf("%s's answer was too big", who)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := fmt.Sprintf("%s answered %d", who, resp.StatusCode)
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			msg += ": check the key under Settings > Games"
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			msg += ": too many lookups, try again soon"
		}
		return nil, resp.StatusCode, errors.New(msg)
	}
	return bytes.TrimSpace(b), resp.StatusCode, nil
}
