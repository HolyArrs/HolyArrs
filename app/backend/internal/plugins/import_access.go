package plugins

import (
	"slices"
	"sort"
)

// ChecksImports says id is turned on and granted sources.import-check, so
// it is expected to answer even while it restarts.
func (e *Engine) ChecksImports(id string) bool {
	if e.init() != nil {
		return true
	}
	st, err := e.store.Load()
	if err != nil {
		return true
	}
	p, ok := st.Plugins[id]
	return ok && p.Enabled && slices.Contains(e.GrantedScopes(id), "sources.import-check")
}

// ImportCheckHolders are the plugins that may check imports and whose owner
// chose to hold a download in Review when they cannot answer: turned
// on, approved, and granted sources.import-check.
func (e *Engine) ImportCheckHolders() []string {
	if e.init() != nil {
		return nil
	}
	st, err := e.store.Load()
	if err != nil {
		return nil
	}
	var out []string
	for id, p := range st.Plugins {
		if p.Enabled && p.Approval != nil && p.Approval.ImportCheckHold && slices.Contains(e.GrantedScopes(id), "sources.import-check") {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}
