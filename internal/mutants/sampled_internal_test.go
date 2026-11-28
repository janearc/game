package mutants

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

// twoPackages is three kept mutants: two in one package, one in
// another.
func twoPackages() []work {
	return []work{
		{NewMutant("a/a.go", "F", count.One, "x", "y", nil), pkg{dir: "a"}},
		{NewMutant("a/a.go", "G", count.One, "x", "z", nil), pkg{dir: "a"}},
		{NewMutant("b/b.go", "H", count.One, "x", "y", nil), pkg{dir: "b"}},
	}
}

// drawnOver is a sample over twoPackages from a seed, within an
// interval no partial run meets.
func drawnOver(t *testing.T) (*sampling, []work) {
	t.Helper()
	kept := twoPackages()
	asked := Options{}.Sampling(count.One, sample.DefaultHalfWidth)
	return asked.pacing(kept).(*sampling), kept
}

// whole is the line a sample says of the whole run.
func whole(made *sampling) string {
	lines := made.lines()
	return lines[count.Last(len(lines))]
}

// TestASampleLeftGoingSaysItIsRunning: a sample that started nothing,
// as a run cancelled before its mutants is, says the run is running,
// and each package that it has no score yet.
func TestASampleLeftGoingSaysItIsRunning(t *testing.T) {
	made, _ := drawnOver(t)
	lines := made.lines()
	if len(lines) != len([]string{"a", "b", "the run"}) ||
		!strings.Contains(whole(made), "running") ||
		!strings.Contains(lines[count.First], "sample: a: no score yet") {
		t.Errorf("said %q", lines)
	}
}

// TestASampleRunToItsEndSaysEveryMutant is the anti-test: once every
// mutant is recorded, the run stopped for every mutant.
func TestASampleRunToItsEndSaysEveryMutant(t *testing.T) {
	made, kept := drawnOver(t)
	for {
		index, more := made.next()
		if !more {
			break
		}
		made.record(index, NewOutcome(kept[index].mutant, "killed", ""),
			noDuration)
	}
	if !strings.Contains(whole(made), "3 of 3 run, stopped: every mutant") {
		t.Errorf("said %q", made.lines())
	}
}

// TestAStoppedMutantHasNoFate: a mutant a cancel stopped did not run,
// so the sample records nothing of it.
func TestAStoppedMutantHasNoFate(t *testing.T) {
	made, kept := drawnOver(t)
	made.record(count.First, NewOutcome(kept[count.First].mutant, "stopped",
		""), noDuration)
	if !strings.Contains(whole(made), "0 of 3 run") {
		t.Errorf("said %q", made.lines())
	}
}

// TestAMutantThatRanHasAFate is the anti-test: a mutant that could not be
// run (broken) ran, and is recorded outside the score.
func TestAMutantThatRanHasAFate(t *testing.T) {
	made, kept := drawnOver(t)
	made.record(count.First, NewOutcome(kept[count.First].mutant,
		"broken", ""), noDuration)
	if !strings.Contains(whole(made), "no score yet, 1 of 3 run") {
		t.Errorf("said %q", made.lines())
	}
}

// TestASampleLeavesOutWhatItNeverStarted: of the kept mutants only the
// started are kept, and every outcome past them stays.
func TestASampleLeavesOutWhatItNeverStarted(t *testing.T) {
	kept := twoPackages()
	var outcomes []Outcome
	for _, job := range kept {
		outcomes = append(outcomes, NewOutcome(job.mutant, "stopped", ""))
	}
	got := startedOnly(outcomes, []bool{true, false})
	if len(got) != len([]string{"first", "past"}) ||
		got[count.One].mutant.function != "H" {
		t.Errorf("kept %v", got)
	}
}

// TestASampleKeepsWhatItStarted is the anti-test: every one started is
// kept.
func TestASampleKeepsWhatItStarted(t *testing.T) {
	kept := twoPackages()
	var outcomes []Outcome
	for _, job := range kept {
		outcomes = append(outcomes, NewOutcome(job.mutant, "killed", ""))
	}
	if got := startedOnly(outcomes, []bool{true, true, true}); len(got) !=
		len(kept) {
		t.Errorf("kept %v", got)
	}
}

// TestACancelledRunHandsNothingMore: once the run is cancelled, the
// hand starts nothing and closes next, and a hand after that does
// nothing.
func TestACancelledRunHandsNothingMore(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	run := &running{ctx: ctx, pace: &census{total: count.One},
		next: make(chan int, count.One), started: make([]bool, count.One)}
	run.hand()
	run.hand()
	if _, open := <-run.next; open || run.started[count.First] {
		t.Error("a cancelled run handed out a mutant")
	}
}

// TestARunningRunHandsTheNext is the anti-test: a run going on hands
// out the next mutant and marks it started.
func TestARunningRunHandsTheNext(t *testing.T) {
	run := &running{ctx: context.Background(),
		pace: &census{total: count.One}, next: make(chan int, count.One),
		started: make([]bool, count.One)}
	run.hand()
	if index, open := <-run.next; !open || index != count.First ||
		!run.started[count.First] {
		t.Error("a running run handed out nothing")
	}
}

// kindsSource has one of each kind of change the mutator makes.
const kindsSource = `package kinds

import "math"

func F(a, b int, c float64) int {
	a += b
	a++
	if a < -b {
		return a * 2
	}
	return int(math.Min(c, 1.5))
}
`

// kindsOf is each kind of change of kindsSource, by how many mutants
// make it.
func kindsOf(t *testing.T) map[string]int {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "kinds.go")
	if err := os.WriteFile(path, []byte(kindsSource), ownerWrites); err != nil {
		t.Fatal(err)
	}
	made, err := of(root, "kinds.go")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, mutant := range made {
		kinds[mutant.operator]++
	}
	return kinds
}

// TestEachMutantSaysItsKindOfChange: the draw deals by operator, so
// every mutant the mutator makes names one of the seven kinds.
func TestEachMutantSaysItsKindOfChange(t *testing.T) {
	kinds := kindsOf(t)
	for _, kind := range []string{arithmetic, comparison, sign, literal,
		call, negate, empty} {
		if !count.Positive(kinds[kind]) {
			t.Errorf("no %s change in %v", kind, kinds)
		}
	}
	if count.Positive(kinds[""]) {
		t.Errorf("a mutant with no kind: %v", kinds)
	}
}

// TestAKindIsTheChangesOwn is the anti-test: a comparison is not
// counted as arithmetic. the source has two comparison changes, < to
// <= and to >=, and they are counted as comparisons and nothing else.
func TestAKindIsTheChangesOwn(t *testing.T) {
	if kinds := kindsOf(t); kinds[comparison] != len([]string{"<=", ">="}) {
		t.Errorf("comparisons: %v", kinds)
	}
}
