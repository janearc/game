package main

import (
	"testing"
	"time"
)

// TestTheBenchSpeaksOfFourTimesTheWorkersAndAQuietRunOfThirtySeconds: the
// two numbers the docs give.
func TestTheBenchSpeaksOfFourTimesTheWorkersAndAQuietRunOfThirtySeconds(t *testing.T) {
	t.Parallel()
	if fourTimes != fourWorkers {
		t.Errorf("the second guess is %d times the workers, want %d", fourTimes, fourWorkers)
	}
	if quietFor != quietLimit {
		t.Errorf("a run may be quiet for %v, want 30s", quietFor)
	}
}

// the two numbers the docs give for the bench and the progress line.
const (
	fourWorkers = 4                // defined here: the docs say four times the workers
	quietLimit  = 30 * time.Second // defined here: the docs say thirty seconds
)
