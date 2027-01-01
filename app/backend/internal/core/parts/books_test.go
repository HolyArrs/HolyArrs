package parts

import (
	"context"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A book is its own part, listed and switchable only while the books switch is
// on; turning it off persists and survives a restart with the switch off.
func TestBooksPartFollowsItsSwitch(t *testing.T) {
	Register()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()

	t.Setenv("HOLYARRS_FLAGS", "")
	p, ok := ForTitleKind("book")
	if !ok || p != Books || Valid(Books) || slices.Contains(All(), Books) {
		t.Fatalf("off: part %q %v, valid %v, all %v", p, ok, Valid(Books), All())
	}
	c := &Control{Store: s, Reg: jobs.NewRegistry()}
	if c.On(p) {
		t.Fatal("on without its switch")
	}

	t.Setenv("HOLYARRS_FLAGS", "books")
	if !Valid(Books) || !slices.Contains(All(), Books) || PartLabel(Books) != "Books" {
		t.Fatalf("on: valid %v, all %v, label %q", Valid(Books), All(), PartLabel(Books))
	}
	if !c.On(p) || !c.On(Movies) {
		t.Fatal("off with its switch")
	}
	// Turning Books off saves it and hides it from On(Books).
	if err := c.Set(ctx, Books, false, domain.System); err != nil {
		t.Fatalf("turn books off: %v", err)
	}
	if c.On(Books) {
		t.Fatal("books still on after Set(false)")
	}
	// Saving another part with the books switch off preserves Books being off.
	t.Setenv("HOLYARRS_FLAGS", "")
	cOff := &Control{Store: s, Reg: jobs.NewRegistry()}
	if err := cOff.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if err := cOff.Set(ctx, Music, false, domain.System); err != nil {
		t.Fatalf("turn music off with books switch off: %v", err)
	}
	t.Setenv("HOLYARRS_FLAGS", "books")
	cAgain := &Control{Store: s, Reg: jobs.NewRegistry()}
	if err := cAgain.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if cAgain.On(Books) {
		t.Fatal("books turned back on after saving another part with books switch off")
	}
	if err := cAgain.Set(ctx, Books, true, domain.System); err != nil {
		t.Fatalf("turn books back on: %v", err)
	}
	if !cAgain.On(Books) {
		t.Fatal("books still off after Set(true)")
	}
}
