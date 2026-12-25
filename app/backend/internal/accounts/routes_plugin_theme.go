package accounts

import (
	"maps"
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// pluginThemeView is the owner's theme as a plugin's program reads it: names
// and plain values only, no stylesheet, pictures or file names.
type pluginThemeView struct {
	// Name is "Custom" for a theme the owner made, as on a plugin's page, so
	// words they typed never reach a plugin.
	Name        string            `json:"name"`
	Mode        string            `json:"mode"`
	Light       map[string]string `json:"light,omitempty"`
	Dark        map[string]string `json:"dark,omitempty"`
	Radius      float64           `json:"radius"`
	Fonts       pluginThemeFonts  `json:"fonts"`
	ColourBlind bool              `json:"colour_blind"`
}

type pluginThemeFonts struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// pluginReadsTheme answers a plugin with the theme the owner sees now, so
// what it makes outside its page (an email, a picture) can match.
func (a *Auth) pluginReadsTheme(w http.ResponseWriter, r *http.Request) {
	who, ok := webserver.From(r.Context())
	if !ok || who.Via != "plugin" || who.UserID != 0 {
		fail(w, http.StatusForbidden, "only a running plugin calls this")
		return
	}
	v, err := a.shownTheme(r, OwnerID(r.Context(), a.s.Read()))
	if err != nil {
		webserver.Internal(w, "accounts", err)
		return
	}
	writeJSON(w, http.StatusOK, a.themeForPlugin(v))
}

// statusColours are the four the web app shows instead of any theme's when
// someone turns on colour-blind status colours (COLOUR_BLIND in theme-apply.ts).
var statusColours = map[string]map[string]string{
	"light": {"ok": "#0063a6", "wait": "#8a6d00", "fail": "#b34700", "info": "#9a3d78"},
	"dark":  {"ok": "#56b4e9", "wait": "#f0e442", "fail": "#ff8c42", "info": "#e19ccb"},
}

func (a *Auth) themeForPlugin(v myThemeView) pluginThemeView {
	t := builtIn[0]
	if v.Theme != nil {
		t = *v.Theme
	} else if b, ok := BuiltInTheme(v.Pick.ID); ok {
		t = b
	} else if p, ok := a.packTheme(v.Pick.ID); ok {
		t = p.Theme
	}
	out := pluginThemeView{Name: t.Name, Mode: v.Pick.Mode, Light: themeColours(t, t.Light, "light", v.Pick), Dark: themeColours(t, t.Dark, "dark", v.Pick),
		Radius: t.Shape.Radius, Fonts: pluginThemeFonts{Title: t.Type.Display, Text: t.Type.UI}, ColourBlind: v.Pick.ColourBlind}
	if v.Pick.Mine > 0 {
		out.Name = "Custom"
	}
	// A theme with one mode only is always shown in that one.
	if t.Light == nil {
		out.Mode = "dark"
	} else if t.Dark == nil {
		out.Mode = "light"
	}
	return out
}

// themeColours is a palette of t as the web app paints it for pick: their own
// accent in place, with accent-coloured words that can be read, their status
// colours, and the accent-fill that words in on-accent are put on.
func themeColours(t ThemeFile, pal map[string]string, mode string, pick ThemePick) map[string]string {
	if pal == nil {
		return nil
	}
	out, parsed := maps.Clone(pal), map[string]rgba{}
	if pick.ColourBlind {
		maps.Copy(out, statusColours[mode])
	}
	if pick.Accent != "" {
		out["accent"] = pick.Accent
	}
	for k, s := range out {
		if c, ok := parseColour(s); ok {
			parsed[k] = c
		}
	}
	if pick.Accent != "" {
		out["accent-text"] = formatColour(autoColour("accent-text", parsed, mode))
	}
	out["accent-fill"] = formatColour(accentFill(t, mode, parsed["accent"]))
	return out
}

// accentFill is the accent darkened by the theme's amount, and in the web
// app's steps until white words on it can be read (theme-apply.ts).
func accentFill(t ThemeFile, mode string, c rgba) rgba {
	own, _ := t.Overrides[mode].(map[string]any)
	decor, _ := own["decor"].(map[string]any)
	share, ok := decor["accentFill"].(float64)
	if !ok {
		if share, ok = t.Decor["accentFill"].(float64); !ok {
			share = 88
		}
	}
	at := func() rgba { return rgba{c[0] * share / 100, c[1] * share / 100, c[2] * share / 100, 1} }
	for share > 40 && colourContrast(rgba{255, 255, 255, 1}, at()) < 4.5 {
		share -= 2
	}
	f := at()
	return rgba{jsRound(f[0]), jsRound(f[1]), jsRound(f[2]), 1}
}
