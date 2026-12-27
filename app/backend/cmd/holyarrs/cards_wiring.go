package main

import (
	"context"
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/plugins"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources/cards"
)

// siteCards puts the saved list of site cards in use and gives what fetches
// newer ones, signed.
func siteCards(c config) *cards.Updater {
	u := &cards.Updater{URL: c.CardListURL, Dir: filepath.Join(c.ConfigDir, "cards")}
	u.Load()
	return u
}

// runSiteCards keeps the list current until ctx ends: on its own only while
// "Add-on updates" is on. Open pages hear when a newer one came.
func runSiteCards(ctx context.Context, u *cards.Updater, pe *plugins.Engine, hub *webserver.LiveHub) {
	u.On = pe.AutoUpdatesOn
	u.Changed = func() { hub.Publish(sources.TopicSites, map[string]any{}) }
	go u.Run(ctx)
}
