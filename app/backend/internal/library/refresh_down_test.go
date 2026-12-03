package library

import (
	"context"
	"errors"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// refreshDownMovies answers a search but fails every movie lookup, like a metadata
// server that is down.
type refreshDownMovies struct{ *metadata.Static }

func (refreshDownMovies) Movie(context.Context, string) (metadata.Movie, error) {
	return metadata.Movie{}, errors.New("530")
}

// A refresh that fails on every try must not drop the rest of the chain:
// "Search when added" still searches once the last try has failed.
func TestSearchOnAddRunsWhenRefreshKeepsFailing(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	addFolder(t, s)
	svc, _, searched := runQueue(t, s, refreshDownMovies{&metadata.Static{Movies: []metadata.Movie{dune}}})
	id, _, err := svc.Add(ctx, dune, AddOptions{SearchOnAdd: true}, domain.Actor{Kind: "user", ID: 1})
	if err != nil {
		t.Fatal(err)
	}
	js := waitJobs(t, s, 3)
	if js[0].Kind != KindRefreshTitle || js[0].State != "failed" {
		t.Fatalf("refresh job %+v", js[0])
	}
	if got := <-searched; got != slotsOf(t, s, id)[0].ID {
		t.Fatalf("searched slot %d", got)
	}
}
