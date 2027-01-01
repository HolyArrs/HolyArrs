package library

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A book that carries the id of its film is never given the film's details.
func TestRefreshDoesNotReadABookAsAMovie(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	book := &mediafiles.Title{Kind: "book", Name: "Dune", SortName: "Dune", MetadataSource: "holyarrs", SourceIDs: dune.IDs, NewPartsPolicy: "all",
		ReleaseGate: "released", GateDriver: "announced", WhyAdded: "by_hand", Status: "released", State: "active"}
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := database.Insert(tx, "titles", book, domain.System); return err }); err != nil {
		t.Fatal(err)
	}
	before := titleBy(t, s, book.ID)
	svc := &Service{Store: s, Metadata: &metadata.Static{Movies: []metadata.Movie{dune}}}
	if _, err := svc.RefreshTitle(ctx, book.ID, domain.System, nil); !errors.Is(err, ErrNoBookSource) {
		t.Fatalf("err %v", err)
	}
	if after := titleBy(t, s, book.ID); !reflect.DeepEqual(after, before) {
		t.Fatalf("the book changed from %+v to %+v", before, after)
	}
}
