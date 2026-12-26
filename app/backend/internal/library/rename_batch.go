package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const renameCommitBatch = 100

// pendingRenameCommit holds one file that has already moved on disk and is
// waiting for its DB update and history event to be committed in a batch.
type pendingRenameCommit struct {
	stepID  int64
	fileID  int64
	toRel   string
	oldPath string
	verID   int64
	titleID int64
	slotIDs []int64
}

// moveRenameFile performs the disk move and safety checks for one rename step
// without opening a DB write transaction on success; the caller commits
// returned entries in batches via commitRenameBatch.
func (s *Service) moveRenameFile(ctx context.Context, stepID, fileID int64, from, to, toRel string) (pendingRenameCommit, error) {
	if renameCrash != nil {
		if err := renameCrash("before_move"); err != nil {
			return pendingRenameCommit{}, err
		}
	}
	proof, root, err := mediafiles.RenameStepContext(ctx, s.Store.Read(), stepID, fileID)
	if err != nil {
		return pendingRenameCommit{}, err
	}
	switch {
	case !importer.InsideReal(root, filepath.Dir(from)) || !importer.InsideReal(root, filepath.Dir(to)):
		err = errors.New("a link leads the file or its new name outside the Library folder")
	default:
		err = moveRecordedFile(from, to, proof)
	}
	if err != nil {
		if _, terr := os.Lstat(from + caseTempSuffix); terr == nil {
			return pendingRenameCommit{}, fmt.Errorf("renaming %s: %w", filepath.Base(from), err)
		}
		_ = s.Store.Write(ctx, func(tx *sql.Tx) error {
			return mediafiles.MarkRenameStepFailed(tx, stepID, err.Error())
		})
		return pendingRenameCommit{}, fmt.Errorf("renaming %s: %w", filepath.Base(from), err)
	}
	if renameCrash != nil {
		if err := renameCrash("after_move"); err != nil {
			return pendingRenameCommit{}, err
		}
	}
	return pendingRenameCommit{stepID: stepID, fileID: fileID, toRel: toRel}, nil
}

// commitRenameBatch writes up to renameCommitBatch already-moved files'
// DB updates in a single Store.Write transaction and emits their events in
// a single AddEvents batch.
func (s *Service) commitRenameBatch(ctx context.Context, batch []pendingRenameCommit, by domain.Actor) error {
	if len(batch) == 0 {
		return nil
	}
	nowText := database.FormatTime(s.now())
	actor := ActorText(by)
	resolved := make([]pendingRenameCommit, 0, len(batch))
	err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, item := range batch {
			applied, err := mediafiles.CommitRenameStep(tx, item.stepID, item.fileID, item.toRel, nowText, actor)
			if err != nil {
				return err
			}
			item.oldPath = applied.OldPath
			item.verID = applied.VerID
			item.titleID = applied.TitleID
			item.slotIDs = applied.SlotIDs
			resolved = append(resolved, item)
		}
		return nil
	})
	if err != nil {
		return err
	}
	evs := make([]*database.Event, 0, len(resolved))
	for _, item := range resolved {
		tid := item.titleID
		evs = append(evs, &database.Event{
			Actor:    by,
			Kind:     domain.EventRenamed,
			TitleID:  &tid,
			Summary:  "Renamed " + path.Base(item.oldPath) + " to " + path.Base(item.toRel),
			Data:     map[string]any{"file_id": item.fileID, "from": item.oldPath, "to": item.toRel, "slot_ids": item.slotIDs},
			GroupKey: GroupKey(tid),
		})
	}
	return s.Store.AddEvents(ctx, evs)
}
