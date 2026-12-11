package accounts

import (
	"encoding/json"
	"strings"
	"testing"
)

// An installed theme pack is listed with its asset base, can be picked,
// wins over a plugin theme with the same id, and the pick falls back once
// the pack is removed.
func TestThemePackListAndPick(t *testing.T) {
	f := gated(t, Options{})
	own := ownerOf(t, f)
	b, _ := json.Marshal(map[string]any{"id": "lagoon", "name": "Lagoon", "light": map[string]any{"bg": "#e0f8ff", "text": "#002030"}})
	lagoon, _, err := CheckTheme(b)
	if err != nil {
		t.Fatal(err)
	}
	packs := []PackTheme{{ID: "lagoon", Version: "1.0.0", Source: "repo", AssetBase: "/api/v1/public/theme-assets/lagoon/1.0.0/", Assets: []string{"assets/light.webp"}, Theme: lagoon}}
	f.a.SetThemePacks(func() []PackTheme { return packs })
	f.a.SetPluginThemes(func() []PluginTheme { return []PluginTheme{{Plugin: "sea", PluginName: "Sea", Theme: lagoon}} })

	_, out := own.do(t, f, "GET", "/api/v1/my/themes", "")
	if !strings.Contains(out, `"packs":[{"id":"lagoon","version":"1.0.0","source":"repo","asset_base":"/api/v1/public/theme-assets/lagoon/1.0.0/"`) {
		t.Fatalf("packs not listed: %s", out)
	}
	if !strings.Contains(out, `"plugins":[]`) {
		t.Fatalf("plugin theme with the pack's id still listed: %s", out)
	}
	if resp, out := own.do(t, f, "PUT", "/api/v1/my/theme", `{"id":"lagoon","mode":"light"}`); resp.StatusCode != 200 || !strings.Contains(out, `"theme":{`) {
		t.Fatalf("pick: %d %s", resp.StatusCode, out)
	}
	packs = nil
	if _, out := own.do(t, f, "GET", "/api/v1/my/theme", ""); !strings.Contains(out, `"pick":{"id":"holyarrs"`) {
		t.Fatalf("after remove: %s", out)
	}
	if resp, _ := own.do(t, f, "PUT", "/api/v1/my/theme", `{"id":"lagoon"}`); resp.StatusCode != 400 {
		t.Fatalf("pick of a removed pack: %d", resp.StatusCode)
	}
}
