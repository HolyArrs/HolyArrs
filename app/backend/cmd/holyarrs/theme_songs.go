package main

import (
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// themeSongs builds the theme song finder. Its providers are reached on
// public addresses only.
func themeSongs(s *database.Store, q *jobs.Queue, pc *parts.Control, version string) *library.ThemeSongs {
	library.SetThemeUserAgent("HolyArrs/" + version)
	return &library.ThemeSongs{Store: s, Queue: q, Finder: library.NewThemeFinder(library.ThemerrDBURL, library.TelevisionTunesURL, nil),
		KindOn: func(kind string) bool {
			if kind == "show" {
				return pc.On(parts.Shows)
			}
			return pc.On(parts.Movies)
		}}
}
