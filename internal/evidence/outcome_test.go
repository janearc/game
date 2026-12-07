package evidence_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/evidence"
)

// the mutant sums the outcome tests file under.
const (
	mutantOne = "aa01"
	mutantTwo = "bb02"
)

// outcomeOf is an outcome of the mutant under pkgA and sumOne.
func outcomeOf(mutant, state string) evidence.Outcome {
	return evidence.Outcome{Package: pkgA, Sum: sumOne, Mutant: mutant,
		Name: "a.go f: + => -", File: "a.go", Line: 3, State: state}
}

// an outcome filed is read back whole, listed by name, and filed in a
// folder the results' .gitignore covers.
func TestAnOutcomeIsFiledAndReadBack(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	want := outcomeOf(mutantOne, "killed")
	want.Failing = "TestF"
	if _, err := store.FileOutcome(want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.GetOutcome(pkgA, sumOne, mutantOne)
	if err != nil || !ok || got != want {
		t.Errorf("got %+v, %v, %v", got, ok, err)
	}
	all, err := store.Outcomes(pkgA, sumOne)
	if err != nil || len(all) != 1 || all[0] != want {
		t.Errorf("listed %+v, %v", all, err)
	}
	ignore := filepath.Join(repo, ".game5", "testing", "results",
		".gitignore")
	if text, err := os.ReadFile(ignore); err != nil || string(text) != "*\n" {
		t.Errorf("the results' .gitignore: %q, %v", text, err)
	}
}

// under one mutant sum a survivor is never replaced by a later kill:
// the worse stands.
func TestASurvivorIsNotReplacedByALaterKill(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	for _, state := range []string{"survived", "killed"} {
		if _, err := store.FileOutcome(outcomeOf(mutantOne, state)); err != nil {
			t.Fatal(err)
		}
	}
	got, _, _ := store.GetOutcome(pkgA, sumOne, mutantOne)
	if got.State != "survived" {
		t.Errorf("a kill replaced a survivor: %q", got.State)
	}
}

// the anti-test: a state that decides something replaces a broken one,
// a survivor replaces a timeout, which is a kill, but a kill does not
// replace a timeout, nor a timeout a survivor.
func TestAnOutcomeOfLowerRankDoesNotReplaceOneOfHigher(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	steps := []struct{ put, stands string }{
		{"broken", "broken"}, {"timed out", "timed out"},
		{"killed", "timed out"}, {"survived", "survived"},
		{"timed out", "survived"},
	}
	for _, step := range steps {
		if _, err := store.FileOutcome(outcomeOf(mutantOne, step.put)); err != nil {
			t.Fatal(err)
		}
		got, _, _ := store.GetOutcome(pkgA, sumOne, mutantOne)
		if got.State != step.stands {
			t.Errorf("after %q: %q, want %q", step.put, got.State,
				step.stands)
		}
	}
}

// outcomes are kept apart by test key and by mutant: another sum or
// another mutant does not see them.
func TestOutcomesAreKeptByKeyAndMutant(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	if _, err := store.FileOutcome(outcomeOf(mutantOne, "killed")); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.GetOutcome(pkgA, sumTwo, mutantOne); ok {
		t.Error("an outcome was found under another test key")
	}
	if _, ok, _ := store.GetOutcome(pkgA, sumOne, mutantTwo); ok {
		t.Error("an outcome was found under another mutant")
	}
}

// a state that is not an outcome, such as stopped, is refused and
// nothing is filed.
func TestAStoppedMutantIsNotAnOutcome(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	if _, err := store.FileOutcome(outcomeOf(mutantOne, "stopped")); err == nil {
		t.Error("a stopped mutant was filed")
	}
	if all, _ := store.Outcomes(pkgA, sumOne); len(all) != 0 {
		t.Errorf("filed %+v", all)
	}
}

// a file in the folder that is not an outcome is a warning, the good
// ones are still given; Latest and LatestMutation pass over the folder.
func TestADamagedOutcomeIsAWarningAndTheFolderIsPassedOver(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	if _, err := store.FileOutcome(outcomeOf(mutantOne, "killed")); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(repo, ".game5", "testing", "results", pkgA,
		sumOne+".mutants", mutantTwo+".json")
	if err := os.WriteFile(bad, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	all, err := store.Outcomes(pkgA, sumOne)
	if len(all) != 1 || !evidence.IsWarning(err) {
		t.Errorf("listed %+v, %v", all, err)
	}
	if _, ok, err := store.Latest(pkgA); ok || err != nil {
		t.Errorf("Latest over the folder: %v, %v", ok, err)
	}
	if _, ok, err := store.LatestMutation(pkgA); ok || err != nil {
		t.Errorf("LatestMutation over the folder: %v, %v", ok, err)
	}
	written, err := store.FileOutcome(outcomeOf(mutantTwo, "survived"))
	if err != nil || !written {
		t.Fatalf("a damaged file was not replaced: %v, %v", written, err)
	}
	got, ok, err := store.GetOutcome(pkgA, sumOne, mutantTwo)
	if err != nil || !ok || got.State != "survived" {
		t.Errorf("after the replacement: %+v, %v, %v", got, ok, err)
	}
	if all, err := store.Outcomes(pkgA, sumOne); len(all) != 2 || err != nil {
		t.Errorf("listed %+v, %v", all, err)
	}
}

// the anti-test: a good file is not taken for a damaged one, and what
// stands is left, and not said to be written.
func TestAGoodOutcomeIsNotReplacedAsIfDamaged(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	if _, err := store.FileOutcome(outcomeOf(mutantOne, "survived")); err != nil {
		t.Fatal(err)
	}
	written, err := store.FileOutcome(outcomeOf(mutantOne, "killed"))
	if err != nil || written {
		t.Errorf("a kill over a good survivor: %v, %v", written, err)
	}
}

// only killed, timed out, survived and unbuildable are reused: a
// timeout under a package's measured limit is a kill.
func TestOnlyDecidedOutcomesAreReusable(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]bool{"killed": true,
		"survived": true, "unbuildable": true, "timed out": true,
		"broken": false, "stopped": false} {
		if evidence.Reusable(state) != want {
			t.Errorf("Reusable(%q) is not %v", state, want)
		}
	}
}
