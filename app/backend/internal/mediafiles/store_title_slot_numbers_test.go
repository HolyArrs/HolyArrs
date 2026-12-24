package mediafiles

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestTitleSlotNumbersReadsEpisodeAliases(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, title_id INTEGER, numbers TEXT, air_date TEXT);
		CREATE TABLE slots (id INTEGER PRIMARY KEY, item_id INTEGER, state TEXT);
		INSERT INTO items VALUES (7, 1, '{"season":0,"episode":19,"aliases":[{"season":8,"episode":21,"tvdb_id":67890}]}', NULL);
		INSERT INTO slots VALUES (9, 7, 'in_library')`); err != nil {
		t.Fatal(err)
	}

	got, err := TitleSlotNumbers(context.Background(), db, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !hasAlias(got[0], 8, 21) || len(got[0].Aliases) != 1 || got[0].Aliases[0].TVDBID != 67890 {
		t.Fatalf("aliases not read from item numbers: %+v", got)
	}
}

// Rows made before aliases existed (no key, null, empty) still read.
func TestTitleSlotNumbersReadsRowsWithoutAliases(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, title_id INTEGER, numbers TEXT, air_date TEXT);
		CREATE TABLE slots (id INTEGER PRIMARY KEY, item_id INTEGER, state TEXT);
		INSERT INTO items VALUES (1, 1, '{"season":1,"episode":1}', NULL), (2, 1, '{"season":1,"episode":2,"aliases":null}', NULL),
		  (3, 1, '{"season":1,"episode":3,"aliases":[]}', NULL), (4, 1, '{}', NULL);
		INSERT INTO slots VALUES (1,1,'in_library'),(2,2,'in_library'),(3,3,'in_library'),(4,4,'in_library')`); err != nil {
		t.Fatal(err)
	}
	got, err := TitleSlotNumbers(context.Background(), db, 1)
	if err != nil || len(got) != 4 {
		t.Fatalf("got %+v err %v", got, err)
	}
}

// The numbers release names use are the alt numbers, and only when both are
// set: an alt season alone names no episode.
func TestTitleSlotNumbersNamedNumbers(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, title_id INTEGER, numbers TEXT, air_date TEXT);
		CREATE TABLE slots (id INTEGER PRIMARY KEY, item_id INTEGER, state TEXT);
		INSERT INTO items VALUES (1, 1, '{"season":1,"episode":2,"alt_season":1,"alt_episode":3}', NULL),
		  (2, 1, '{"season":1,"episode":4,"alt_season":2}', NULL), (3, 1, '{"season":1,"episode":5}', NULL);
		INSERT INTO slots VALUES (1,1,'wanted'),(2,2,'wanted'),(3,3,'wanted')`); err != nil {
		t.Fatal(err)
	}
	got, err := TitleSlotNumbers(context.Background(), db, 1)
	if err != nil || len(got) != 3 {
		t.Fatalf("got %+v err %v", got, err)
	}
	if !got[0].NamedIs(1, 3) || !got[0].StoredIs(1, 2) {
		t.Errorf("alt numbers not read: %+v", got[0])
	}
	if got[1].NamedIs(2, 0) || got[1].NamedSeason != 0 || got[1].NamedEpisode != 0 {
		t.Errorf("an alt season with no alt episode named an episode: %+v", got[1])
	}
	if got[2].NamedSeason != 0 || got[2].NamedEpisode != 0 {
		t.Errorf("no alt numbers should name nothing: %+v", got[2])
	}
}

func hasAlias(n NumberedSlot, season, episode int) bool {
	_, ok := n.AliasOf(season, episode)
	return ok
}
