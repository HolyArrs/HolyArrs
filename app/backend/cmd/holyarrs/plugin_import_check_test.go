package main

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

func TestImportCheckStrictestWins(t *testing.T) {
	for _, c := range []struct {
		a, b string
		more bool
	}{
		{importer.CheckReject, importer.CheckReview, true},
		{importer.CheckReview, importer.CheckPass, true},
		{importer.CheckPass, importer.CheckPass, false},
		{importer.CheckPass, importer.CheckReject, false},
	} {
		if (strictness(c.a) > strictness(c.b)) != c.more {
			t.Errorf("%s vs %s", c.a, c.b)
		}
	}
}

func TestImportCheckTrouble(t *testing.T) {
	var tr importCheckTrouble
	tr.set("fp", "the plugin did not answer in time")
	if tr.Now()["fp"] == "" {
		t.Fatal("not recorded")
	}
	tr.clear("fp")
	if len(tr.Now()) != 0 {
		t.Fatal("not cleared")
	}
}
