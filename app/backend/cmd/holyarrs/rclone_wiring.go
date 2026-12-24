package main

import (
	"log"
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// useRclone turns on rclone folders, with remotes from <config>/rclone.conf.
func useRclone(c config) {
	if !startup.FeatureOn(startup.RcloneFolders) {
		return
	}
	if err := library.UseRcloneConfig(filepath.Join(c.ConfigDir, "rclone.conf")); err != nil {
		log.Printf("holyarrs: rclone folders stay off: %v", err)
	}
}
