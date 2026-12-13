package accounts

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// Turning off the media server accounts invites made: Jellyfin and Emby
// accounts are disabled (kept, with their history), Plex shares are ended.
// Only accounts in invite_accounts are touched, so an account that existed
// before never is.

// userInviteAccounts answers GET /api/v1/users/{id}/invite-accounts: the
// servers where an invite made this person's account, for the delete ask.
func (a *Auth) userInviteAccounts(w http.ResponseWriter, r *http.Request) {
	if !ownerOnly(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusNotFound, "no such user")
		return
	}
	made, err := madeAccounts(r.Context(), a.s.Read(), id, "")
	if err != nil {
		serverError(w, "invite accounts", err)
		return
	}
	names := []string{}
	if len(made) > 0 {
		known := a.mediaServerNames(r.Context())
		for _, m := range made {
			if n := known[m.Server]; n != "" {
				names = append(names, n)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": names})
}

// turnOffMade turns off the accounts of one person (userID) or of one invite
// (hash) and answers with the servers where that did not work.
func (a *Auth) turnOffMade(w http.ResponseWriter, r *http.Request, userID int64, hash string) {
	ctx := r.Context()
	made, err := madeAccounts(ctx, a.s.Read(), userID, hash)
	if err != nil {
		serverError(w, "invite accounts", err)
		return
	}
	names := a.mediaServerNames(ctx)
	plex, err := a.invitePlexServers(ctx)
	if err != nil {
		serverError(w, "invite accounts", err)
		return
	}
	failed := []string{}
	done := 0
	for _, m := range made {
		var err error
		switch {
		case names[m.Server] == "":
			err = errors.New("the server is not connected")
		case slices.ContainsFunc(plex, func(p LinkServer) bool { return p.ID == m.Server }):
			err = a.plexUnshare(ctx, m.Server, m.ExtID)
		case a.media.TurnOff == nil:
			err = errors.New("accounts can't be turned off here")
		default:
			err = a.media.TurnOff(ctx, m.Server, m.ExtID)
		}
		if err == nil {
			err = a.s.WriteCore(ctx, func(tx *sql.Tx) error {
				return markAccountOff(ctx, tx, m.UserID, m.Server, database.FormatTime(a.now()))
			})
		}
		if err != nil {
			name := names[m.Server]
			if name == "" {
				name = "#" + strconv.FormatInt(m.Server, 10)
			}
			log.Printf("auth: turning off the media account of user %d on %s: %v", m.UserID, name, err)
			if !slices.Contains(failed, name) {
				failed = append(failed, name)
			}
			continue
		}
		done++
	}
	if done > 0 {
		log.Printf("auth: turned off %d media server accounts made by invites", done)
	}
	writeJSON(w, http.StatusOK, map[string]any{"media_off": done, "media_failed": failed})
}
