package library

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestSlotGoodTxRecognizesLinkedFlacWithoutSavedFormat(t *testing.T) {
	ctx := context.Background()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	pr := mediafiles.PickRules{
		Body: mediafiles.PickRulesBody{
			Steps:        []mediafiles.Step{{Quality: "lossy_high", Allowed: true}, {Quality: "lossless", Allowed: true}},
			GoodEnoughAt: "lossless",
		},
	}
	v := mediafiles.Version{}
	ti := mediafiles.Title{Kind: "artist"}
	sl := mediafiles.Slot{}
	relName := "01 - Song"
	flac := mediafiles.File{RelativePath: "Artist/Album/01 - Song.flac", ReleaseName: &relName, MediaInfo: map[string]any{}}
	mp3 := mediafiles.File{RelativePath: "Artist/Album/01 - Song.mp3", ReleaseName: &relName, MediaInfo: map[string]any{}}

	err = s.Write(ctx, func(tx *sql.Tx) error {
		if !slotGoodTx(ctx, tx, v, ti, pr, sl, flac) {
			t.Error("linked .flac without format tag failed slotGoodTx under lossless rule")
		}
		if slotGoodTx(ctx, tx, v, ti, pr, sl, mp3) {
			t.Error("linked .mp3 without format tag passed slotGoodTx under lossless rule")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
