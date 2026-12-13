package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	setupmod "github.com/HolyArrs/holyarrs/app/backend/internal/setup"
)

// configApplyLimit bounds applying the file, so a download app that never
// answers cannot keep HolyArrs on its starting page.
const configApplyLimit = 5 * time.Minute

// readConfigFile reads the file HOLYARRS_CONFIG_FILE names, or nil. Like the
// owner variables, a bad one is for a person to fix.
func readConfigFile(ctx context.Context, s *database.Store) (*setupmod.ConfigFile, error) {
	path := os.Getenv(setupmod.EnvConfigFile)
	if path == "" {
		return nil, nil
	}
	file, err := setupmod.ReadConfigFile(path)
	if err != nil {
		return nil, accounts.Refused(err, path)
	}
	if !accounts.HasOwner(ctx, s.Read()) {
		return nil, accounts.Refused(errors.New(setupmod.EnvConfigFile + " is set but there is no owner yet: set " +
			accounts.EnvOwnerName + " and " + accounts.EnvOwnerPassword + ", or finish setup first"))
	}
	return file, nil
}

// configured saves the file's setup, if there is one, then hands back the
// app's handler, so the app is served only once it is set up.
func configured(ctx context.Context, app http.Handler, a *handlers, au *accounts.Auth, s *database.Store, file *setupmod.ConfigFile) http.Handler {
	if file != nil {
		applyConfigFile(ctx, a, au, s, file)
	}
	return app
}

// applyConfigFile saves the file's setup as the owner.
func applyConfigFile(ctx context.Context, a *handlers, au *accounts.Auth, s *database.Store, file *setupmod.ConfigFile) {
	if a.s.SafeMode {
		log.Printf("config file: not applied in safe mode")
		return
	}
	owner := accounts.OwnerID(ctx, s.Read())
	limit, cancel := context.WithTimeout(ctx, configApplyLimit)
	defer cancel()
	who := webserver.Caller{UserID: owner, Name: "config file", Via: "api_key", Role: webserver.RoleOwner,
		Scopes: []string{webserver.ScopeAll, webserver.ScopeControl}}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.configAPI.ServeHTTP(w, r.WithContext(webserver.ContextWith(r.Context(), who)))
	})
	res := file.Apply(limit, api)
	log.Printf("config file: %d added, %d changed, %d already right, %d failed", res.Added, res.Changed, res.Unchanged, res.Failed)
	if file.FinishSetup && res.Failed == 0 {
		if err := au.FinishSetup(ctx, owner); err != nil {
			log.Printf("config file: could not mark setup done: %v", err)
		}
	}
}
