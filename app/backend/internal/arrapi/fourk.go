package arrapi

import (
	"context"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// The 4K addresses: /sonarr4k and /radarr4k answer about each title's 4K
// Version, for apps that keep a second server for 4K. They only read. A
// title is one title on both addresses, so a change or a delete meant for
// the 4K copy must not reach the other one; until those calls know the
// difference, they are refused.

// fourKRefused is the answer to a call the 4K addresses do not take.
const fourKRefused = "the 4K address only reads, so nothing was changed; change the title in HolyArrs"

type fourKMark struct{}

// fourKAddress turns a request under /sonarr4k/ or /radarr4k/ into the same
// request under /sonarr/ or /radarr/, marked as being about the 4K copy. It
// runs before the key check, so a side's key, permissions and masked log
// lines hold for both of its addresses.
//
// clean is false for a 4K address with a doubled slash or a dot part. The mux
// would answer that with a redirect to the tidy path, which no longer says 4K.
func fourKAddress(r *http.Request) (_ *http.Request, clean bool) {
	for _, side := range []string{"sonarr", "radarr"} {
		rest, ok := strings.CutPrefix(r.URL.Path, "/"+side+"4k/")
		if !ok {
			continue
		}
		r2 := r.WithContext(context.WithValue(r.Context(), fourKMark{}, true))
		u := *r.URL
		u.Path, u.RawPath = "/"+side+"/"+rest, ""
		r2.URL = &u
		return r2, path.Clean(u.Path) == strings.TrimSuffix(u.Path, "/")
	}
	return r, true
}

// eitherCopy sends a marked request to fourK and any other to main.
func eitherCopy(main, fourK http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if marked, _ := r.Context().Value(fourKMark{}).(bool); marked {
			fourK.ServeHTTP(w, r)
			return
		}
		main.ServeHTTP(w, r)
	})
}

// takes reports whether this address answers a call. The main one answers
// them all. The 4K one answers reads and /command, which refuses searches
// itself. A hand search (/release) is no read: it asks the Sources, for
// every copy.
func (h *handler) takes(method, route string) bool {
	if h.which == mediafiles.MainCopy {
		return true
	}
	switch method {
	case http.MethodGet, http.MethodHead:
		return route != "release"
	case http.MethodPost:
		return route == "command"
	}
	return false
}

// prefix is the first part of this address: sonarr, or sonarr4k.
func (h *handler) prefix() string {
	if h.which == mediafiles.FourKCopy {
		return h.side + "4k"
	}
	return h.side
}

// slotsHere keeps the Slots this address tells of: on the 4K one only those
// of 4K copies.
func (h *handler) slotsHere(ctx context.Context, slots []int64) ([]int64, error) {
	if h.which == mediafiles.MainCopy {
		return slots, nil
	}
	in, err := mediafiles.FourKSlots(ctx, h.Store.Read(), slots)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(slots), func(id int64) bool { return !in[id] }), nil
}

// keptHere answers whether a movie (byTitle, ids are titles) or an episode is
// kept up to date: on the main address what the title or episode itself says,
// on a 4K one what its 4K copy wants.
func (h *handler) keptHere(ctx context.Context, byTitle bool, ids []int64) (func(id int64, own bool) bool, error) {
	if h.which == mediafiles.MainCopy {
		return func(_ int64, own bool) bool { return own }, nil
	}
	in, err := library.KeptInFourK(ctx, h.Store.Read(), byTitle, ids)
	return func(id int64, _ bool) bool { return in[id] }, err
}
