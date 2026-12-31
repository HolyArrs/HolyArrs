package mediafiles

import (
	"errors"
	"fmt"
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

// latePattern runs out of time for its first `late` runs, then fits.
type latePattern struct{ late, runs int }

func (p *latePattern) MatchString(string) (bool, error) {
	if p.runs++; p.runs <= p.late {
		return false, errors.New("match timeout")
	}
	return true, nil
}

// TestSpecMatchTriesAgain: match itself tries again, and lists a pattern
// only when every try ran out of time.
func TestSpecMatchTriesAgain(t *testing.T) {
	for _, c := range []struct {
		late   int
		listed bool
	}{{1, false}, {specTries, true}} {
		s := ownSpec{OwnSpec: OwnSpec{Name: "late", Value: "late"}, re: &latePattern{late: c.late}}
		trait := fmt.Sprintf("late-%d", c.late)
		t.Cleanup(func() { timedOut.Delete(trait + "|late") })
		hit := s.match(trait, "name")
		_, listed := timedOut.Load(trait + "|late")
		if hit == c.listed || listed != c.listed {
			t.Errorf("%d timeouts: hit %v, listed %v", c.late, hit, listed)
		}
	}
}

// TestSpecTimeoutRunsOnce: a pattern that ran out of time on every try is
// not run again, so an imported trait with a slow pattern pays for its
// tries once, not on every Release judged.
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
