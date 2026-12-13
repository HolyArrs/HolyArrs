package requests

import (
	"context"
	"errors"
	"testing"
)

// One approval can add a further copy nobody asked for on its own.
func TestApproveAlsoAddsFurtherCopy(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	plain, err := r.svc.Ask(ctx, r.ana, "693134")
	if err != nil {
		t.Fatal(err)
	}
	got, said, err := r.svc.ApproveSaying(ctx, plain.Ask.ID, r.luis, ApproveOptions{AlsoCopies: []AlsoCopy{{Quality: QualityFourK}}})
	if err != nil || said != "" || got.TitleID == nil || got.FourK {
		t.Fatalf("approve %+v %q %v", got, said, err)
	}
	var all, fourK int
	if err := r.st.Read().QueryRow(`SELECT count(*), count(*) FILTER (WHERE label = '4K') FROM versions WHERE title_id = ?`, *got.TitleID).Scan(&all, &fourK); err != nil {
		t.Fatal(err)
	}
	if all != 2 || fourK != 1 {
		t.Fatalf("versions %d, 4K %d", all, fourK)
	}
}

// A further copy that is no line refuses the approval and leaves the ask.
func TestApproveAlsoUnknownLine(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	plain, err := r.svc.Ask(ctx, r.ana, "693134")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Approve(ctx, plain.Ask.ID, r.luis, ApproveOptions{AlsoCopies: []AlsoCopy{{Quality: "nope"}}}); !errors.Is(err, ErrQualityNotOffered) {
		t.Fatalf("err %v", err)
	}
}
