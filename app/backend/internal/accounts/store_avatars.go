package accounts

import (
	"context"
	"database/sql"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// avatarTag is the etag of a person's picture.
func avatarTag(ctx context.Context, q conn, id int64) (sql.NullString, error) {
	var etag sql.NullString
	err := q.QueryRowContext(ctx, "SELECT etag FROM user_avatars WHERE user_id = ?", id).Scan(&etag)
	return etag, err
}

// AvatarURLs is the address of every active person's picture, by id. People
// without a picture are left out.
func AvatarURLs(ctx context.Context, q database.Lister) (map[int64]*string, error) {
	rows, err := q.QueryContext(ctx, `SELECT a.user_id, a.etag FROM user_avatars a JOIN users u ON u.id = a.user_id
		WHERE u.state = 'active'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*string{}
	for rows.Next() {
		var id int64
		var etag sql.NullString
		if err := rows.Scan(&id, &etag); err != nil {
			return nil, err
		}
		if u := avatarURL(id, etag); u != nil {
			out[id] = u
		}
	}
	return out, rows.Err()
}

// putAvatar stores the picture a person uploaded, or replaces theirs.
func putAvatar(ctx context.Context, q conn, userID int64, jpg []byte, etag, at string) error {
	if err := storeAvatar(ctx, q, userID, jpg, etag, at, false); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, "UPDATE users SET avatar_cleared = 0 WHERE id = ?", userID)
	return err
}

// putSSOAvatar stores the picture single sign-on brought.
func putSSOAvatar(ctx context.Context, q conn, userID int64, jpg []byte, etag, at string) error {
	return storeAvatar(ctx, q, userID, jpg, etag, at, true)
}

func storeAvatar(ctx context.Context, q conn, userID int64, jpg []byte, etag, at string, fromSSO bool) error {
	_, err := q.ExecContext(ctx, `INSERT INTO user_avatars(user_id, jpeg, etag, updated_at, from_sso) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(user_id) DO UPDATE SET jpeg = excluded.jpeg, etag = excluded.etag, updated_at = excluded.updated_at, from_sso = excluded.from_sso`,
		userID, jpg, etag, at, fromSSO)
	return err
}

// takesSSOAvatar says whether single sign-on may set a person's picture: not
// over one they uploaded, and not after they took the provider's out.
func takesSSOAvatar(ctx context.Context, q conn, userID int64) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx, `SELECT avatar_cleared = 0 AND NOT EXISTS (SELECT 1 FROM user_avatars WHERE user_id = users.id AND from_sso = 0)
		FROM users WHERE id = ?`, userID).Scan(&ok)
	return ok, err
}

// deleteAvatarOf removes a person's picture. One from single sign-on stays
// out; after an uploaded one, the provider's may come.
func deleteAvatarOf(ctx context.Context, q conn, userID int64) error {
	if _, err := q.ExecContext(ctx, `UPDATE users SET avatar_cleared = 1
		WHERE id = ? AND EXISTS (SELECT 1 FROM user_avatars WHERE user_id = users.id AND from_sso = 1)`, userID); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, "DELETE FROM user_avatars WHERE user_id = ?", userID)
	return err
}

// avatarOfActive reads the picture of an active person.
func avatarOfActive(ctx context.Context, q conn, id int64) (jpg []byte, etag string, err error) {
	err = q.QueryRowContext(ctx, `SELECT a.jpeg, a.etag FROM user_avatars a JOIN users u ON u.id = a.user_id
		WHERE a.user_id = ? AND u.state = 'active'`, id).Scan(&jpg, &etag)
	return jpg, etag, err
}
