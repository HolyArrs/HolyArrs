package database

import (
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
)

// Keep branch features out of upstream's numbered migration history.
//
//go:embed branch_pilot.sql
var branchPilotSQL string

//go:embed branch_removed_albums.sql
var branchRemovedAlbumsSQL string

//go:embed branch_user_included.sql
var branchUserIncludedSQL string

//go:embed branch_save_categories.sql
var branchSaveCategoriesSQL string

//go:embed branch_restore_categories.sql
var branchRestoreCategoriesSQL string

func branchUpgrade(db *sql.DB, ms []migration, cur, know int) (prefix, suffix []migration, pendingFrom int, err error) {
	pendingFrom = cur
	hasUpstream := false
	for _, m := range ms {
		if m.name == "0166_user_opens_on.sql" {
			hasUpstream = true
		}
	}
	if !hasUpstream {
		return
	}
	var categories, pilot, oldTypes, removedAlbums int
	err = db.QueryRow(`SELECT
  count(*) FILTER (WHERE version = 163 AND name = '0163_after_import_type_categories.sql'),
  count(*) FILTER (WHERE version = 167 AND name = '0167_show_pilot.sql'),
  count(*) FILTER (WHERE version = 160 AND name = '0160_downloader_import_categories.sql'),
  count(*) FILTER (WHERE version = 170 AND name = '0170_removed_albums.sql')
  FROM schema_migrations`).Scan(&categories, &pilot, &oldTypes, &removedAlbums)
	if err != nil {
		return
	}
	if cur > know && !(cur == 167 && pilot == 1) {
		return
	}
	repair := ""
	if oldTypes == 1 {
		if categories != 1 {
			err = fmt.Errorf("branch migration 160 needs the branch category migration before repair")
			return
		}
		repair = branchSaveCategoriesSQL

		for _, m := range ms {
			if m.name == "0160_plugin_download_types.sql" || m.name == "0164_after_import_type_categories.sql" {
				repair += m.sql + "\n"
			}
		}
		repair += branchRestoreCategoriesSQL
	}
	if pilot == 1 {
		repair += "DELETE FROM schema_migrations WHERE version=167 AND name='0167_show_pilot.sql';\n"
		if cur == 167 {
			pendingFrom = 166
		}
	}
	if removedAlbums == 1 {
		// The branch once took upstream's number 170: forget it so upstream 170 runs.
		repair += "DELETE FROM schema_migrations WHERE version=170 AND name='0170_removed_albums.sql';\n"
		if cur == 170 {
			pendingFrom = 169
		}
	}
	if categories == 1 {
		// Replace the two conflicting records and apply the missing subtitle change
		// atomically, after migrate has made its checked backup.
		for _, m := range ms {
			if m.name == "0163_subtitle_transcribed.sql" {
				repair += "DELETE FROM schema_migrations WHERE version IN (163,164);\n" + m.sql +
					"\nINSERT INTO schema_migrations(version,name,applied_at) VALUES(163,'0163_subtitle_transcribed.sql',strftime('%Y-%m-%dT%H:%M:%SZ','now')),(164,'0164_after_import_type_categories.sql',strftime('%Y-%m-%dT%H:%M:%SZ','now'));"
			}
		}
		if pendingFrom < 164 {
			pendingFrom = 164
		}
	}
	if repair != "" {
		prefix = []migration{{version: know, name: "upstream migration compatibility", sql: repair, unrecorded: true}}
	}
	var titles string
	err = db.QueryRow("SELECT coalesce(sql,'') FROM sqlite_master WHERE type='table' AND name='titles'").Scan(&titles)
	if err == sql.ErrNoRows {
		err = nil
	}
	if err != nil {
		return
	}
	var parts string
	err = db.QueryRow("SELECT coalesce(sql,'') FROM sqlite_master WHERE type='table' AND name='parts'").Scan(&parts)
	if err == sql.ErrNoRows {
		err = nil
	}
	if err != nil {
		return
	}
	repair = ""
	if !strings.Contains(titles, "'pilot'") {
		repair = branchPilotSQL
	}
	if !strings.Contains(parts, "user_removed") {
		repair += "\n" + branchRemovedAlbumsSQL
	}
	if !strings.Contains(parts, "user_included") {
		repair += "\n" + branchUserIncludedSQL
	}
	if repair != "" {
		suffix = []migration{{version: know, name: "branch schema compatibility", sql: repair, unrecorded: true}}
	}
	return
}
