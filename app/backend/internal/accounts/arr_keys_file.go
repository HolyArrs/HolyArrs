package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// Keys for the arr API can come from the config file's old_app_keys block,
// for installs whose other apps read the key from the same secrets store.
// Like the file's API key, such a key belongs to the owner and is stored as
// made by the system, which is how a later start and the card tell it apart
// from a key made with the Make key button.

// ArrKeyRecipe makes a key old_app_keys accepts: the shape MakeArrKey makes.
const ArrKeyRecipe = "openssl rand -hex 16"

// minArrKeyChars is the fewest different characters a key may use. A random
// key uses fewer with odds near two in ten billion; a placeholder uses fewer.
const minArrKeyChars = 7

// arrRevokedSetting lists the hashes of keys from the file that a person
// removed or replaced in the app, so a start never brings one back.
const arrRevokedSetting = "revoked_file_arr_keys"

// ArrKeyProblem says what is wrong with a key from the file, or "". The key
// must have the shape of one MakeArrKey makes, 32 small hex characters; the
// rest refuses placeholders without testing randomness.
func ArrKeyProblem(k string) string {
	bad := "the key needs exactly 32 characters from 0-9 and a-f, as HolyArrs makes them; make one with: " + ArrKeyRecipe
	if len(k) != 32 || strings.Trim(k, "0123456789abcdef") != "" {
		return bad
	}
	// Fewer than seven characters also refuses a key of letters only.
	if repeats(k) || distinct(k) < minArrKeyChars {
		return bad
	}
	return ""
}

var (
	// errArrKeyRevoked is a key a person removed or replaced: they may know
	// it leaked, so it never comes back on its own.
	errArrKeyRevoked = errors.New("that key was removed or replaced in HolyArrs; put a new key in the file. Make one with: " + ArrKeyRecipe)
	// errArrKeyTaken is a key made with the Make key button, which belongs
	// to whoever made it.
	errArrKeyTaken = errors.New("that key was made in HolyArrs; put a new key in the file. Make one with: " + ArrKeyRecipe)
	// errArrKeyElsewhere is a key another side holds from the file, which
	// this file leaves out, so that side keeps it.
	errArrKeyElsewhere = errors.New("that key is already the key of a side the file leaves out, which keeps it; give each side its own key. Make one with: " + ArrKeyRecipe)
	// errArrRevokedUnreadable stops the start rather than risk letting a
	// removed key back in.
	errArrRevokedUnreadable = errors.New("the list of removed old_app_keys keys (setting " + settingsGroup + "/" + arrRevokedSetting + ") cannot be read")
	// errNoOwnerForArrKeys is a file read before the owner exists; the
	// config file's own check stops the start first, so this is a second
	// guard.
	errNoOwnerForArrKeys = errors.New("old_app_keys is set but there is no owner yet")
)

// arrFileDone is what one start did on a side.
type arrFileDone struct {
	side     string
	set      bool // the side got the file's key
	replaced bool // the side held another key, which stopped working
}

// ApplyFileArrKeys gives each side named in keys that key, owned by the
// owner, in one write: a refused side leaves every side as it was. A side
// left out keeps its key. A key a person must change in the file is an
// *EnvSetupError; a database error is not, so a restart may cure it.
func (a *Auth) ApplyFileArrKeys(ctx context.Context, keys map[string]string) error {
	if len(keys) == 0 {
		return nil
	}
	var done []arrFileDone
	err := a.s.WriteCore(ctx, func(tx *sql.Tx) error {
		var err error
		done, err = fileArrKeysTx(ctx, tx, keys, database.FormatTime(a.now()))
		return err
	})
	if err != nil {
		if errors.Is(err, errArrKeyRevoked) || errors.Is(err, errArrKeyTaken) || errors.Is(err, errArrKeyElsewhere) ||
			errors.Is(err, errArrRevokedUnreadable) || errors.Is(err, errNoOwnerForArrKeys) {
			return refused(err)
		}
		return fmt.Errorf("setting up old_app_keys: %w", err)
	}
	for _, d := range done {
		if !d.set {
			log.Printf("auth: the arr API key (%s) from the config file is in place", d.side)
			continue
		}
		if d.replaced {
			a.systemEvent(ctx, "api_key_deleted", "arr API key ("+d.side+") replaced from the config file", map[string]any{"old_app_side": d.side})
		}
		a.systemEvent(ctx, "api_key_created", "arr API key ("+d.side+") set from the config file", map[string]any{"old_app_side": d.side, "from_file": true})
		log.Printf("auth: arr API key (%s) set from the config file", d.side)
	}
	return nil
}

// fileArrKeysTx puts the file's keys in place. Every side is checked before
// the first write, and the sides that change are cleared before any is
// written: a key is unique across sides, and two sides may swap keys.
func fileArrKeysTx(ctx context.Context, tx *sql.Tx, keys map[string]string, now string) ([]arrFileDone, error) {
	revoked, err := revokedList(ctx, tx, arrRevokedSetting, errArrRevokedUnreadable)
	if err != nil {
		return nil, err
	}
	owner, err := firstOwnerID(ctx, tx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNoOwnerForArrKeys
	}
	if err != nil {
		return nil, err
	}
	var done []arrFileDone
	for _, side := range ArrSides {
		k, ok := keys[side]
		if !ok {
			continue
		}
		want := sum(k)
		if slices.Contains(revoked, want) {
			return nil, fmt.Errorf("old_app_keys.%s: %w", side, errArrKeyRevoked)
		}
		hash, by, err := arrKeyOf(ctx, tx, side)
		had := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if had && hash == want && by != systemActor {
			return nil, fmt.Errorf("old_app_keys.%s: %w", side, errArrKeyTaken)
		}
		done = append(done, arrFileDone{side: side, set: !had || hash != want, replaced: had && hash != want})
	}
	for _, d := range done {
		if d.replaced {
			if err := deleteArrKeyTx(ctx, tx, d.side); err != nil {
				return nil, err
			}
		}
	}
	for _, d := range done {
		if !d.set {
			continue
		}
		// Whatever still holds the key now is a side this file does not change.
		other, by, err := arrKeyHolder(ctx, tx, sum(keys[d.side]))
		switch {
		case err == nil && by == systemActor:
			return nil, fmt.Errorf("old_app_keys.%s: %w (old_app_keys.%s)", d.side, errArrKeyElsewhere, other)
		case err == nil:
			return nil, fmt.Errorf("old_app_keys.%s: %w", d.side, errArrKeyTaken)
		case !errors.Is(err, sql.ErrNoRows):
			return nil, err
		}
		if err := upsertArrKey(ctx, tx, d.side, now, systemActor, owner, keys[d.side]); err != nil {
			return nil, err
		}
	}
	return done, nil
}

// noteFileArrRevoked lists side's key as removed when it came from the file.
// Call it in the write that removes or replaces that key.
func noteFileArrRevoked(ctx context.Context, tx *sql.Tx, side string, by domain.Actor, now time.Time) error {
	hash, made, err := arrKeyOf(ctx, tx, side)
	if errors.Is(err, sql.ErrNoRows) || err == nil && made != systemActor {
		return nil
	}
	if err != nil {
		return err
	}
	return noteRevokedIn(ctx, tx, arrRevokedSetting, errArrRevokedUnreadable, hash, by, now)
}
