package plugins

import (
	"os"
	"strings"
)

// AutoUpdatesOn says whether add-on updates are fetched on their own: the
// plugin list and blocklist every few hours, language packs once a day and
// the site-card list once a day. Off, nothing is fetched until someone opens
// Add-ons or installs something. A saved choice wins; unsaved,
// HOLYARRS_ADDON_UPDATES=off (or false, 0, no) starts it off. The metadata
// setting has no say here.
func (e *Engine) AutoUpdatesOn() bool {
	if e == nil || e.init() != nil {
		return AutoUpdatesEnv()
	}
	if st, err := e.store.Load(); err == nil && st.AutoUpdates != nil {
		return *st.AutoUpdates
	}
	return AutoUpdatesEnv()
}

// AutoUpdatesEnv is the default from HOLYARRS_ADDON_UPDATES: on unless it
// says off.
func AutoUpdatesEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("HOLYARRS_ADDON_UPDATES"))) {
	case "off", "false", "0", "no":
		return false
	}
	return true
}

// SetAutoUpdates keeps the owner's "Add-on updates" choice.
func (e *Engine) SetAutoUpdates(on bool) error {
	if err := e.init(); err != nil {
		return err
	}
	return e.store.update(func(st *State) { st.AutoUpdates = &on })
}
