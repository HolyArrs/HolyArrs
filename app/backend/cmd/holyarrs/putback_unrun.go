package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/backups"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/updates"
)

// putBackUnrun puts the data from before an update back by itself when the
// newer version that changed it never got as far as its work, so there is
// nothing newer to lose. The data it replaces stays in backups. The caller holds the config
// folder's lock; hold says the work started and returns how to end it.
func putBackUnrun(dir string, refused error, hold func() (release func())) bool {
	var nd *database.NewerDataError
	if !errors.As(refused, &nd) {
		return false
	}
	// Before anything slow: a big copy is zipped on the way, which must not
	// trip a downloaded version's watchdog.
	defer hold()()
	bm, err := backups.OpenHeld(dir, version)
	if err != nil {
		log.Printf("holyarrs: cannot look for a pre-update backup: %v", err)
		return false
	}
	b, err := bm.NewestPreUpdate()
	if err != nil || !updates.NeverBegan(dir, b.CreatedAt) {
		return false
	}
	log.Printf("holyarrs: the newer version never ran well, so the data from before the update goes back (%s)", b.Name)
	err = bm.StageFor(b.Name, func(staged string) error { return readsBoth(staged, dir) })
	if err == nil {
		_, err = backups.ApplyStaged(dir)
	}
	if err != nil {
		log.Printf("holyarrs: the data from before the update could not be put back: %v", err)
		return false
	}
	return true
}

// readsBoth checks that this build reads both databases once the ones in
// staged take the place of those in dir.
func readsBoth(staged, dir string) error {
	mainV, eventsV := database.SchemaVersions()
	for _, x := range []struct {
		name string
		know int
	}{{database.MainFile, mainV}, {database.EventsFile, eventsV}} {
		p := filepath.Join(staged, x.name)
		if _, err := os.Stat(p); err != nil {
			p = filepath.Join(dir, x.name)
			if _, err := os.Stat(p); err != nil {
				continue
			}
		}
		db, err := sql.Open("sqlite", database.FileURI(p)+"?mode=ro")
		if err != nil {
			return err
		}
		have, err := database.SchemaVersion(db)
		db.Close()
		if err != nil {
			return err
		}
		if have > x.know {
			return fmt.Errorf("%s would still be from a newer HolyArrs", x.name)
		}
	}
	return nil
}
