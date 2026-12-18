package main

import (
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/sources/cards"
)

// cardUpdates fetches fixed and new site cards between releases, signed.
// The default address falls back to the list's older one; a set address
// is used alone.
func cardUpdates(c config) *cards.Updater {
	u := &cards.Updater{URL: c.CardListURL, Dir: filepath.Join(c.ConfigDir, "cards")}
	if c.CardListURL == cards.DefaultListURL {
		u.Fallback = cards.FallbackListURL
	}
	return u
}
