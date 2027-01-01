package sources

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestOtherListingsUsesInfoHashIndex(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()

	rows, err := st.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+otherListingsSQL, hashSpellingsJSON("0123456789abcdef0123456789abcdef01234567"), "Primary", "[1]")
	if err != nil {
		t.Fatalf("explain query plan: %v", err)
	}
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatalf("scan plan: %v", err)
		}
		plan = append(plan, detail)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("plan rows err: %v", err)
	}
	joined := strings.Join(plan, "\n")
	if !strings.Contains(joined, "SEARCH releases USING INDEX releases_info_hash") {
		t.Fatalf("expected releases_info_hash index search, got:\n%s", joined)
	}
	if strings.Contains(joined, "SCAN releases") {
		t.Fatalf("unexpected full scan of releases:\n%s", joined)
	}

	var srcID int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		srcID, err = database.Insert(tx, "sources", &domain.Source{
			Name: "Test", Format: "torznab", Protocol: "torrent",
			URL: "https://example.invalid", State: "enabled",
		}, domain.System)
		return err
	}); err != nil {
		t.Fatalf("insert source: %v", err)
	}

	lo := "0123456789abcdef0123456789abcdef01234567"
	hi := strings.ToUpper(lo)
	insert := func(name string, hash string, slots []int64) {
		t.Helper()
		if err := st.Write(ctx, func(tx *sql.Tx) error {
			_, err := database.Insert(tx, "releases", &domain.Release{
				SourceID: srcID, Name: name, Protocol: "torrent", Size: 1000, FoundBy: "feed",
				InfoHash: &hash, MatchedSlotIDs: slots, State: "held",
			}, domain.System)
			return err
		}); err != nil {
			t.Fatalf("insert release %s: %v", name, err)
		}
	}
	insert("Primary", lo, []int64{10})
	insert("AltLower", lo, []int64{10})
	insert("AltUpper", hi, []int64{11})
	insert("OtherSlot", lo, []int64{99})
	insert("OtherHash", "fedcba9876543210fedcba9876543210fedcba98", []int64{10})

	var got []string
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		got, err = OtherListingsTx(tx, lo, "Primary", []int64{10, 11})
		return err
	}); err != nil {
		t.Fatalf("OtherListingsTx: %v", err)
	}
	slices.Sort(got)
	want := []string{"AltLower", "AltUpper"}
	if !slices.Equal(got, want) {
		t.Fatalf("OtherListingsTx = %v, want %v", got, want)
	}
}

func TestKnownFakesBatchedParity(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()

	var srcID, fakeSameID, nonFakeID, fakeDiffID int64
	hashA := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		srcID, err = database.Insert(tx, "sources", &domain.Source{
			Name: "Test", Format: "torznab", Protocol: "torrent",
			URL: "https://example.invalid", State: "enabled",
		}, domain.System)
		if err != nil {
			return err
		}
		fakeVerdict := map[string]any{
			"reasons": []any{map[string]any{"rule": fakeRule, "detail": "fake release"}},
		}
		fakeSameID, err = database.Insert(tx, "releases", &domain.Release{
			SourceID: srcID, Name: "Fake.Same", Protocol: "torrent", Size: 500, FoundBy: "feed",
			InfoHash: &hashA, Verdict: fakeVerdict, State: "refused",
		}, domain.System)
		if err != nil {
			return err
		}
		nonFakeID, err = database.Insert(tx, "releases", &domain.Release{
			SourceID: srcID, Name: "Good.One", Protocol: "torrent", Size: 500, FoundBy: "feed",
			InfoHash: &hashA, Verdict: map[string]any{"reasons": []any{map[string]any{"rule": "other", "detail": "nope"}}}, State: "refused",
		}, domain.System)
		if err != nil {
			return err
		}
		fakeDiffID, err = database.Insert(tx, "releases", &domain.Release{
			SourceID: srcID, Name: "Fake.Diff", Protocol: "torrent", Size: 999, FoundBy: "feed",
			InfoHash: &hashA, Verdict: fakeVerdict, State: "refused",
		}, domain.System)
		return err
	}); err != nil {
		t.Fatalf("seed releases: %v", err)
	}

	s := &Searcher{Store: st}
	all := []found{
		{relID: fakeSameID, item: Item{InfoHash: hashA, Size: 500}},
		{relID: nonFakeID, item: Item{InfoHash: hashA, Size: 500}},
		{relID: fakeDiffID, item: Item{InfoHash: hashA, Size: 1234}},
		{relID: 999999, item: Item{InfoHash: hashA, Size: 500}},
	}
	s.knownFakes(ctx, all)

	if all[0].item.Fake != "fake release" || all[0].relID != fakeSameID {
		t.Fatalf("same fake: got relID=%d fake=%q, want relID=%d fake=%q", all[0].relID, all[0].item.Fake, fakeSameID, "fake release")
	}
	if all[1].item.Fake != "" || all[1].relID != nonFakeID {
		t.Fatalf("non-fake: got relID=%d fake=%q, want relID=%d fake=\"\"", all[1].relID, all[1].item.Fake, nonFakeID)
	}
	if all[2].relID != 0 || all[2].item.Fake != "" {
		t.Fatalf("diff fake: got relID=%d fake=%q, want relID=0 fake=\"\"", all[2].relID, all[2].item.Fake)
	}
	if all[3].relID != 999999 || all[3].item.Fake != "" {
		t.Fatalf("missing id: got relID=%d fake=%q, want relID=999999 fake=\"\"", all[3].relID, all[3].item.Fake)
	}
}
