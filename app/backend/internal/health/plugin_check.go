package health

import (
	"context"
	"slices"
)

// pluginChecks is one warning per plugin whose import check (#995) failed
// last time: imports go on without it until it answers again.
func (e *Engine) pluginChecks(ctx context.Context) ([]Result, error) {
	if e.PluginTrouble == nil {
		return nil, nil
	}
	trouble := e.PluginTrouble()
	ids := make([]string, 0, len(trouble))
	for id := range trouble {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var out []Result
	for _, id := range ids {
		out = append(out, Result{Key: "plugin_import_check:" + id, Kind: "plugin_import_check", Subject: id, State: Warning,
			Message: "the plugin could not check a download, so it was imported unchecked: " + trouble[id]})
	}
	return out, nil
}
