package mutants_test

import (
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
)

// estimates keeps what a run says it will cost, each time it says it.
type estimates struct {
	lock   sync.Mutex
	totals []int
	bounds []time.Duration
}

// keep keeps one estimate.
func (got *estimates) keep(total int, bound time.Duration) {
	got.lock.Lock()
	defer got.lock.Unlock()
	got.totals = append(got.totals, total)
	got.bounds = append(got.bounds, bound)
}

// TestARunSaysOnceHowManyMutantsAndHowLong: the queue reads it.
func TestARunSaysOnceHowManyMutantsAndHowLong(t *testing.T) {
	root := answerOneEach(t)
	got := &estimates{}
	files, _ := disk(t)
	opts := askFor(count.One, byTheSecond).Estimating(got.keep)
	report := runWith(t, root, opts, files)
	ran := len(report.Outcomes())
	if len(got.totals) != count.One || got.totals[count.First] != ran ||
		got.bounds[count.First] <= time.Duration(count.Nothing) {
		t.Fatalf("estimated %v mutants in %v; the run had %d",
			got.totals, got.bounds, ran)
	}
}

// TestARunWithNoMutantsEstimatesNothing is the anti-test: a run that
// will run no mutant says no estimate.
func TestARunWithNoMutantsEstimatesNothing(t *testing.T) {
	root := answerOneEach(t)
	got := &estimates{}
	files, _ := disk(t)
	opts := askFor(count.One, byTheSecond).Estimating(got.keep).
		OnlyWhere(regexp.MustCompile(`^nowhere\.go:`))
	runWith(t, root, opts, files)
	if len(got.totals) != count.Nothing {
		t.Fatalf("a run of no mutants estimated %v", got.totals)
	}
}
