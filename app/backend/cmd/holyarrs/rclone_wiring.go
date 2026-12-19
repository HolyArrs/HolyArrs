package main

import (
	"log"
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// useRclone turns on rclone Library folders, with the remotes in the
// rclone.conf of the config folder, while the switch is on.
func useRclone(c config) {
	if !startup.FeatureOn(startup.RcloneFolders) {
		return
	}
	if err := library.UseRcloneConfig(filepath.Join(c.ConfigDir, "rclone.conf")); err != nil {
		log.Printf("holyarrs: rclone folders stay off: %v", err)
	}
}
