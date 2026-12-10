package accounts

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// themes/ holds schema.json and the built-in themes. The web app keeps the
// same files in lib/accounts/themes; a test checks the copies agree.
//
//go:embed themes/*.json
var themeFiles embed.FS

// themeSchema is themes/schema.json: string lists are choices (first is
// the default), number lists are min, max and default.
type themeSchema struct {
	MaxBytes    int      `json:"maxBytes"`
	IDPattern   string   `json:"idPattern"`
	NameMax     int      `json:"nameMax"`
	AuthorMax   int      `json:"authorMax"`
	VersionMax  int      `json:"versionMax"`
	Palette     []string `json:"palette"`
	MustRead    []string `json:"mustRead"`
	ReadOn      []string `json:"readOn"`
	MinContrast float64  `json:"minContrast"`
	Type        struct {
		Display   []string  `json:"display"`
		UI        []string  `json:"ui"`
		Weight    []float64 `json:"weight"`
		Uppercase bool      `json:"uppercase"`
		Tracking  []float64 `json:"tracking"`
	} `json:"type"`
	Shape struct {
		Radius []float64 `json:"radius"`
		Border []float64 `json:"border"`
		Shadow []string  `json:"shadow"`
	} `json:"shape"`
	Effects struct {
		Glass   bool     `json:"glass"`
		Glow    bool     `json:"glow"`
		Pattern []string `json:"pattern"`
		Motion  []string `json:"motion"`
	} `json:"effects"`
}

// ThemeFile is a checked theme: data only, no CSS, code or addresses.
type ThemeFile struct {
	Format  int               `json:"format"`
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Author  string            `json:"author"`
	Version string            `json:"version"`
	Light   map[string]string `json:"light,omitempty"`
	Dark    map[string]string `json:"dark,omitempty"`
	Type    themeType         `json:"type"`
	Shape   themeShape        `json:"shape"`
	Effects themeEffects      `json:"effects"`
}

type themeType struct {
	Display   string  `json:"display"`
	UI        string  `json:"ui"`
	Weight    float64 `json:"weight"`
	Uppercase bool    `json:"uppercase"`
	Tracking  float64 `json:"tracking"`
}

type themeShape struct {
	Radius float64 `json:"radius"`
	Border float64 `json:"border"`
	Shadow string  `json:"shadow"`
}

type themeEffects struct {
	Glass   bool   `json:"glass"`
	Glow    bool   `json:"glow"`
	Pattern string `json:"pattern"`
	Motion  string `json:"motion"`
}

// ThemeNudge is one value the check changed: text too faint to read, or a
// colour it could not read at all.
type ThemeNudge struct {
	Mode string `json:"mode"`
	Key  string `json:"key"`
	From string `json:"from"`
	To   string `json:"to"`
}

type rgba [4]float64

var (
	themeRules   = loadThemeSchema()
	themeIDRe    = regexp.MustCompile(themeRules.IDPattern)
	builtIn      = loadBuiltIns()
	hexColourRe  = regexp.MustCompile(`^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$`)
	funcColourRe = regexp.MustCompile(`^(rgba?|hsla?)\(([^()]*)\)$`)
	colourPartRe = regexp.MustCompile(`^-?(\d+\.?\d*|\.\d+)(%|deg)?$`)
	colourSepRe  = regexp.MustCompile(`\s*[,/]\s*|\s+`)
)

var errThemeTooBig = errors.New("too big")

// BuiltInTheme is a built-in theme by id.
func BuiltInTheme(id string) (ThemeFile, bool) {
	for _, t := range builtIn {
		if t.ID == id {
			return t, true
		}
	}
	return ThemeFile{}, false
}

// CheckTheme cleans a theme file the way the web app does (lib/accounts/
// theme-file.ts): unknown keys dropped, colours parsed, numbers clamped,
// and text nudged until it reads at the minimum contrast.
func CheckTheme(b []byte) (ThemeFile, []ThemeNudge, error) {
	if len(b) > themeRules.MaxBytes {
		return ThemeFile{}, nil, errThemeTooBig
	}
	var raw map[string]any
	d := json.NewDecoder(bytes.NewReader(b))
	if err := d.Decode(&raw); err != nil || raw == nil {
		return ThemeFile{}, nil, errors.New("not a theme file")
	}
	id, _ := raw["id"].(string)
	id = strings.ToLower(strings.TrimSpace(id))
	if !themeIDRe.MatchString(id) {
		return ThemeFile{}, nil, errors.New("bad id")
	}
	name := themeText(raw["name"], themeRules.NameMax)
	if name == "" {
		return ThemeFile{}, nil, errors.New("no name")
	}
	ty, sh, ef := themeObj(raw["type"]), themeObj(raw["shape"]), themeObj(raw["effects"])
	t := ThemeFile{
		Format:  1,
		ID:      id,
		Name:    name,
		Author:  themeText(raw["author"], themeRules.AuthorMax),
		Version: themeText(raw["version"], themeRules.VersionMax),
		Type: themeType{
			Display:   themePick(ty["display"], themeRules.Type.Display),
			UI:        themePick(ty["ui"], themeRules.Type.UI),
			Weight:    math.Round(themeNum(ty["weight"], themeRules.Type.Weight)/100) * 100,
			Uppercase: themeBool(ty["uppercase"], themeRules.Type.Uppercase),
			Tracking:  math.Round(themeNum(ty["tracking"], themeRules.Type.Tracking)*1000) / 1000,
		},
		Shape: themeShape{
			Radius: math.Round(themeNum(sh["radius"], themeRules.Shape.Radius)),
			Border: math.Round(themeNum(sh["border"], themeRules.Shape.Border)),
			Shadow: themePick(sh["shadow"], themeRules.Shape.Shadow),
		},
		Effects: themeEffects{
			Glass:   themeBool(ef["glass"], themeRules.Effects.Glass),
			Glow:    themeBool(ef["glow"], themeRules.Effects.Glow),
			Pattern: themePick(ef["pattern"], themeRules.Effects.Pattern),
			Motion:  themePick(ef["motion"], themeRules.Effects.Motion),
		},
	}
	var nudged []ThemeNudge
	if m, ok := raw["light"].(map[string]any); ok {
		t.Light = themePalette(m, "light", &nudged)
	}
	if m, ok := raw["dark"].(map[string]any); ok {
		t.Dark = themePalette(m, "dark", &nudged)
	}
	if t.Light == nil && t.Dark == nil {
		return ThemeFile{}, nil, errors.New("no colours")
	}
	return t, nudged, nil
}

// parseColour reads a CSS colour written as hex, rgb() or hsl().
func parseColour(s string) (rgba, bool) {
	if len(s) > 48 {
		return rgba{}, false
	}
	v := strings.ToLower(strings.TrimSpace(s))
	if m := hexColourRe.FindStringSubmatch(v); m != nil {
		h := m[1]
		if len(h) <= 4 {
			var e strings.Builder
			for _, c := range h {
				e.WriteRune(c)
				e.WriteRune(c)
			}
			h = e.String()
		}
		n := func(i int) float64 { x, _ := strconv.ParseUint(h[i:i+2], 16, 8); return float64(x) }
		a := 1.0
		if len(h) == 8 {
			a = n(6) / 255
		}
		return rgba{n(0), n(2), n(4), a}, true
	}
	m := funcColourRe.FindStringSubmatch(v)
	if m == nil {
		return rgba{}, false
	}
	parts := colourSepRe.Split(strings.TrimSpace(m[2]), -1)
	if len(parts) != 3 && len(parts) != 4 {
		return rgba{}, false
	}
	for _, p := range parts {
		if !colourPartRe.MatchString(p) {
			return rgba{}, false
		}
	}
	val := func(p string, scale float64) float64 {
		f, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSuffix(p, "%"), "deg"), 64)
		if strings.HasSuffix(p, "%") {
			return f / 100 * scale
		}
		return f
	}
	a := 1.0
	if len(parts) == 4 {
		a = clampF(val(parts[3], 1), 0, 1)
	}
	if strings.HasPrefix(m[1], "rgb") {
		return rgba{jsRound(clampF(val(parts[0], 255), 0, 255)), jsRound(clampF(val(parts[1], 255), 0, 255)), jsRound(clampF(val(parts[2], 255), 0, 255)), a}, true
	}
	h := math.Mod(math.Mod(val(parts[0], 1), 360)+360, 360)
	r, g, b := hslRGB(h, clampF(val(parts[1], 1), 0, 1), clampF(val(parts[2], 1), 0, 1))
	return rgba{jsRound(r), jsRound(g), jsRound(b), a}, true
}

// formatColour writes #rrggbb, or rgb(r g b / n%) when see-through.
func formatColour(c rgba) string {
	if c[3] >= 1 {
		return fmt.Sprintf("#%02x%02x%02x", int(c[0]), int(c[1]), int(c[2]))
	}
	return fmt.Sprintf("rgb(%d %d %d / %d%%)", int(c[0]), int(c[1]), int(c[2]), int(jsRound(c[3]*100)))
}

// colourContrast is the WCAG contrast of two opaque colours.
func colourContrast(a, b rgba) float64 {
	x, y := luminance(a), luminance(b)
	return (math.Max(x, y) + 0.05) / (math.Min(x, y) + 0.05)
}

// nudgeColour lightens or darkens fg in 1% lightness steps until it
// reaches min on every bg.
func nudgeColour(fg rgba, bgs []rgba, min float64) rgba {
	lighter := luminance(bgs[0]) < 0.18
	h, s, l0 := rgbHSL(over(fg, bgs[0]))
	c := fg
	reads := func() bool {
		for _, b := range bgs {
			if colourContrast(over(c, b), b) < min {
				return false
			}
		}
		return true
	}
	for i := 1; i <= 100 && !reads(); i++ {
		step := float64(i) / 100
		if !lighter {
			step = -step
		}
		r, g, b := hslRGB(h, s, clampF(l0+step, 0, 1))
		c = rgba{jsRound(r), jsRound(g), jsRound(b), 1}
	}
	return c
}

func themePalette(raw map[string]any, mode string, nudged *[]ThemeNudge) map[string]string {
	base := builtIn[0].Light
	if mode == "dark" {
		base = builtIn[0].Dark
	}
	parsed := map[string]rgba{}
	for _, k := range themeRules.Palette {
		s, isStr := raw[k].(string)
		c, ok := parseColour(s)
		if !isStr || !ok {
			c, _ = parseColour(base[k])
			if v, there := raw[k]; there {
				from := fmt.Sprint(v)
				if len(from) > 48 {
					from = from[:48]
				}
				*nudged = append(*nudged, ThemeNudge{mode, k, from, base[k]})
			}
		}
		parsed[k] = c
	}
	// Backgrounds are read as solid: a see-through page colour would show whatever is behind the app.
	var bgs []rgba
	for _, k := range themeRules.ReadOn {
		c := parsed[k]
		c[3] = 1
		parsed[k] = c
		bgs = append(bgs, c)
	}
	for _, k := range themeRules.MustRead {
		fixed := nudgeColour(parsed[k], bgs, themeRules.MinContrast)
		if fixed != parsed[k] {
			*nudged = append(*nudged, ThemeNudge{mode, k, formatColour(parsed[k]), formatColour(fixed)})
		}
		parsed[k] = fixed
	}
	out := map[string]string{}
	for _, k := range themeRules.Palette {
		out[k] = formatColour(parsed[k])
	}
	return out
}

func over(c, bg rgba) rgba {
	if c[3] >= 1 {
		return rgba{c[0], c[1], c[2], 1}
	}
	a := c[3]
	return rgba{jsRound(c[0]*a + bg[0]*(1-a)), jsRound(c[1]*a + bg[1]*(1-a)), jsRound(c[2]*a + bg[2]*(1-a)), 1}
}

func luminance(c rgba) float64 {
	f := func(v float64) float64 {
		v /= 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c[0]) + 0.7152*f(c[1]) + 0.0722*f(c[2])
}

func rgbHSL(c rgba) (float64, float64, float64) {
	r, g, b := c[0]/255, c[1]/255, c[2]/255
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l := (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	s := d / (mx + mn)
	if l > 0.5 {
		s = d / (2 - mx - mn)
	}
	var h float64
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, l
}

func hslRGB(h, s, l float64) (float64, float64, float64) {
	a := s * math.Min(l, 1-l)
	f := func(n float64) float64 {
		k := math.Mod(n+h/30, 12)
		return l - a*math.Max(-1, math.Min(math.Min(k-3, 9-k), 1))
	}
	return f(0) * 255, f(8) * 255, f(4) * 255
}

// jsRound rounds halves up, as the web app's Math.round does.
func jsRound(v float64) float64 { return math.Floor(v + 0.5) }

func clampF(v, lo, hi float64) float64 { return math.Min(hi, math.Max(lo, v)) }

func themeText(v any, max int) string {
	s, _ := v.(string)
	// Control and hidden format characters never reach the page.
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cc, r) || unicode.Is(unicode.Cf, r) || r == '<' || r == '>' {
			return -1
		}
		return r
	}, s)
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		r = r[:max]
	}
	return strings.TrimSpace(string(r))
}

func themePick(v any, list []string) string {
	s, _ := v.(string)
	for _, x := range list {
		if x == s {
			return s
		}
	}
	return list[0]
}

func themeNum(v any, lim []float64) float64 {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return lim[2]
	}
	return clampF(f, lim[0], lim[1])
}

func themeBool(v any, def bool) bool {
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}

func themeObj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func loadThemeSchema() themeSchema {
	b, err := themeFiles.ReadFile("themes/schema.json")
	if err != nil {
		panic("themes/schema.json: " + err.Error())
	}
	var s themeSchema
	if err := json.Unmarshal(b, &s); err != nil {
		panic("themes/schema.json: " + err.Error())
	}
	return s
}

func loadBuiltIns() []ThemeFile {
	var out []ThemeFile
	for _, id := range []string{"holyarrs", "oled-black", "neon", "emerald", "holiday", "retro", "paper", "high-contrast"} {
		b, err := themeFiles.ReadFile("themes/" + id + ".json")
		if err != nil {
			panic("themes/" + id + ".json: " + err.Error())
		}
		var t ThemeFile
		if err := json.Unmarshal(b, &t); err != nil {
			panic("themes/" + id + ".json: " + err.Error())
		}
		out = append(out, t)
	}
	return out
}
