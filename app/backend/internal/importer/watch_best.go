package importer

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// watchFound is a file a pass over the watched folders may import, with how
// sure its match is and whether it holds other episodes too.
type watchFound struct {
	item ByHandItem
	sure float64
	size int64

	moreEpisodes bool
}

// bestCopies keeps one file for each Slot: the best one by its Version's Pick
// rules. The others stay where they are, and a later pass tries them if the
// best one is refused. A Slot in arriving waits for a later pass.
func (im *Importer) bestCopies(ctx context.Context, found []watchFound, arriving map[int64]bool) []ByHandItem {
	bySlot := map[int64][]watchFound{}
	var order []int64
	for _, f := range found {
		id := f.item.SlotID
		if arriving[id] {
			continue
		}
		if bySlot[id] == nil {
			order = append(order, id)
		}
		bySlot[id] = append(bySlot[id], f)
	}
	var out []ByHandItem
	for _, id := range order {
		copies := bySlot[id]
		if len(copies) > 1 {
			im.bestFirst(ctx, id, copies)
			for _, f := range copies[1:] {
				log.Printf("watched folder: left %s: %s is the better copy", f.item.Path, copies[0].item.Path)
			}
		}
		out = append(out, copies[0].item)
	}
	return out
}

// bestFirst sorts the files found for one Slot, the best first. When the Slot's
// rules cannot be read the order stays.
func (im *Importer) bestFirst(ctx context.Context, slotID int64, copies []watchFound) {
	db := im.Store.Read()
	var sl mediafiles.Slot
	var item mediafiles.Item
	var ver mediafiles.Version
	var ti mediafiles.Title
	var pr mediafiles.PickRules
	if database.Get(ctx, db, "slots", slotID, &sl) != nil || database.Get(ctx, db, "items", sl.ItemID, &item) != nil ||
		database.Get(ctx, db, "versions", sl.VersionID, &ver) != nil || database.Get(ctx, db, "titles", item.TitleID, &ti) != nil ||
		database.Get(ctx, db, "pick_rules", ver.PickRulesID, &pr) != nil {
		return
	}
	ranks := map[string][]int64{}
	for _, f := range copies {
		ranks[f.item.Path] = copyRank(f, item.Kind, ver, ti, pr.Body)
	}
	slices.SortStableFunc(copies, func(a, b watchFound) int {
		return slices.Compare(ranks[b.item.Path], ranks[a.item.Path])
	})
}

// copyRank is what decides between two files for the same Slot, the most
// important first: the surest match, one that holds only this episode, the audio
// asked for, one the rules would take, then step and points in the rules' order,
// a fixed copy and the size.
func copyRank(f watchFound, kind string, ver mediafiles.Version, ti mediafiles.Title, rules mediafiles.PickRulesBody) []int64 {
	yes := func(b bool) int64 {
		if b {
			return 1
		}
		return 0
	}
	path := f.item.Path
	name, facts := releaseStem(path), InspectFacts(path, ti.Original())
	p := releasename.Parse(filepath.Base(path), releasename.Hints{Size: f.size})
	if p.Source.Value == "" {
		// Only the folder may name the quality: "Show.S01.1080p.WEB-GRP/Show.S01E01.mkv".
		mediafiles.RecordReleaseQuality(facts, name, releasename.Parse(filepath.Base(filepath.Dir(path)), releasename.Hints{}))
	}
	file := mediafiles.File{RelativePath: filepath.Base(path), Size: f.size, MediaInfo: facts}
	if g := p.Group.Value; g != "" {
		file.Group = &g
	}
	var cur mediafiles.Current
	holds := true
	if kind == "track" {
		cur = mediafiles.CurrentOfTrackFile(file, name+trackFormat(path, path), rules)
	} else {
		cur = mediafiles.CurrentOfOwnedFile(file, name, ver, ti, rules)
		_, holds = mediafiles.ImportedFile(file, name, ver, ti, rules)
	}
	step := int64(-1)
	if i := slices.IndexFunc(rules.Steps, func(s mediafiles.Step) bool { return s.Quality == cur.Step }); i >= 0 {
		step = int64(mediafiles.RankStep(rules, i))
	}
	quality := []int64{step, int64(cur.Points)}
	if rules.Order == "points_then_quality" {
		slices.Reverse(quality)
	}
	return slices.Concat([]int64{int64(f.sure * 10), yes(!f.moreEpisodes), yes(holds), yes(stepAllowed(rules, cur.Step) && !cur.Refused(rules))}, quality, []int64{int64(cur.Fix), f.size})
}

// slotsArriving are the Slots the files still being copied into root are for.
// A copy that is already there waits for them, or the first to finish would
// take the Slot whatever its quality.
func (im *Importer) slotsArriving(ctx context.Context, root string, copying map[string]bool) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(copying) == 0 {
		return out, nil
	}
	scan, err := im.scanByHand(ctx, root, func(p string, _ os.FileInfo) bool { return !copying[p] })
	for _, f := range scan.Files {
		if watchTakes(f) {
			out[f.Guess.SlotID] = true
		}
	}
	return out, err
}

// trackFormat is the format of the track src, now at path, as added to its name:
// a track's file name carries none. Adopted music does the same.
func trackFormat(src, path string) string {
	ext := strings.ToLower(filepath.Ext(src))
	word := strings.ToUpper(strings.TrimPrefix(ext, "."))
	if info, err := mediafiles.Inspect(path); err == nil && info.AudioWord() != "" && (ext == ".m4a" || ext == ".mka" || ext == ".mp4") {
		word = info.AudioWord()
	}
	return " [" + word + "]"
}
