package main

import (
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
	"github.com/HolyArrs/holyarrs/app/backend/internal/downloads"
	"github.com/HolyArrs/holyarrs/app/backend/internal/games"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// gamesLookup is the IGDB and RAWG client: public addresses only, as every
// outside lookup.
func gamesLookup(version string) *games.Lookup {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil // the policy must see the real address
	t.DialContext = outbound.PolicyDialer(outbound.PublicOnly).DialContext
	return &games.Lookup{HTTP: &http.Client{Transport: t}, UserAgent: metadata.UserAgentFor(version)}
}

// wireGames joins the Games module to the searcher and the Downloads
// manager, looked up on each use since tests swap them.
func (s *services) wireGames() {
	if s.Games == nil {
		s.Games = &games.Service{Store: s.Store, Lookup: gamesLookup(s.Version)}
		if s.Secrets != nil {
			s.Games.Secrets = s.Secrets // a nil vault must stay a nil SecretStore
		}
	}
	if s.Games.Search == nil {
		s.Games.Search = func() games.Searcher {
			if s.Search == nil {
				return nil
			}
			return s.Search
		}
	}
	if s.Games.Downloads == nil {
		s.Games.Downloads = func() games.Sender {
			if s.Downloads == nil {
				return nil
			}
			return s.Downloads
		}
	}
}

// gameHandlers serves the Games routes.
func (a *handlers) gameHandlers() *games.Handlers {
	return &games.Handlers{Service: a.s.Games}
}

// The Games module asks these for its searches and sends.
var (
	_ games.Searcher = (*sources.Searcher)(nil)
	_ games.Sender   = (*downloads.Manager)(nil)
)
