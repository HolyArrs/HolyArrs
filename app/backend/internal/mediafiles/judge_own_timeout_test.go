package mediafiles

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// TestRunSpecTriesAgain: one timeout is not an answer. A quick pattern that
// ran out of time because the process was paused gets its real result on the
// next try, and a pattern that always runs out of time stops after specTries.
func TestRunSpecTriesAgain(t *testing.T) {
	late := errors.New("match timeout")
	for _, want := range []bool{true, false} {
		calls := 0
		hit, err := runSpec(func() (bool, error) {
			calls++
			if calls == 1 {
				return false, late
			}
			return want, nil
		})
		if hit != want || err != nil || calls != 2 {
			t.Fatalf("after one timeout: hit %v, err %v, %d calls; want %v, no error, 2 calls", hit, err, calls, want)
		}
	}
	calls := 0
	if hit, err := runSpec(func() (bool, error) { calls++; return false, late }); hit || err == nil || calls != specTries {
		t.Fatalf("always out of time: hit %v, err %v, %d calls; want no hit, an error, %d calls", hit, err, calls, specTries)
	}
}

// TestSpecTimeoutRunsOnce: a pattern that ran out of time is not run again,
// so an imported trait with a slow pattern costs its timeout once, not on
// every Release judged.
func TestSpecTimeoutRunsOnce(t *testing.T) {
	re, err := CompileSpecPattern("name", `^(a+)+$`)
	if err != nil {
		t.Fatal(err)
	}
	s := ownSpec{OwnSpec: OwnSpec{Name: "slow", Kind: "name", Value: `^(a+)+$`}, re: re}
	text := strings.Repeat("a", 40) + "!"
	if s.match("slow-trait-test", text) {
		t.Fatal("a timed-out pattern fits")
	}
	start := time.Now()
	for range 5 {
		if s.match("slow-trait-test", text) {
			t.Fatal("a timed-out pattern fits")
		}
	}
	if d := time.Since(start); d > specTimeout {
		t.Fatalf("the timed-out pattern ran again: 5 matches took %s", d)
	}
}
