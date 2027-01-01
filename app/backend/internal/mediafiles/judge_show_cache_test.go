package mediafiles

import (
	"fmt"
	"testing"
)

func TestSourceFormsCacheBounded(t *testing.T) {
	for i := range sourceFormsCap + 500 {
		_ = sourceForm(fmt.Sprintf("Episode Title %d", i))
	}
	sourceFormsMu.RLock()
	n := len(sourceForms)
	sourceFormsMu.RUnlock()
	if n > sourceFormsCap {
		t.Fatalf("sourceForms grew to %d, want <= %d", n, sourceFormsCap)
	}
}
