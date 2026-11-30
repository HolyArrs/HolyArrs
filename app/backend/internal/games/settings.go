package games

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// The settings group the module owns, and its keys.
const (
	settingGroup  = "games"
	keyOptions    = "options"
	keyIGDBSecret = "igdb_client_secret"
	keyRAWG       = "rawg_key"
)

// Settings are the Games choices (Settings > Games). The two keys are
// written only: an answer says whether each is set, never what it is.
type Settings struct {
	// Folder is where finished games are placed, one folder per platform.
	Folder string `json:"folder"`
	Place  string `json:"place"`
	// Category is the Downloader category game downloads go in, apart from
	// movies and shows so nothing tries to match them to Library titles.
	Category    string `json:"category"`
	AutoSearch  bool   `json:"auto_search"`
	SearchHours int    `json:"search_hours"`
	Platform    string `json:"platform"`
	// Prefer is "", torrent or usenet.
	Prefer     string   `json:"prefer"`
	MinSeeders int      `json:"min_seeders"`
	MinSizeMB  int      `json:"min_size_mb"`
	MaxSizeGB  int      `json:"max_size_gb"`
	Preferred  []string `json:"preferred_words"`
	Blocked    []string `json:"blocked_words"`
	// Sources are the Source ids game searches ask; empty asks every
	// Torznab and Newznab Source.
	Sources []int64 `json:"sources"`

	IGDBClientID string `json:"igdb_client_id"`
	// Written only; empty keeps the stored key, "-" removes it.
	IGDBClientSecret string `json:"igdb_client_secret,omitempty"`
	RAWGKey          string `json:"rawg_key,omitempty"`
	IGDBSecretSet    bool   `json:"igdb_client_secret_set"`
	RAWGKeySet       bool   `json:"rawg_key_set"`
	// Lookup says which service lookups use now (igdb, rawg or "").
	Lookup string `json:"lookup"`
}

// DefaultSettings are the choices before anyone saves.
func DefaultSettings() Settings {
	return Settings{Place: PlaceLink, Category: "games", AutoSearch: true, SearchHours: 12, Platform: "pc", MinSeeders: 1, MinSizeMB: 1,
		Preferred: []string{}, Blocked: []string{}, Sources: []int64{}}
}

// SecretStore keeps the two keys encrypted (core/secrets.Vault).
type SecretStore interface {
	SetSetting(ctx context.Context, grp, key, plain string, by database.Actor) error
	Setting(ctx context.Context, grp, key string) (string, error)
}

// readSettings reads the saved choices over the defaults, and says which
// keys are set.
func (s *Service) readSettings(ctx context.Context) (Settings, error) {
	out := DefaultSettings()
	raw, err := database.Setting(ctx, s.Store.Read(), settingGroup, keyOptions)
	if err != nil {
		return out, err
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return DefaultSettings(), fmt.Errorf("games settings unreadable: %w", err)
		}
	}
	out.IGDBClientSecret, out.RAWGKey = "", ""
	k, _ := s.keys(ctx, out)
	out.IGDBSecretSet, out.RAWGKeySet = k.IGDBClientSecret != "", k.RAWGKey != ""
	out.Lookup = k.Which()
	if out.Preferred == nil {
		out.Preferred = []string{}
	}
	if out.Blocked == nil {
		out.Blocked = []string{}
	}
	if out.Sources == nil {
		out.Sources = []int64{}
	}
	return out, nil
}

// keys reads the lookup keys: the client ID from the choices, the secrets
// from the key store.
func (s *Service) keys(ctx context.Context, st Settings) (Keys, error) {
	k := Keys{IGDBClientID: strings.TrimSpace(st.IGDBClientID)}
	if s.Secrets == nil {
		return k, nil
	}
	var err1, err2 error
	k.IGDBClientSecret, err1 = s.Secrets.Setting(ctx, settingGroup, keyIGDBSecret)
	k.RAWGKey, err2 = s.Secrets.Setting(ctx, settingGroup, keyRAWG)
	return k, errors.Join(err1, err2)
}

// lookupKeys are the keys lookups use now.
func (s *Service) lookupKeys(ctx context.Context) (Keys, error) {
	st, err := s.readSettings(ctx)
	if err != nil {
		return Keys{}, err
	}
	return s.keys(ctx, st)
}

// checkSettings cleans a person's choices and refuses ones that cannot work.
func checkSettings(in Settings) (Settings, error) {
	out := in
	out.Folder = strings.TrimSpace(out.Folder)
	if out.Folder != "" {
		if !filepath.IsAbs(out.Folder) {
			return out, errors.New("the Games folder must be a full path, such as /data/games")
		}
		out.Folder = filepath.Clean(out.Folder)
		fi, err := os.Stat(out.Folder)
		if err != nil || !fi.IsDir() {
			return out, fmt.Errorf("HolyArrs cannot see the folder %s; make it first, or check the container's volumes", out.Folder)
		}
	}
	if !slices.Contains([]string{PlaceLink, PlaceCopy, PlaceMove}, out.Place) {
		out.Place = PlaceLink
	}
	out.Category = strings.TrimSpace(out.Category)
	if len(out.Category) > 64 || strings.ContainsAny(out.Category, "/\\") {
		return out, errors.New("the Downloader category may not hold slashes or run past 64 letters")
	}
	if out.SearchHours < 1 {
		out.SearchHours = 1
	}
	if out.SearchHours > 24*14 {
		out.SearchHours = 24 * 14
	}
	if _, ok := PlatformBySlug(out.Platform); !ok {
		out.Platform = "pc"
	}
	if out.Prefer != "torrent" && out.Prefer != "usenet" {
		out.Prefer = ""
	}
	out.MinSeeders = min(max(out.MinSeeders, 0), 1000)
	out.MinSizeMB = min(max(out.MinSizeMB, 0), 1<<20)
	out.MaxSizeGB = min(max(out.MaxSizeGB, 0), 4096)
	clean := func(ws []string) []string {
		res := []string{}
		for _, w := range ws {
			if w = strings.TrimSpace(w); w != "" && len(w) <= 64 && !slices.Contains(res, w) && len(res) < 50 {
				res = append(res, w)
			}
		}
		return res
	}
	out.Preferred, out.Blocked = clean(out.Preferred), clean(out.Blocked)
	if out.Sources == nil {
		out.Sources = []int64{}
	}
	out.IGDBClientID = strings.TrimSpace(out.IGDBClientID)
	if len(out.IGDBClientID) > 200 || len(out.IGDBClientSecret) > 200 || len(out.RAWGKey) > 200 {
		return out, errors.New("a key is too long")
	}
	return out, nil
}

// SaveSettings stores the choices and any key that was sent.
func (s *Service) SaveSettings(ctx context.Context, in Settings, by domain.Actor) (Settings, error) {
	st, err := checkSettings(in)
	if err != nil {
		return st, err
	}
	secret, rawg := strings.TrimSpace(st.IGDBClientSecret), strings.TrimSpace(st.RAWGKey)
	if (secret != "" || rawg != "") && s.Secrets == nil {
		return st, errors.New("this HolyArrs has no key store, so it cannot keep the keys")
	}
	keep := st
	keep.IGDBClientSecret, keep.RAWGKey, keep.IGDBSecretSet, keep.RAWGKeySet, keep.Lookup = "", "", false, false, ""
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		return database.PutSetting(tx, settingGroup, keyOptions, jsonText(keep), by, time.Now())
	}); err != nil {
		return st, err
	}
	for key, v := range map[string]string{keyIGDBSecret: secret, keyRAWG: rawg} {
		switch v {
		case "":
			continue
		case "-":
			v = ""
		}
		if err := s.Secrets.SetSetting(ctx, settingGroup, key, v, by); err != nil {
			return st, err
		}
	}
	return s.readSettings(ctx)
}

// rules are the score's choices from the settings.
func (st Settings) rules() Rules {
	return Rules{Prefer: st.Prefer, MinSeeders: st.MinSeeders, MinSize: int64(st.MinSizeMB) << 20, MaxSize: int64(st.MaxSizeGB) << 30,
		Preferred: st.Preferred, Blocked: st.Blocked}
}
