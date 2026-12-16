package accounts

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// arrKeyOwner finds the active person behind a side's key hash. The person
// comes back with the key's last-used time and their stored permissions.
func (a *Auth) arrKeyOwner(ctx context.Context, side, hash string) (who webserver.Caller, used sql.NullString, perms string, err error) {
	err = a.s.Read().QueryRowContext(ctx, `SELECT k.last_used_at, `+userCols+` FROM compat_keys k JOIN users u ON u.id = k.owner_user_id
		WHERE k.side = ? AND k.hash = ? AND u.state = 'active'`, side, hash).Scan(&used, &who.UserID, &who.Name, &who.Role, &perms, &who.TwoFactor, &who.MaxRating, &who.RatingCountry, hiddenParts{&who.HiddenParts})
	return who, used, perms, err
}

func (a *Auth) touchArrKey(ctx context.Context, side string, now time.Time) error {
	return a.s.WriteCore(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE compat_keys SET last_used_at = ? WHERE side = ?", database.FormatTime(now), side)
		return err
	})
}

func (a *Auth) listArrKeys(ctx context.Context) ([]ArrKeyView, error) {
	rows, err := a.s.Read().QueryContext(ctx, `SELECT k.side, k.hint, COALESCE(u.name, ''), COALESCE(u.state = 'active', 0), k.created_at, k.last_used_at, k.created_by = ?
		FROM compat_keys k LEFT JOIN users u ON u.id = k.owner_user_id ORDER BY k.side DESC`, systemActor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ArrKeyView{}
	for rows.Next() {
		var v ArrKeyView
		var used sql.NullString
		if err := rows.Scan(&v.Side, &v.Hint, &v.Owner, &v.OwnerOK, &v.CreatedAt, &used, &v.FromFile); err != nil {
			return nil, err
		}
		v.Hint = "\u2026" + v.Hint
		if used.Valid {
			v.LastUsedAt = &used.String
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// putArrKey stores a side's key hash and last four characters, replacing an
// older key of that side. A replaced key from the config file is listed as
// removed, so the next start does not bring it back.
func (a *Auth) putArrKey(ctx context.Context, side string, ownerID int64, k string) error {
	actor := webserver.Actor(ctx)
	by, _ := json.Marshal(actor)
	now := a.now()
	return a.s.WriteCore(ctx, func(tx *sql.Tx) error {
		if err := noteFileArrRevoked(ctx, tx, side, actor, now); err != nil {
			return err
		}
		return upsertArrKey(ctx, tx, side, database.FormatTime(now), string(by), ownerID, k)
	})
}

// arrKeyOf reads side's key hash and who made it; sql.ErrNoRows without one.
func arrKeyOf(ctx context.Context, tx *sql.Tx, side string) (hash, by string, err error) {
	err = tx.QueryRowContext(ctx, "SELECT hash, created_by FROM compat_keys WHERE side = ?", side).Scan(&hash, &by)
	return hash, by, err
}

// arrKeyHolder finds the side holding hash and who made its key;
// sql.ErrNoRows when no side does.
func arrKeyHolder(ctx context.Context, tx *sql.Tx, hash string) (side, by string, err error) {
	err = tx.QueryRowContext(ctx, "SELECT side, created_by FROM compat_keys WHERE hash = ?", hash).Scan(&side, &by)
	return side, by, err
}

// deleteArrKeyTx removes side's key in a write already open.
func deleteArrKeyTx(ctx context.Context, tx *sql.Tx, side string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM compat_keys WHERE side = ?", side)
	return err
}

// upsertArrKey writes side's key, replacing the one it had.
func upsertArrKey(ctx context.Context, tx *sql.Tx, side, now, by string, ownerID int64, k string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO compat_keys(side, created_at, created_by, owner_user_id, hash, hint) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (side) DO UPDATE SET created_at = excluded.created_at, created_by = excluded.created_by, owner_user_id = excluded.owner_user_id,
		last_used_at = NULL, hash = excluded.hash, hint = excluded.hint`, side, now, by, ownerID, sum(k), k[len(k)-4:])
	return err
}

// deleteArrKeysOf removes the arr API keys a person made. It returns how many went.
func deleteArrKeysOf(ctx context.Context, tx *sql.Tx, userID int64) (int64, error) {
	res, err := tx.ExecContext(ctx, "DELETE FROM compat_keys WHERE owner_user_id = ?", userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// removeArrKey says how many keys it removed. A removed key from the config
// file is listed as removed, so the next start does not bring it back.
func (a *Auth) removeArrKey(ctx context.Context, side string) (int64, error) {
	var n int64
	err := a.s.WriteCore(ctx, func(tx *sql.Tx) error {
		if err := noteFileArrRevoked(ctx, tx, side, webserver.Actor(ctx), a.now()); err != nil {
			return err
		}
		res, err := tx.Exec("DELETE FROM compat_keys WHERE side = ?", side)
		if err == nil {
			n, err = res.RowsAffected()
		}
		return err
	})
	return n, err
}
