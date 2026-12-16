package mediaservers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// The history is brought over a page at a time: the browser asks for the next
// one, so nothing runs on after the owner leaves and the key is never saved.
const tautulliPageSize = 100

// An imported play is known by Tautulli's row, so a second import adds nothing.
const tautulliSession = "tautulli:"

// A play HolyArrs recorded itself this close to a Tautulli one is the same play.
const tautulliOverlap = 10 * time.Minute

var (
	errTautulli    = errors.New("Tautulli did not answer. Check the address and the API key")
	errTautulliURL = errors.New("the Tautulli address must be an http or https link, like http://192.168.1.10:8181")
)

// loose reads a value Tautulli sends as a number, a string or nothing.
type loose string

func (v *loose) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*v = ""
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = string(b)
	}
	*v = loose(strings.TrimSpace(s))
	return nil
}

func (v loose) int() int64 {
	n, _ := strconv.ParseFloat(string(v), 64)
	if n < 0 || n > 1e15 {
		return 0
	}
	return int64(n)
}

type tautulliRow struct {
	Row          loose `json:"row_id"`
	Date         loose `json:"date"`
	Started      loose `json:"started"`
	Stopped      loose `json:"stopped"`
	PlayDuration loose `json:"play_duration"`
	Duration     loose `json:"duration"`
	UserID       loose `json:"user_id"`
	User         loose `json:"user"`
	FriendlyName loose `json:"friendly_name"`
	Player       loose `json:"player"`
	MediaType    loose `json:"media_type"`
	Key          loose `json:"rating_key"`
	ShowKey      loose `json:"grandparent_rating_key"`
	Title        loose `json:"title"`
	Show         loose `json:"grandparent_title"`
	Decision     loose `json:"transcode_decision"`
	Live         loose `json:"live"`
}

// tautulliHistory reads one page, oldest first: plays added while the import
// runs go to the end and move nothing already read.
func tautulliHistory(ctx context.Context, address, key string, start int) ([]tautulliRow, int, error) {
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	if checkURL(address) != nil {
		return nil, 0, errTautulliURL
	}
	query := url.Values{
		"apikey": {strings.TrimSpace(key)}, "cmd": {"get_history"}, "grouping": {"0"}, "include_activity": {"0"},
		"order_column": {"date"}, "order_dir": {"asc"}, "start": {strconv.Itoa(start)}, "length": {strconv.Itoa(tautulliPageSize)},
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/api/v2?"+query.Encode(), nil) // External API path
	if err != nil {
		return nil, 0, errTautulliURL
	}
	// Tautulli usually sits on the home network. A redirect would carry the key
	// somewhere else, so none is followed.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = outbound.PolicyDialer(outbound.NotMetadata).DialContext
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, errTautulli // the cause would name the address, key and all
	}
	defer resp.Body.Close()
	var answer struct {
		Response struct {
			Result string `json:"result"`
			Data   struct {
				Total int           `json:"recordsFiltered"`
				Rows  []tautulliRow `json:"data"`
			} `json:"data"`
		} `json:"response"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&answer) != nil || answer.Response.Result != "success" {
		return nil, 0, errTautulli
	}
	return answer.Response.Data.Rows, answer.Response.Data.Total, nil
}

// plexAccounts maps a name to the account number Plex's own sessions report,
// which is not Tautulli's for the server's owner.
func (l *Linker) plexAccounts(ctx context.Context, m domain.MediaServer) (map[string]playbackPerson, error) {
	b, err := l.do(ctx, m, http.MethodGet, "/accounts", nil) // External API path
	if err != nil {
		return nil, err
	}
	var mc struct {
		Accounts []struct {
			ID   string `xml:"id,attr"`
			Name string `xml:"name,attr"`
		} `xml:"Account"`
	}
	if outbound.UnmarshalXML(b, &mc) != nil {
		return nil, errors.New("the server's answer was not a Plex accounts list")
	}
	out := map[string]playbackPerson{}
	for _, a := range mc.Accounts {
		if a.Name != "" {
			out[strings.ToLower(a.Name)] = playbackPerson{Account: a.ID, Name: a.Name}
		}
	}
	return out, nil
}

type plexItemFacts struct {
	guids   []string
	library string
}

// plexFacts reads a movie's or show's outside ids and library. An item that
// left Plex has neither; its plays are still kept under their title. A server
// that did not answer is an error: a play saved unlinked is not read again.
func (l *Linker) plexFacts(ctx context.Context, m domain.MediaServer, key string) (plexItemFacts, error) {
	b, err := l.do(ctx, m, http.MethodGet, "/library/metadata/"+url.PathEscape(key)+"?includeGuids=1", nil) // External API path
	if err != nil {
		var silent noAnswer
		if errors.As(err, &silent) {
			return plexItemFacts{}, err
		}
		return plexItemFacts{}, nil
	}
	type item struct {
		Guids []struct {
			ID string `xml:"id,attr"`
		} `xml:"Guid"`
	}
	var mc struct {
		Library string `xml:"librarySectionTitle,attr"`
		Videos  []item `xml:"Video"`
		Shows   []item `xml:"Directory"`
	}
	if outbound.UnmarshalXML(b, &mc) != nil {
		return plexItemFacts{}, nil
	}
	out := plexItemFacts{library: playbackText(mc.Library, 160)}
	for _, found := range append(mc.Videos, mc.Shows...) {
		out.guids = append(out.guids, guidIDs(found.Guids)...)
	}
	return out, nil
}

type importedPlay struct {
	session, account, item, title, person, device, method, library, kind, factsKey string
	started, stopped                                                               time.Time
	watched                                                                        int64
	guids                                                                          []string
}

// tautulliPlays keeps the finished movie and episode plays of a page.
func tautulliPlays(rows []tautulliRow, accounts map[string]playbackPerson) []importedPlay {
	var out []importedPlay
	for _, r := range rows {
		started := r.Started.int()
		if started == 0 {
			started = r.Date.int()
		}
		kind := string(r.MediaType)
		if (kind != "movie" && kind != "episode") || r.Live.int() == 1 || r.Row.int() == 0 || r.UserID == "" || r.Key == "" ||
			len(r.UserID) > 160 || len(r.Key) > 160 || started == 0 || r.Stopped.int() < started {
			continue
		}
		watched := r.PlayDuration.int()
		if watched == 0 {
			watched = r.Duration.int()
		}
		p := importedPlay{
			session: tautulliSession + strconv.FormatInt(r.Row.int(), 10), account: string(r.UserID), item: string(r.Key),
			title: string(r.Title), person: string(r.FriendlyName), device: string(r.Player), method: "unknown",
			kind: "movie", factsKey: string(r.Key),
			started: time.Unix(started, 0), stopped: time.Unix(r.Stopped.int(), 0),
			watched: min(watched, r.Stopped.int()-started) * 1000,
		}
		if p.person == "" {
			p.person = string(r.User)
		}
		for _, name := range []loose{r.User, r.FriendlyName} {
			if account, ok := accounts[strings.ToLower(string(name))]; ok {
				p.account, p.person = account.Account, account.Name
				break
			}
		}
		switch strings.ToLower(string(r.Decision)) {
		case "direct play":
			p.method = "direct_play"
		case "copy":
			p.method = "direct_stream"
		case "transcode":
			p.method = "transcode"
		}
		if kind == "episode" {
			p.kind, p.factsKey = "show", string(r.ShowKey)
			if r.Show != "" {
				p.title = string(r.Show) + " · " + p.title
			}
		}
		out = append(out, p)
	}
	return out
}

// saveImportedPlays adds the plays not already there and says how many it added.
func saveImportedPlays(ctx context.Context, store *database.Store, server int64, plays []importedPlay) (int, error) {
	added := 0
	err := store.Write(ctx, func(tx *sql.Tx) error {
		added = 0
		keys, err := mediafiles.TitlesBySourceID(ctx, tx)
		if err != nil {
			return err
		}
		for _, p := range plays {
			title := playbackTitle(playbackSample{kind: p.kind, guids: p.guids}, keys)
			res, err := tx.ExecContext(ctx, `INSERT INTO plex_playbacks(media_server_id, session_key, account_key, item_key, title_id,
				title, person, device, method, state, position_ms, duration_ms, watch_ms, started_at, seen_at, ended_at, library)
				SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, 'unknown', 0, 0, ?, ?, ?, ?, ?
				WHERE NOT EXISTS (SELECT 1 FROM plex_playbacks WHERE media_server_id = ? AND (session_key = ?
					OR (session_key NOT LIKE ? AND account_key = ? AND item_key = ? AND started_at <= ? AND seen_at >= ?)))`,
				server, p.session, p.account, p.item, title, playbackText(p.title, 500), playbackText(p.person, 160),
				playbackText(p.device, 160), p.method, p.watched, database.FormatTime(p.started), database.FormatTime(p.stopped),
				database.FormatTime(p.stopped), p.library,
				server, p.session, tautulliSession+"%", p.account, p.item,
				database.FormatTime(p.started.Add(tautulliOverlap)), database.FormatTime(p.started.Add(-tautulliOverlap)))
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			added += int(n)
		}
		return nil
	})
	return added, err
}

type tautulliResult struct {
	// Next is where the following page starts; Done says there is none.
	Next  int  `json:"next"`
	Total int  `json:"total"`
	Added int  `json:"added"`
	Done  bool `json:"done"`
}

func (l *Linker) importTautulli(ctx context.Context, m domain.MediaServer, address, key string, start int) (tautulliResult, error) {
	rows, total, err := tautulliHistory(ctx, address, key, start)
	if err != nil {
		return tautulliResult{}, err
	}
	accounts, err := l.plexAccounts(ctx, m)
	if err != nil {
		return tautulliResult{}, err
	}
	plays := tautulliPlays(rows, accounts)
	facts := map[string]plexItemFacts{}
	for i := range plays {
		item := plays[i].factsKey
		if item == "" {
			continue
		}
		found, ok := facts[item]
		if !ok {
			if found, err = l.plexFacts(ctx, m, item); err != nil {
				return tautulliResult{}, err
			}
			facts[item] = found
		}
		plays[i].guids, plays[i].library = found.guids, found.library
	}
	if err := ctx.Err(); err != nil {
		return tautulliResult{}, err // never save a page half looked up
	}
	added, err := saveImportedPlays(ctx, l.Store, m.ID, plays)
	next := start + len(rows)
	return tautulliResult{Next: next, Total: total, Added: added, Done: len(rows) == 0 || next >= total}, err
}

// importPlayback brings one page of a Tautulli history into a Plex server.
func (h *Handlers) importPlayback(w http.ResponseWriter, r *http.Request) {
	m, ok := h.playbackServer(w, r)
	if !ok {
		return
	}
	if m.Kind != "plex" {
		webserver.Fail(w, http.StatusBadRequest, "Tautulli keeps Plex history only")
		return
	}
	var in struct {
		URL   string `json:"url"`
		Key   string `json:"api_key"`
		Start int    `json:"start"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil || in.URL == "" || in.Key == "" || in.Start < 0 {
		webserver.Fail(w, http.StatusBadRequest, "send the Tautulli url and api_key")
		return
	}
	out, err := h.Linker.importTautulli(r.Context(), m, in.URL, in.Key, in.Start)
	// The two Tautulli lines are written out so they are translated.
	switch {
	case errors.Is(err, errTautulli):
		webserver.Fail(w, http.StatusBadGateway, "Tautulli did not answer. Check the address and the API key")
	case errors.Is(err, errTautulliURL):
		webserver.Fail(w, http.StatusBadRequest, "the Tautulli address must be an http or https link, like http://192.168.1.10:8181")
	case err != nil:
		webserver.Fail(w, http.StatusBadGateway, err.Error())
	default:
		webserver.WriteJSON(w, http.StatusOK, out)
	}
}
