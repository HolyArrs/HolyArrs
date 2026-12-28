package library

import (
	"context"
	"database/sql"
	"sync/atomic"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// ForgetSlots takes Slot ids out of what keeps them with no foreign key.
// SQLite hands the ids of deleted Slots out again, so whatever still held
// one would name whichever Slot comes next.
type ForgetSlots func(ctx context.Context, tx *sql.Tx, slotIDs []int64) error

var forgetSlots atomic.Pointer[ForgetSlots]

// SetForgetSlots hands the library what the other modules do when a
// Version's Slots are about to go.
func SetForgetSlots(f ForgetSlots) {
	forgetSlots.Store(&f)
}

func forgetVersionSlots(ctx context.Context, tx *sql.Tx, versionID int64) error {
	ids, err := mediafiles.VersionSlotIDs(ctx, tx, versionID)
	if err != nil {
		return err
	}
	return forgetSlotIDs(ctx, tx, ids)
}

// forgetSlotIDs runs the hook once for all the ids: it reads whole tables.
func forgetSlotIDs(ctx context.Context, tx *sql.Tx, ids []int64) error {
	f := forgetSlots.Load()
	if f == nil || len(ids) == 0 {
		return nil
	}
	return (*f)(ctx, tx, ids)
}

// dropRemovedVersions deletes the Versions that deleted titles still have in a
// Library folder, with their files and Slots.
func dropRemovedVersions(ctx context.Context, tx *sql.Tx, folderID int64) error {
	ids, err := mediafiles.RemovedSlotIDs(ctx, tx, folderID)
	if err != nil {
		return err
	}
	if err := forgetSlotIDs(ctx, tx, ids); err != nil {
		return err
	}
	return mediafiles.DeleteRemovedVersionsTx(ctx, tx, folderID)
}
