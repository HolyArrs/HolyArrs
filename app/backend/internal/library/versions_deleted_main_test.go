package library

import (
	"context"
	"errors"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// #1553: a Main whose file HolyArrs deleted itself goes when another Version
// holds a file; restoring first puts the file back where it was.
func TestRemoveMainAfterHolyArrsDeletedIt(t *testing.T) {
	svc, s, lf, id, vs, fs := twoCopyWorld(t)
	ctx := context.Background()
	choice := RemoveChoice{DeleteFiles: true}
	if _, err := svc.StopVersion(ctx, id, vs[0].ID, choice, true, domain.System); err != nil {
		t.Fatal(err)
	}
	if res, _, err := svc.RestoreHeld(ctx, []int64{fs[0].ID}, "", domain.System); err != nil || len(res) != 1 || res[0].Result != "restored" || !onDisk(lf, fs[0].RelativePath) {
		t.Fatalf("restore to its own place: %+v %v", res, err)
	}
	// A Main that holds its file again stays.
	if err := RemoveVersionAsked(ctx, s, id, vs[0].ID, false, domain.System); !errors.Is(err, ErrMainVersion) {
		t.Fatalf("main with a file: %v", err)
	}
	if _, err := svc.StopVersion(ctx, id, vs[0].ID, choice, true, domain.System); err != nil {
		t.Fatal(err)
	}
	// Its deleted file still waits: the person is asked first.
	var held *HeldFilesError
	if err := RemoveVersionAsked(ctx, s, id, vs[0].ID, false, domain.System); !errors.As(err, &held) || held.N != 1 {
		t.Fatalf("held: %v", err)
	}
	// A move from another app never drops the Main.
	if err := RemoveVersion(ctx, s, id, vs[0].ID, domain.System); !errors.Is(err, ErrMainVersion) {
		t.Fatalf("strict: %v", err)
	}
	if err := RemoveVersionAsked(ctx, s, id, vs[0].ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	got := versionsOf(t, s, id)
	if len(got) != 1 || got[0].ID != vs[1].ID || !got[0].IsMain || !onDisk(lf, fs[1].RelativePath) {
		t.Fatalf("versions %+v", got)
	}
}

// With no file anywhere else there is nothing to hand Main to.
func TestRemoveDeletedMainNeedsAFileElsewhere(t *testing.T) {
	svc, s, _, id, vs, _ := twoCopyWorld(t)
	ctx := context.Background()
	for _, v := range vs {
		if _, err := svc.StopVersion(ctx, id, v.ID, RemoveChoice{DeleteFiles: true}, true, domain.System); err != nil {
			t.Fatal(err)
		}
	}
	if err := RemoveVersionAsked(ctx, s, id, vs[0].ID, true, domain.System); !errors.Is(err, ErrMainVersion) {
		t.Fatalf("%v", err)
	}
}
