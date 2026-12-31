package importer

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A plugin that checks imports is told which episodes each file is: both of a
// double, one named by its air date, and one the Release numbers another way.
// The numbers are the ones HolyArrs keeps, and a side file has its video's.
func TestPluginIsToldTheEpisodesOfAFile(t *testing.T) {
	const (
		double = "Copper.Valley.S01E01E02.1080p.WEB.H264-HOLYARRS.mkv"
		words  = "Copper.Valley.S01E01E02.1080p.WEB.H264-HOLYARRS.en.srt"
		dated  = "Copper.Valley.2025.03.09.1080p.WEB.H264-HOLYARRS.mkv"
		other  = "Copper.Valley.S02E01.1080p.WEB.H264-HOLYARRS.mkv"
	)
	w := showSetup(t, []int{1, 2, 3, 4}, double, words, dated, other)
	err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		for _, q := range []string{
			"UPDATE items SET air_date = '2025-03-09T20:00:00Z', air_day = '2025-03-09' WHERE id = (SELECT item_id FROM slots WHERE id = ?3)",
			"UPDATE items SET numbers = json_set(numbers, '$.alt_season', 2, '$.alt_episode', 1) WHERE id = (SELECT item_id FROM slots WHERE id = ?4)",
		} {
			if _, err := tx.Exec(q, w.slots[1], w.slots[2], w.slots[3], w.slots[4]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveSideFiles(context.Background(), w.s, SideFiles{On: true, Types: []string{"srt"}}, domain.System); err != nil {
		t.Fatal(err)
	}
	got := map[string][]CheckEpisode{}
	im := &Importer{Store: w.s, Check: func(_ context.Context, a CheckAsk) CheckAnswer {
		for _, p := range a.Import {
			got[filepath.Base(p)] = a.Episodes[p]
		}
		return CheckAnswer{Answer: CheckWait, Waiting: []string{"chk"}}
	}}
	_, _ = im.Import(context.Background(), w.dlID, false, domain.System)
	want := map[string][]CheckEpisode{double: {{1, 1}, {1, 2}}, words: {{1, 1}, {1, 2}}, dated: {{1, 3}}, other: {{1, 4}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// A double picked for one of its episodes is still imported as both, so the
// plugin is told of both.
func TestPluginIsToldBothEpisodesOfADoublePickedForOne(t *testing.T) {
	w := showSetup(t, []int{1}, "Copper.Valley.S01E01E02.1080p.WEB.H264-HOLYARRS.mkv")
	var got [][]CheckEpisode
	im := &Importer{Store: w.s, Check: func(_ context.Context, a CheckAsk) CheckAnswer {
		for _, p := range a.Import {
			got = append(got, a.Episodes[p])
		}
		return CheckAnswer{Answer: CheckWait, Waiting: []string{"chk"}}
	}}
	_, _ = im.Import(context.Background(), w.dlID, false, domain.System)
	if want := [][]CheckEpisode{{{1, 1}, {1, 2}}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// A movie has no episodes to tell.
func TestPluginIsToldNoEpisodesForAMovie(t *testing.T) {
	w := packedRel(t)
	asked := false
	im := &Importer{Store: w.s, Check: func(_ context.Context, a CheckAsk) CheckAnswer {
		asked = true
		if len(a.Import) != 1 || len(a.Episodes) != 0 {
			t.Errorf("import %v, episodes %v", a.Import, a.Episodes)
		}
		return CheckAnswer{Answer: CheckPass}
	}}
	_, _ = im.Import(context.Background(), w.dlID, false, domain.System)
	if !asked {
		t.Fatal("the plugin was not asked")
	}
}
