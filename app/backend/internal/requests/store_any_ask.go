package requests

import (
	"context"
	"errors"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// AnyAsk reports whether anything was ever asked for.
func AnyAsk(ctx context.Context, q database.Querier) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM asks)").Scan(&ok)
	return ok, err
}

// HasAnyAskFor reports whether any ask (open, approved, or turned_down)
// already exists for kind and any of the given external IDs.
func HasAnyAskFor(ctx context.Context, q database.Querier, kind string, ids map[string]string) (bool, error) {
	var or []string
	args := []any{kind}
	for k, v := range ids {
		if v == "" {
			continue
		}
		or = append(or, "json_extract(source_ids, '$."+k+"') = ?")
		args = append(args, v)
	}
	if tmdb := ids["tmdb"]; tmdb != "" {
		or = append(or, "tmdb_id = ?")
		args = append(args, tmdb)
	}
	if len(or) == 0 {
		return false, nil
	}
	var n int
	if err := q.QueryRowContext(ctx, anyAskSQL+strings.Join(or, " OR ")+")", args...).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// PersonForUser loads an active user as a request Person with their quality
// preferences, or returns nil when the user is inactive or may not ask.
func PersonForUser(ctx context.Context, q database.Querier, userID int64) (*Person, error) {
	if userID <= 0 {
		return nil, nil
	}
	var u domain.User
	err := database.Get(ctx, q, "users", userID, &u)
	if errors.Is(err, database.ErrNotFound) || (err == nil && u.State != "active") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p := personOf(u.ID, u.Name, u.Role, u.Perms, u.MaxRating)
	if p == nil {
		return nil, nil
	}
	if err := loadPersonQualities(ctx, q, p); err != nil {
		return nil, err
	}
	return p, nil
}
