package mutants_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/janearc/game/internal/mutants"
)

// sink gathers the outcomes a run files, from the one goroutine the
// run files them on, and says so when asked from another.
type sink struct {
	mu   sync.Mutex
	made []mutants.Outcome
	each func()
}

// file keeps an outcome, and runs each, if there is one.
func (kept *sink) file(made mutants.Outcome) {
	kept.mu.Lock()
	kept.made = append(kept.made, made)
	kept.mu.Unlock()
	if kept.each != nil {
		kept.each()
	}
}

// sumsByName is the mutant sum of each outcome, by the mutant's name.
func sumsByName(made []mutants.Outcome) map[string]string {
	sums := map[string]string{}
	for _, one := range made {
		sums[one.Mutant().Name()] = one.Mutant().Sum("key")
	}
	return sums
}

// statesByName is the state of each outcome, by the mutant's name.
func statesByName(made []mutants.Outcome) map[string]string {
	states := map[string]string{}
	for _, one := range made {
		states[one.Mutant().Name()] = one.State()
	}
	return states
}

// a mutant's sum changes with each input alone: the test key's sum, the
// file, the function, what it changes, what it changes it to, and the
// file's source. the line is not an input, and moves nothing.
func TestAMutantSumChangesWithEachInputAlone(t *testing.T) {
	t.Parallel()
	base := mutants.NewMutant("a.go", "F", 3, "+", "-", []byte("src"))
	want := base.Sum("key")
	changed := map[string]string{
		"test key": base.Sum("other"),
		"file": mutants.NewMutant("b.go", "F", 3, "+", "-",
			[]byte("src")).Sum("key"),
		"function": mutants.NewMutant("a.go", "G", 3, "+", "-",
			[]byte("src")).Sum("key"),
		"before": mutants.NewMutant("a.go", "F", 3, "*", "-",
			[]byte("src")).Sum("key"),
		"after": mutants.NewMutant("a.go", "F", 3, "+", "*",
			[]byte("src")).Sum("key"),
		"source": mutants.NewMutant("a.go", "F", 3, "+", "-",
			[]byte("src2")).Sum("key"),
	}
	for input, got := range changed {
		if got == want {
			t.Errorf("changing the %s left the sum the same", input)
		}
	}
}

// the anti-test: the line moves whenever anything above it does, so it
// is no input, and the same mutant on another line has the same sum.
func TestAMutantSumDoesNotMoveWithItsLine(t *testing.T) {
	t.Parallel()
	one := mutants.NewMutant("a.go", "F", 3, "+", "-", []byte("s"))
	other := mutants.NewMutant("a.go", "F", 90, "+", "-", []byte("s"))
	if one.Sum("key") != other.Sum("key") {
		t.Error("a moved line changed the sum")
	}
}

// the anti-test for the word boundary: words that run together the same
// way across different fields are different sums.
func TestAMutantSumKeepsItsFieldsApart(t *testing.T) {
	t.Parallel()
	one := mutants.NewMutant("a.go", "FG", 1, "+", "-", nil)
	other := mutants.NewMutant("a.go", "F", 1, "G+", "-", nil)
	if one.Sum("key") == other.Sum("key") {
		t.Error("fields that run together gave one sum")
	}
}

// every outcome that is not a stopped mutant's is filed as it finishes.
func TestARunFilesEachOutcomeItFinishes(t *testing.T) {
	t.Parallel()
	kept := &sink{}
	opts := quick(t).Filing(kept.file)
	report, err := runBefore(t, context.Background(), fixture(t, ""), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept.made) != len(report.Outcomes()) || len(kept.made) == 0 {
		t.Errorf("filed %d of %d", len(kept.made),
			len(report.Outcomes()))
	}
	for _, one := range kept.made {
		if one.State() == "stopped" {
			t.Errorf("a stopped mutant was filed: %s", one.Mutant().Name())
		}
	}
}

// the anti-test: a run cancelled before it began has only stopped
// mutants, and files none.
func TestACancelledRunFilesNothing(t *testing.T) {
	t.Parallel()
	kept := &sink{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runBefore(t, ctx, fixture(t, ""), quick(t).Filing(kept.file))
	if len(kept.made) != 0 {
		t.Errorf("filed %d outcomes of a run that never began",
			len(kept.made))
	}
}

// an outcome known of a mutant that decides something stands for its
// run: the report says what was known, though the tests would say
// otherwise.
func TestAKnownOutcomeStandsForARun(t *testing.T) {
	t.Parallel()
	known := func(mutant mutants.Mutant) (mutants.Outcome, bool) {
		return mutants.NewOutcome(mutant, "survived", "known"), true
	}
	opts := quick(t).Knowing(known)
	report, err := runBefore(t, context.Background(), fixture(t, ""), opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range report.Outcomes() {
		if one.State() != "survived" || one.Failing() != "known" {
			t.Errorf("%s ran, and was %q", one.Mutant().Name(),
				one.State())
		}
	}
}

// a timeout known of a mutant stands for a run, like a kill: the
// report still says it timed out.
func TestAKnownTimeoutStandsForARun(t *testing.T) {
	t.Parallel()
	known := func(mutant mutants.Mutant) (mutants.Outcome, bool) {
		return mutants.NewOutcome(mutant, "timed out", "known"), true
	}
	report, err := runBefore(t, context.Background(), fixture(t, ""),
		quick(t).Knowing(known))
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range report.Outcomes() {
		if one.State() != "timed out" || one.Failing() != "known" {
			t.Errorf("%s ran, and was %q", one.Mutant().Name(),
				one.State())
		}
	}
}

// the anti-test: a broken outcome is run again, so the report has the
// states the tests give.
func TestAKnownBrokenIsRunAgain(t *testing.T) {
	t.Parallel()
	known := func(mutant mutants.Mutant) (mutants.Outcome, bool) {
		return mutants.NewOutcome(mutant, "broken", "known"), true
	}
	report, err := runBefore(t, context.Background(), fixture(t, ""),
		quick(t).Knowing(known))
	if err != nil {
		t.Fatal(err)
	}
	if countsOf(report)["broken"] != 0 {
		t.Errorf("a known broken stood for a run: %v", countsOf(report))
	}
}

// --again does not run a mutant that timed out: it counted killed.
func TestAgainReadsSurvivorsAndNotTimeouts(t *testing.T) {
	t.Parallel()
	again := mutants.ParseAgain("survived   a.go:1 a.go f: x => y\t\n" +
		"timed out  a.go:2 a.go g: x => y\t\n")
	if len(again) != 1 || !again["a.go f: x => y"] {
		t.Errorf("read %v", again)
	}
}

// a source file edited while a run goes does not reach it: its copies
// are made once at its start and its mutants are made from the bytes it
// read then. the outcomes filed after the edit are the outcomes filed
// without one, and their sums, which hold the source, are the same.
func TestAnEditMidRunDoesNotReachTheOutcomesFiled(t *testing.T) {
	t.Parallel()
	still := &sink{}
	_, err := runBefore(t, context.Background(), fixture(t, ""),
		quick(t).Filing(still.file))
	if err != nil {
		t.Fatal(err)
	}
	root := fixture(t, "")
	edited := &sink{}
	var once sync.Once
	edited.each = func() {
		once.Do(func() { appendTo(t, filepath.Join(root, "tiny.go")) })
	}
	_, err = runBefore(t, context.Background(), root,
		quick(t).Filing(edited.file))
	if err != nil {
		t.Fatal(err)
	}
	if !equalMaps(statesByName(still.made), statesByName(edited.made)) {
		t.Errorf("states moved: %v then %v", statesByName(still.made),
			statesByName(edited.made))
	}
	if !equalMaps(sumsByName(still.made), sumsByName(edited.made)) {
		t.Error("the sums of the mutants moved with an edit mid-run")
	}
}

// appendTo adds a comment to a file.
func appendTo(t *testing.T, path string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Error(err)
		return
	}
	defer file.Close()
	if _, err := file.WriteString("\n// edited while the run went\n"); err != nil {
		t.Error(err)
	}
}

// equalMaps is whether two maps hold the same pairs.
func equalMaps(one, other map[string]string) bool {
	if len(one) != len(other) {
		return false
	}
	for key, value := range one {
		if other[key] != value {
			return false
		}
	}
	return true
}
