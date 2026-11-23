package mutants

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

// tallyOf is a census over twoPackages, with these reasons, given these
// states in kept order; "" leaves a mutant unrecorded.
func tallyOf(letBy map[string]string, states ...string) []Score {
	kept := twoPackages()
	every := counting(kept, letBy)
	for index, state := range states {
		if state != "" {
			outcome := NewOutcome(kept[index].mutant, state, "")
			every.record(index, outcome, noDuration)
		}
	}
	return every.scores()
}

// TestACensusScoresEachPackageOnceEveryMutantRan: a package whose every
// mutant ran is exact, low and high its score; one cut short is going.
func TestACensusScoresEachPackageOnceEveryMutantRan(t *testing.T) {
	scores := tallyOf(nil, "killed", "survived", "stopped")
	a, b := scores[count.First], scores[count.One]
	made := a.Estimate()
	if a.Dir() != "a" || a.Why() != sample.Every || a.Sampled() ||
		made.Score != 50 || made.Low != 50 || made.High != 50 ||
		made.Run != 2 || made.Total != 2 || made.Survived != count.One {
		t.Errorf("a: %+v", a)
	}
	if b.Dir() != "b" || b.Why() != sample.Going ||
		b.Estimate().Run != count.Nothing {
		t.Errorf("b: %+v", b)
	}
}

// TestACensusCountsASurvivorLetByOutside is the anti-test: the same run
// with the survivor's reason given scores it outside, and the package
// is all killed.
func TestACensusCountsASurvivorLetByOutside(t *testing.T) {
	letBy := map[string]string{twoPackages()[count.One].mutant.Name(): "why"}
	scores := tallyOf(letBy, "killed", "survived", "killed")
	a, b := scores[count.First], scores[count.One]
	if a.Estimate().Score != 100 || a.Estimate().Survived != count.Nothing ||
		a.Estimate().Run != 2 {
		t.Errorf("a: %+v", a)
	}
	if b.Why() != sample.Every || b.Estimate().High != 100 {
		t.Errorf("b: %+v", b)
	}
}

// TestACensusOfNothingCountedHasNoScore: a package whose mutants all
// sat outside the score ran every one, and has no score to give.
func TestACensusOfNothingCountedHasNoScore(t *testing.T) {
	scores := tallyOf(nil, "unbuildable", "timed out", "")
	a := scores[count.First]
	if a.Why() != sample.Every ||
		count.Positive(a.Estimate().Killed+a.Estimate().Survived) {
		t.Errorf("a: %+v", a)
	}
}

// TestASampleScoresEachPackageItDrew: a sample run to its end scores
// every package, as a sample, stopped for every mutant.
func TestASampleScoresEachPackageItDrew(t *testing.T) {
	made, kept := drawnOver(t)
	for {
		index, more := made.next()
		if !more {
			break
		}
		made.record(index, NewOutcome(kept[index].mutant, "killed", ""),
			noDuration)
	}
	scores := made.scores()
	if len(scores) != len([]string{"a", "b"}) {
		t.Fatalf("scores %+v", scores)
	}
	for _, score := range scores {
		if !score.Sampled() || score.Why() != sample.Every ||
			score.Estimate().Score != 100 {
			t.Errorf("%+v", score)
		}
	}
}

// TestASampleNotStartedScoresGoing is the anti-test: a sample that
// started nothing has every package going.
func TestASampleNotStartedScoresGoing(t *testing.T) {
	made, _ := drawnOver(t)
	for _, score := range made.scores() {
		if score.Why() != sample.Going || !score.Sampled() {
			t.Errorf("%+v", score)
		}
	}
}

// TestNewScoreIsWhatItIsGiven: a score made by hand gives back each
// part it was made of.
func TestNewScoreIsWhatItIsGiven(t *testing.T) {
	made := sample.Estimate{Score: 75, Run: 4}
	score := NewScore("a", made, sample.Spent, true)
	if score.Dir() != "a" || score.Estimate() != made ||
		score.Why() != sample.Spent || !score.Sampled() {
		t.Errorf("%+v", score)
	}
}

// drawnWhole is a sample over twoPackages from a seed as one draw,
// within so many points.
func drawnWhole(t *testing.T, within float64) (*sampling, []work) {
	t.Helper()
	kept := twoPackages()
	asked := Options{}.Sampling(count.One, within).Whole()
	return asked.pacing(kept).(*sampling), kept
}

// orderOf is every index a sample hands out, each recorded as killed.
func orderOf(made *sampling, kept []work) []int {
	var order []int
	for {
		index, more := made.next()
		if !more {
			return order
		}
		order = append(order, index)
		made.record(index, NewOutcome(kept[index].mutant, "killed", ""),
			noDuration)
	}
}

// TestOneDrawRunsInTheWholeRunsOrder: with one draw the mutants start in
// the whole run's order, and the run stops for every mutant once all
// have run.
func TestOneDrawRunsInTheWholeRunsOrder(t *testing.T) {
	made, kept := drawnWhole(t, sample.DefaultHalfWidth)
	var want []int
	for _, id := range made.whole.Order() {
		index, _ := strconv.Atoi(id)
		want = append(want, index)
	}
	if got := orderOf(made, kept); !slices.Equal(got, want) ||
		made.why() != sample.Every {
		t.Errorf("order %v, want %v, why %v", got, want, made.why())
	}
}

// TestEachPackageDrawRunsPackageAfterPackage is the anti-test: without
// one draw a package's mutants all start before the next package's.
func TestEachPackageDrawRunsPackageAfterPackage(t *testing.T) {
	made, kept := drawnOver(t)
	got := orderOf(made, kept)
	last := got[len(got)-count.One]
	if len(got) != len(kept) || last != len(kept)-count.One {
		t.Errorf("order %v: b's one mutant is not last", got)
	}
}

// TestOneDrawStopsOnTheRunsInterval: with an interval any first score
// is within, the run stops after its first mutant, and each package's
// line says it was not stopped on, the one never run with no score.
func TestOneDrawStopsOnTheRunsInterval(t *testing.T) {
	made, kept := drawnWhole(t, 100)
	order := orderOf(made, kept)
	lines := made.lines()
	if len(order) != count.One || made.why() != sample.Interval ||
		!strings.Contains(whole(made), "stopped: interval") {
		t.Fatalf("order %v, said %q", order, lines)
	}
	for _, line := range lines[:len(lines)-count.One] {
		if !strings.Contains(line, notStoppedOn) {
			t.Errorf("a package's line: %q", line)
		}
	}
	for _, score := range made.scores() {
		if score.Why() != sample.Interval {
			t.Errorf("filed as %v: %+v", score.Why(), score)
		}
	}
}

// TestEachPackageDrawStopsEachOnItsOwn is the anti-test: without one
// draw the same interval stops each package after its own first score,
// and each says so.
func TestEachPackageDrawStopsEachOnItsOwn(t *testing.T) {
	kept := twoPackages()
	made := Options{}.Sampling(count.One, 100).pacing(kept).(*sampling)
	order := orderOf(made, kept)
	if len(order) != len([]string{"a", "b"}) {
		t.Errorf("order %v", order)
	}
	for _, line := range made.lines() {
		if strings.Contains(line, notStoppedOn) {
			t.Errorf("said %q", line)
		}
	}
}

// TestOneDrawSaysAPackageThatRanEveryMutant: with one draw run to its
// end each package ran every mutant, and says so, not that it was not
// stopped on.
func TestOneDrawSaysAPackageThatRanEveryMutant(t *testing.T) {
	made, kept := drawnWhole(t, sample.DefaultHalfWidth)
	orderOf(made, kept)
	for _, line := range made.lines() {
		if !strings.Contains(line, "stopped: every mutant") {
			t.Errorf("said %q", line)
		}
	}
}

// TestOneDrawIsSaidWhenItStarts: a sample of one draw says so when it
// starts; the option means nothing without a sample.
func TestOneDrawIsSaidWhenItStarts(t *testing.T) {
	said := Options{}.Sampling(count.One, 100).Whole().String()
	alone := Options{}.Whole().String()
	if !strings.HasSuffix(said, ", the whole run as one draw") ||
		strings.Contains(alone, "draw") {
		t.Errorf("said %q and %q", said, alone)
	}
}
