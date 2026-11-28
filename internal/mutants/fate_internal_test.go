package mutants

import (
	"testing"
	"time"

	"github.com/janearc/game/internal/sample"
)

// a mutant that timed out under its package's measured limit counts as
// killed in the score: the tests noticed.
func TestATimedOutMutantCountsAsKilled(t *testing.T) {
	t.Parallel()
	mutant := NewMutant("a.go", "F", 1, "+", "-", nil)
	fate, did := fateOf(NewOutcome(mutant, "timed out", ""), nil)
	if fate != sample.Killed || !did {
		t.Errorf("a timeout is %v, ran %v", fate, did)
	}
}

// the anti-test: a broken mutant is outside the score, and a stopped
// one did not run.
func TestABrokenMutantIsOutsideTheScore(t *testing.T) {
	t.Parallel()
	mutant := NewMutant("a.go", "F", 1, "+", "-", nil)
	fate, did := fateOf(NewOutcome(mutant, "broken", "x"), nil)
	if fate != sample.Outside || !did {
		t.Errorf("broken is %v, ran %v", fate, did)
	}
	_, did = fateOf(NewOutcome(mutant, "stopped", ""), nil)
	if did {
		t.Error("a stopped mutant ran")
	}
}

// each package's mutant timeout is twice its measured suite, and not
// less than the floor; a timeout given overrides every package's.
func TestEachPackageGetsTwiceItsMeasuredSuite(t *testing.T) {
	t.Parallel()
	suites := []Suite{NewSuite("big", 150*time.Second, 1),
		NewSuite("small", time.Second, 1)}
	opts := Ask(1, 0).measured(suites)
	if got := opts.limitOf("big"); got != 300*time.Second {
		t.Errorf("a suite of 150s gives its mutants %v", got)
	}
	if got := opts.limitOf("small"); got != timeoutFloor {
		t.Errorf("a suite of 1s gives its mutants %v", got)
	}
	given := Ask(1, 7*time.Second).measured(suites)
	if got := given.limitOf("big"); got != 7*time.Second {
		t.Errorf("a timeout given gave %v", got)
	}
}

// the header line says each package's timeout.
func TestTheHeaderSaysEachPackagesTimeout(t *testing.T) {
	t.Parallel()
	var said []string
	opts := Ask(1, 0).Telling(func(line string) { said = append(said, line) })
	opts.measured([]Suite{NewSuite("big", 150*time.Second, 1)})
	if len(said) != 1 || said[0] != "mutant timeout: big 5m00s, 2 times "+
		"its suite of 2m30s" {
		t.Errorf("said %q", said)
	}
}

// an unchanged suite that fails names the tests that failed; with none
// named, it is the first line go printed.
func TestAnUnchangedFailureNamesTheTests(t *testing.T) {
	t.Parallel()
	output := []byte("--- FAIL: TestOne (0.00s)\n--- FAIL: TestTwo (0.00s)\n")
	if got := unchangedFailure(output, nil); got !=
		"the unchanged tests fail: TestOne, TestTwo" {
		t.Errorf("said %q", got)
	}
	built := []byte("# x\nx.go:1: undefined: y\nFAIL\tx [build failed]\n")
	if got := unchangedFailure(built, nil); got !=
		"the unchanged package did not build: x.go:1: undefined: y" {
		t.Errorf("said %q", got)
	}
}

// the linker's warning at the head of the output is not why a suite
// failed: the test that failed is named.
func TestALinkerWarningIsNotWhyASuiteFailed(t *testing.T) {
	t.Parallel()
	output := []byte("ld: warning: ignoring duplicate libraries: " +
		"'-lobjc'\n--- FAIL: TestDraw (1.20s)\nFAIL\n")
	if got := unchangedFailure(output, nil); got !=
		"the unchanged tests fail: TestDraw" {
		t.Errorf("said %q", got)
	}
	only := []byte("ld: warning: ignoring duplicate libraries: " +
		"'-lobjc'\nsomething else went wrong\n")
	if got := unchangedFailure(only, nil); got !=
		"something else went wrong" {
		t.Errorf("said %q", got)
	}
}

// a suite that go test's own limit ended says so, and not a line of the
// stack it printed.
func TestASuiteGoTestTimedOutSaysSo(t *testing.T) {
	t.Parallel()
	output := []byte("ld: warning: ignoring duplicate libraries\n" +
		"panic: test timed out after 10m0s\n\trunning tests:\n")
	if got := unchangedFailure(output, nil); got != "the unchanged suite "+
		"ran past go test's own time limit: panic: test timed out "+
		"after 10m0s" {
		t.Errorf("said %q", got)
	}
}
