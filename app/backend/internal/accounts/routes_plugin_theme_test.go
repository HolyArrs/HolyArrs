package accounts

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

// A plugin's program reads the owner's theme: their own pick with its accent,
// else the server default, and nothing beyond names and plain values.
func TestPluginReadsOwnersTheme(t *testing.T) {
	f := gated(t, Options{})
	own := ownerOf(t, f)
	kid := join(t, f, invite(t, f, own, `{"max_rating":"pg"}`), "kid")
	read := func(scope string) (int, string, pluginThemeView) {
		tok := IssuePluginToken("letter", []string{scope})
		defer RevokePluginToken("letter")
		resp, out := call(t, http.DefaultClient, "GET", f.srv.URL+"/api/v1/plugin-hooks/theme", "", map[string]string{"Authorization": "Bearer " + tok})
		var v pluginThemeView
		_ = json.Unmarshal([]byte(out), &v)
		return resp.StatusCode, out, v
	}
	theme := func() pluginThemeView {
		t.Helper()
		code, out, v := read("system.theme.read")
		if code != 200 {
			t.Fatalf("theme: %d %s", code, out)
		}
		return v
	}

	if code, _, _ := read("system.health.read"); code != 403 {
		t.Errorf("without the permission: %d", code)
	}
	if resp, _ := own.do(t, f, "GET", "/api/v1/plugin-hooks/theme", ""); resp.StatusCode != 403 {
		t.Errorf("a person: %d", resp.StatusCode)
	}

	// Nothing picked: the built-in default, palette for palette.
	std, _ := BuiltInTheme("holyarrs")
	light, dark := merge(std.Light, map[string]string{"accent-fill": "#ca2f26"}), merge(std.Dark, map[string]string{"accent-fill": "#d63a31"})
	if v := theme(); v.Name != std.Name || v.Mode != "system" || fmt.Sprint(v.Light, v.Dark) != fmt.Sprint(light, dark) || v.Radius != std.Shape.Radius || v.Fonts != (pluginThemeFonts{"geist", "geist"}) || v.ColourBlind {
		t.Fatalf("default: %+v", v)
	}

	// Someone else's pick changes nothing for the plugin.
	kid.do(t, f, "PUT", "/api/v1/my/theme", `{"id":"holyarrs","mode":"dark","accent":"#00ff88"}`)
	if v := theme(); v.Mode != "system" || v.Dark["accent"] != std.Dark["accent"] {
		t.Fatalf("another person's pick: %+v", v)
	}

	// The owner's accent comes with words that can be read on every surface.
	own.do(t, f, "PUT", "/api/v1/my/theme", `{"id":"holyarrs","mode":"light","accent":"#ffee00","colour_blind":true}`)
	v := theme()
	if v.Mode != "light" || !v.ColourBlind || v.Light["ok"] != "#0063a6" || v.Dark["info"] != "#e19ccb" || v.Light["accent"] != "#ffee00" || v.Dark["accent"] != "#ffee00" || v.Light["on-accent"] != std.Light["on-accent"] {
		t.Fatalf("own accent: %+v", v)
	}
	words, _ := parseColour(v.Light["accent-text"])
	for _, k := range themeRules.ReadOn {
		if bg, _ := parseColour(v.Light[k]); colourContrast(words, bg) < themeRules.MinContrast {
			t.Errorf("accent-text %s can't be read on %s", v.Light["accent-text"], k)
		}
	}
	fill, _ := parseColour(v.Light["accent-fill"])
	if onIt, _ := parseColour(v.Light["on-accent"]); colourContrast(onIt, fill) < 4.4 || fill[2] != 0 {
		t.Errorf("on-accent can't be read on accent-fill %s", v.Light["accent-fill"])
	}
	if again := theme(); std.Light["accent"] == "#ffee00" || again.Light["accent-text"] != v.Light["accent-text"] {
		t.Error("the built-in theme was changed")
	}

	// A theme of the owner's own: its values, but not its name or its files.
	resp, out := own.do(t, f, "POST", "/api/v1/my/themes", `{"id":"mine","name":"Private words","dark":{"bg":"#102030","accent":"#40c0a0"},"type":{"display":"serif"},"shape":{"radius":4},"decor":{"logoHat":"idb:hat"}}`)
	var made struct{ ID int64 }
	if _ = json.Unmarshal([]byte(out), &made); resp.StatusCode != 201 {
		t.Fatalf("add: %d %s", resp.StatusCode, out)
	}
	own.do(t, f, "PUT", "/api/v1/my/theme", fmt.Sprintf(`{"id":"mine","mine":%d,"mode":"system"}`, made.ID))
	_, out, v = read("system.theme.read")
	if v.Name != "Custom" || v.Mode != "dark" || v.Light != nil || v.Dark["bg"] != "#102030" || v.Radius != 4 || v.Fonts.Title != "serif" {
		t.Fatalf("own theme: %s", out)
	}
	for _, w := range []string{"Private", "idb:", "decor", "author", "owner"} {
		if strings.Contains(out, w) {
			t.Errorf("the answer has %q: %s", w, out)
		}
	}
	own.do(t, f, "DELETE", fmt.Sprintf("/api/v1/my/themes/%d", made.ID), "")
	if v := theme(); v.Name != std.Name {
		t.Fatalf("after the theme was deleted: %+v", v)
	}
}

// The status colours are the web app's own, read from its file so the two can't
// drift apart.
func TestStatusColoursAreTheWebAppsOwn(t *testing.T) {
	raw, err := os.ReadFile("../../../frontend/src/lib/accounts/theme-apply.ts")
	if err != nil {
		t.Fatal(err)
	}
	for mode, want := range statusColours {
		line := regexp.MustCompile(`(?s)const COLOUR_BLIND\b[^;]*?\b` + mode + `: \{([^}]*)\}`).FindStringSubmatch(string(raw))
		if line == nil {
			t.Fatalf("COLOUR_BLIND has no %s colours", mode)
		}
		got := map[string]string{}
		for _, m := range regexp.MustCompile(`(\w+): '(#\w+)'`).FindAllStringSubmatch(line[1], -1) {
			got[m[1]] = m[2]
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: the web app has %v, plugins get %v", mode, got, want)
		}
	}
}

// Theme packs and plugin themes count too, also as the default an owner
// falls back to.
func TestPluginReadsPackAndPluginThemes(t *testing.T) {
	f := gated(t, Options{})
	own := ownerOf(t, f)
	installFormerBuiltIns(t, f)
	sunset, _, err := CheckTheme([]byte(`{"id":"sunset","name":"Sunset","light":{"bg":"#fff8f0","accent":"#d04020"}}`))
	if err != nil {
		t.Fatal(err)
	}
	on := []PluginTheme{{Plugin: "sun-pack", PluginName: "Sun pack", Theme: sunset}}
	f.a.SetPluginThemes(func() []PluginTheme { return on })
	tok := IssuePluginToken("letter", []string{"system.theme.read"})
	defer RevokePluginToken("letter")
	want := func(when, name, mode, bg string) {
		t.Helper()
		_, out := call(t, http.DefaultClient, "GET", f.srv.URL+"/api/v1/plugin-hooks/theme", "", map[string]string{"Authorization": "Bearer " + tok})
		var v pluginThemeView
		if _ = json.Unmarshal([]byte(out), &v); v.Name != name || v.Mode != mode || v.Light["bg"] != bg {
			t.Errorf("%s: %s", when, out)
		}
	}
	own.do(t, f, "PUT", "/api/v1/my/theme", `{"id":"ocean","mode":"dark"}`)
	want("a pack", "ocean", "dark", "#ffffff")
	own.do(t, f, "PUT", "/api/v1/my/theme", `{"id":"sunset","plugin":"sun-pack","mode":"dark"}`)
	want("a plugin's theme with one mode", "Sunset", "light", "#fff8f0")
	own.do(t, f, "PUT", "/api/v1/settings/theme", `{"id":"matrix","mode":"light"}`)
	on = nil
	want("the plugin is off and the default is a pack", "matrix", "light", "#ffffff")
}

// A theme can ask for a darker fill, for both modes or for one.
func TestAccentFillFollowsTheTheme(t *testing.T) {
	th, _, err := CheckTheme([]byte(`{"id":"x","name":"X","light":{"accent":"#c02020"},"dark":{"accent":"#c02020"},"decor":{"accentFill":50},"overrides":{"dark":{"decor":{"accentFill":75}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string]string{"light": "#601010", "dark": "#901818"} {
		if got := themeColours(th, map[string]string{"accent": "#c02020"}, mode, ThemePick{})["accent-fill"]; got != want {
			t.Errorf("%s: %s, want %s", mode, got, want)
		}
	}
	if themeColours(th, nil, "light", ThemePick{Accent: "#ffee00", ColourBlind: true}) != nil {
		t.Error("a mode the theme lacks got a palette")
	}
}
