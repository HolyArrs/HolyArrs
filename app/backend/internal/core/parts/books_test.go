package parts

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
)

// A book is its own part, on only while the books switch is, and no screen
// lists it yet.
func TestBooksPartFollowsItsSwitch(t *testing.T) {
	c := &Control{Reg: jobs.NewRegistry()}
	p, ok := ForTitleKind("book")
	if !ok || p != Books || Valid(Books) {
		t.Fatalf("part %q %v, listed %v", p, ok, Valid(Books))
	}
	t.Setenv("HOLYARRS_FLAGS", "")
	if c.On(p) {
		t.Fatal("on without its switch")
	}
	t.Setenv("HOLYARRS_FLAGS", "books")
	if !c.On(p) || !c.On(Movies) {
		t.Fatal("off with its switch")
	}
}
