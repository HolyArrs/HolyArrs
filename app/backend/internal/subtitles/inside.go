package subtitles

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/container"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/subtext"
)

// insideSite stands where a site's name goes on a subtitle saved from inside
// the video, so it can be turned down like one from a site.
const insideSite = "the video"

func insideKey(track int) string { return "track-" + itoa(int64(track)) }

// savesInside reports whether wanted text tracks are saved beside the video.
func (s Settings) savesInside() bool { return s.UseBuiltIn && s.SaveBuiltIn }

func savableInside(h Have) bool { return h.Place == "built_in" && container.TextCodec(h.Codec) }

// unsavedInside is Missing for when text tracks inside the video are saved
// beside it: a want such a track meets stays missing until a file meets it.
func unsavedInside(wants []Want, haves []Have) []Want {
	beside := slices.DeleteFunc(slices.Clone(haves), func(h Have) bool { return h.Place == "built_in" })
	return slices.DeleteFunc(slices.Clone(wants), func(w Want) bool {
		counted := haves
		if slices.ContainsFunc(haves, func(h Have) bool { return savableInside(h) && meets(w, h) }) {
			counted = beside
		}
		return len(Missing([]Want{w}, counted)) == 0
	})
}

// saveInside saves the best text track inside the video that meets w as an SRT
// beside it. ok is false when there is none it can use, which leaves w to the
// sites.
func (s *Service) saveInside(ctx context.Context, fc *fileCtx, st Status, w Want, turned map[string]bool, set Settings, by domain.Actor) (out Outcome, ok bool) {
	haves := slices.DeleteFunc(slices.Clone(st.Haves), func(h Have) bool {
		return !savableInside(h) || !meets(w, h) || turned[insideSite+"\x00"+insideKey(h.Track)]
	})
	if len(haves) == 0 {
		return out, false
	}
	partial := partialTracks(fc.video())
	for _, h := range sourceOrder(haves, w) {
		if partial[h.Track] {
			continue
		}
		cues, err := container.ExtractText(ctx, fc.video(), h.Track)
		if ctx.Err() != nil {
			return out, false
		}
		if err != nil {
			log.Printf("subtitles: read track %d inside file %d: %v", h.Track, fc.file.ID, err)
			continue
		}
		site, key, track := insideSite, insideKey(h.Track), h.Track
		row := Subtitle{FileID: fc.file.ID, Language: h.Language, Forced: h.Forced, HearingImpaired: h.HearingImpaired, Place: "beside", TrackIndex: &track,
			SiteName: &site, SiteKey: &key, ScoreParts: []Part{}, Origin: "fetched", State: "present", Sync: map[string]any{}}
		p, err := s.save(ctx, fc, &row, subtext.WriteSRT(cues), subtext.SRT, set, nil, by)
		if err != nil {
			s.failed(ctx, fc, w, insideSite, err, by)
			return out, false
		}
		titleID, slotID := fc.title.ID, fc.file.SlotIDs[0]
		s.event(ctx, &domain.Event{Actor: by, Kind: EventSaved, TitleID: &titleID, SlotID: &slotID,
			Summary: fmt.Sprintf("Saved %s subtitle from inside the video", fmtWant(w)),
			Data:    map[string]any{"file_id": fc.file.ID, "language": w.Language, "path": p}, GroupKey: "subtitles:" + itoa(fc.file.ID)})
		return Outcome{Want: w, Result: "saved", Path: p, Site: insideSite}, true
	}
	return out, false
}

// partialTracks lists the tracks whose name says they don't hold the film's
// own lines in full: a commentary, or only the signs and songs.
func partialTracks(video string) map[int]bool {
	out := map[int]bool{}
	tracks, _ := container.Probe(video)
	for _, t := range tracks {
		name := strings.ToLower(t.Name)
		out[t.Index] = !t.Forced && slices.ContainsFunc([]string{"commentary", "signs", "songs"}, func(w string) bool { return hasWord(name, w) })
	}
	return out
}
