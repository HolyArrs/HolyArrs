package library

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestRescanAndAddVersionRespectContextWhileLockHeld(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := database.Insert(tx, "library_folders", &mediafiles.LibraryFolder{
			Label: "Movies", Kind: "movie", Path: t.TempDir(), Health: "ok",
		}, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	unlock := s.LockFiles()
	defer unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	svc := &Service{Store: s}
	if _, err := svc.Rescan(ctx, domain.System); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Rescan while lock held: got %v, want context.DeadlineExceeded", err)
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel2()
	if _, err := AddVersion(ctx2, s, 1, VersionInput{Label: "4K"}, nil, time.Now(), domain.System); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("AddVersion while lock held: got %v, want context.DeadlineExceeded", err)
	}
}
