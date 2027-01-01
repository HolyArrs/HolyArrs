package library

import (
	"context"
	"errors"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestCheckFilesDoesNotBlockOnLockFiles(t *testing.T) {
	s := open(t)
	svc := &Service{Store: s}

	unlock := s.LockFiles()
	defer unlock()

	// Should complete immediately without waiting for LockFiles.
	out, err := svc.CheckFiles(context.Background(), []int64{999999}, domain.System)
	if err != nil {
		t.Fatalf("CheckFiles failed while LockFiles held: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected empty result for missing id, got %#v", out)
	}

	// Should stop promptly when context is already canceled.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.CheckFiles(ctx, []int64{1}, domain.System); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
