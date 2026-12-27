package main

import (
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/sources/cards"
)

// siteCards puts the saved list of site cards in use and gives what fetches
// newer ones, signed.
func siteCards(c config) *cards.Updater {
	u := &cards.Updater{URL: c.CardListURL, Dir: filepath.Join(c.ConfigDir, "cards")}
	u.Load()
	return u
}
