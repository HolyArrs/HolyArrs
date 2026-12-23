package arrapi

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"math"
	"net/http"
	"reflect"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// The settings objects of the old apps that Profilarr pushes: delay rules,
// the size table, media switches and naming. Each is kept as sent, so an
// app reads back what it wrote. Where HolyArrs has the same setting, it is
// applied too:
//
//   - the default delay rule (id 1) sets the protocol preference, both
//     waits and the skip-wait switch of the Pick rules sent to this side
//     (only one protocol on becomes a preference for it);
//   - the size table sets per-minute size limits per quality step on those
//     Pick rules (several old qualities on one step take the widest pair);
//   - the repack choice of the media switches sets their fixed re-release
//     rule;
//   - naming sets HolyArrs's rename switch and its colon, illegal-character
//     and multi-episode choices, for both sides.
//
// Extra delay rules, rename patterns (written in the old apps' words) and
// every other media switch are kept and answered back but change nothing.

type obj = map[string]any

// readJSONBody reads a JSON body (object or list) into v. It returns false
// after sending a 400.
func readJSONBody(w http.ResponseWriter, r *http.Request, v any) bool {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bodyMax))
	if err == nil {
		err = json.Unmarshal(b, v)
	}
	if o, ok := v.(*obj); err == nil && ok && *o == nil {
		err = io.ErrUnexpectedEOF // null: there is no object to keep
	}
	if err != nil {
		message(w, http.StatusBadRequest, "the body is not valid JSON for this route")
		return false
	}
	return true
}

// num reads a JSON number, or a number written as text; 0 otherwise.
func num(v any) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int64:
		return float64(n)
	}
	return fieldNum(v)
}

func flag(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

// sameID reports whether a stored object has this id.
func sameID(o obj, id int64) bool { return int64(num(o["id"])) == id }

// sideConfig is what this side was sent that changes Pick rules; nil when
// never sent.
type sideConfig struct {
	delay obj
	sizes []obj
	media obj
	// only, when set, limits fold to the one kind of setting that was just
	// sent ("delay", "sizes" or "media"), so a settings call does not apply
	// the others again. steps, when set, limits the sizes to the quality
	// steps whose rows that call changed.
	only  string
	steps map[string]bool
}

func (h *handler) loadConfig(ctx context.Context) (sideConfig, error) {
	var c sideConfig
	var rules []obj
	if _, err := readConfig(ctx, h.Store, h.side, "delay", &rules); err != nil {
		return c, err
	}
	for _, o := range rules {
		if sameID(o, 1) {
			c.delay = o
		}
	}
	if _, err := readConfig(ctx, h.Store, h.side, "sizes", &c.sizes); err != nil {
		return c, err
	}
	_, err := readConfig(ctx, h.Store, h.side, "media", &c.media)
	return c, err
}

// fold puts what c maps onto into a Pick rules body.
func (c sideConfig) fold(b *mediafiles.PickRulesBody) {
	if d := c.delay; d != nil && (c.only == "" || c.only == "delay") {
		usenet, torrent := flag(d["enableUsenet"], true), flag(d["enableTorrent"], true)
		prefer, _ := d["preferredProtocol"].(string)
		switch {
		case usenet && !torrent:
			prefer = "usenet"
		case torrent && !usenet:
			prefer = "torrent"
		case prefer != "usenet" && prefer != "torrent":
			prefer = "either"
		}
		b.Protocol = mediafiles.ProtocolRule{Prefer: prefer, WaitMinutesTorrent: waitOf(d["torrentDelay"]),
			WaitMinutesUsenet: waitOf(d["usenetDelay"]), SkipWaitAtGoodEnough: flag(d["bypassIfHighestQuality"], false)}
	}
	if c.sizes != nil && (c.only == "" || c.only == "sizes") {
		limits := map[string]mediafiles.SizeLimit{}
		for k, v := range b.SizeLimits {
			limits[k] = v
		}
		for step, l := range stepLimits(c.sizes) {
			// A row the call left as it was says nothing new: the limit a
			// rule already has for its step (one an import brought) stays.
			if c.steps == nil || c.steps[step] {
				limits[step] = l
			}
		}
		b.SizeLimits = limits
	}
	if c.media != nil && (c.only == "" || c.only == "media") {
		if mode, ok := properModes[strOf(c.media["downloadPropersAndRepacks"])]; ok {
			b.ProperPolicy = mediafiles.ProperPolicy{Mode: mode}
		}
	}
}

// properModes maps the repack choice to the fixed re-release rule.
var properModes = map[string]string{"preferAndUpgrade": "take_any", "doNotUpgrade": "prefer_only", "doNotPrefer": "ignore"}

func strOf(v any) string { s, _ := v.(string); return s }

// waitOf reads a wait in minutes, held to what Pick rules allow (a week).
func waitOf(v any) int { return int(math.Max(0, math.Min(10080, num(v)))) }

const mib = int64(1) << 20

// noMax stands for "no largest size" on a step that has a smallest one:
// Pick rules want largest >= smallest, and 1 TiB a minute is never reached.
const noMax = int64(1) << 40

// stepLimits turns size-table rows (MB a minute, null or 0 largest for no
// limit) into per-minute limits per quality step.
func stepLimits(rows []obj) map[string]mediafiles.SizeLimit {
	type pair struct{ lo, hi int64 } // hi -1: no limit
	steps := map[string]*pair{}
	ladder := map[string]bool{}
	for _, s := range mediafiles.Ladder {
		ladder[s] = true
	}
	for _, row := range rows {
		q, _ := row["quality"].(obj)
		step := library.QualityStep(cmpOr(strOf(q["name"]), strOf(row["title"])))
		if !ladder[step] {
			continue
		}
		lo, hi := int64(math.Max(0, num(row["minSize"]))*float64(mib)), int64(math.Max(0, num(row["maxSize"]))*float64(mib))
		if hi == 0 {
			hi = -1
		}
		p, ok := steps[step]
		if !ok {
			steps[step] = &pair{lo, hi}
			continue
		}
		p.lo = min(p.lo, lo)
		if p.hi != -1 && (hi == -1 || hi > p.hi) {
			p.hi = hi
		}
	}
	out := map[string]mediafiles.SizeLimit{}
	for step, p := range steps {
		l := mediafiles.SizeLimit{Min: p.lo, Max: p.hi, PerMinute: true}
		switch {
		case p.hi == -1 && p.lo == 0:
			l.Max = 0
		case p.hi == -1 || p.hi < p.lo:
			l.Max = max(noMax, p.lo)
		}
		out[step] = l
	}
	return out
}

// changedSteps are the quality steps of the rows in now that differ from
// the same row of prev, which is how a settings call that sends back the
// table it read changes no Pick rules.
func changedSteps(prev, now []obj) map[string]bool {
	was := map[int64]string{}
	for _, row := range prev {
		b, _ := json.Marshal(row)
		was[int64(num(row["id"]))] = string(b)
	}
	steps := map[string]bool{}
	for _, row := range now {
		if b, _ := json.Marshal(row); was[int64(num(row["id"]))] == string(b) {
			continue
		}
		q, _ := row["quality"].(obj)
		steps[library.QualityStep(cmpOr(strOf(q["name"]), strOf(row["title"])))] = true
	}
	return steps
}

// refold applies one kind of this side's settings to every Pick rules body
// it was sent. A body the checks refuse is logged and left as it was. steps
// limits the sizes to the steps a call changed (nil: all).
func (h *handler) refold(ctx context.Context, r *http.Request, kind string, steps map[string]bool) error {
	c, err := h.loadConfig(ctx)
	if err != nil {
		return err
	}
	c.only, c.steps = kind, steps
	ps, pushed, err := h.listedProfiles(ctx)
	if err != nil {
		return err
	}
	for _, p := range ps {
		if pp, ok := pushed[p.ID]; !ok || pp.Side != h.side {
			continue
		}
		body := p.Body
		c.fold(&body)
		if reflect.DeepEqual(body, p.Body) {
			continue
		}
		if _, err := library.UpdatePickRules(ctx, h.Store, p.ID, library.PickRulesInput{Name: p.Name, Kinds: p.Kinds, Body: body}, actor(r)); err != nil {
			log.Printf("arrapi: settings left Pick rules %d as they were: %v", p.ID, err)
		}
	}
	return nil
}

// saveAndFold stores one settings object and applies it to the Pick rules
// this side was sent. What a call sends back unchanged is stored again but
// applied to nothing, so reading a table and writing it back never undoes
// what an import or the owner set on the rules.
func (h *handler) saveAndFold(w http.ResponseWriter, r *http.Request, kind string, v any) bool {
	ctx := r.Context()
	steps, same, err := h.whatChanged(ctx, kind, v)
	if err == nil {
		err = saveConfig(ctx, h.Store, h.side, kind, v, actor(r))
	}
	if err == nil && !same {
		err = h.refold(ctx, r, kind, steps)
	}
	if err != nil {
		internalError(w, err)
		return false
	}
	return true
}

// whatChanged compares a settings object with the one stored (or, never
// sent, the one listed): same when nothing differs, and for sizes the steps
// whose rows differ.
func (h *handler) whatChanged(ctx context.Context, kind string, v any) (steps map[string]bool, same bool, err error) {
	if kind == "sizes" {
		now, _ := v.([]obj)
		prev, err := h.currentSizes(ctx)
		if err != nil {
			return nil, false, err
		}
		steps = changedSteps(prev, now)
		return steps, len(steps) == 0, nil
	}
	var prev any
	found, err := readConfig(ctx, h.Store, h.side, kind, &prev)
	if err != nil {
		return nil, false, err
	}
	if !found {
		// Never sent: the app reads back its defaults, and sending those
		// back is no change.
		if prev = defaultMedia(); kind == "delay" {
			prev = []obj{defaultDelay()}
		}
	}
	was, _ := json.Marshal(prev)
	now, _ := json.Marshal(v)
	return nil, string(was) == string(now), nil
}
