package sources

import (
	"context"
	"encoding/json"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const strandedTitlesWhere = "state = 'active' AND keep_up_to_date = 1 AND kind IN (SELECT value FROM json_each(?))"

type strandedTitle struct {
	ID   int64    `db:"id"`
	Kind string   `db:"kind"`
	Tags []string `db:"tags,json"`
}

type strandedVersion struct {
	ID          int64 `db:"id"`
	TitleID     int64 `db:"title_id"`
	PickRulesID int64 `db:"pick_rules_id"`
}

type strandedRule struct {
	ID   int64 `db:"id"`
	Body struct {
		Tags []string `json:"tags"`
	} `db:"body,json"`
}

func loadStrandedSources(ctx context.Context, db database.Lister) ([]domain.Source, error) {
	return database.Select[domain.Source](ctx, db, "sources", anyState)
}

func loadStrandedInputs(ctx context.Context, db database.Lister, activeKinds []string) ([]strandedTitle, []strandedVersion, []strandedRule, map[int64]map[int64][]string, error) {
	kindsJSON, err := json.Marshal(activeKinds)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	titles, err := database.Select[strandedTitle](ctx, db, "titles", strandedTitlesWhere, string(kindsJSON))
	if err != nil || len(titles) == 0 {
		return nil, nil, nil, nil, err
	}
	versions, err := database.Select[strandedVersion](ctx, db, "versions", "keep_up_to_date = 1")
	if err != nil {
		return nil, nil, nil, nil, err
	}
	rules, err := database.Select[strandedRule](ctx, db, "pick_rules", "1=1")
	if err != nil {
		return nil, nil, nil, nil, err
	}
	folder, err := mediafiles.FolderSourceTags(ctx, db, 0)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return titles, versions, rules, folder, nil
}
