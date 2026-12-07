package evidence_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/janearc/game/internal/evidence"
)

// raceRounds is how many fresh mutants a kill and a survivor race over.
const raceRounds = 300

// a kill and a survivor filed at once for one mutant by two stores, as
// two processes would, leave the survivor, whichever lands first.
func TestAKillCannotLandOverASurvivorInARace(t *testing.T) {
	t.Parallel()
	one, repo := open(t)
	other, err := evidence.Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	for round := range raceRounds {
		mutant := fmt.Sprintf("%04x", round)
		var group sync.WaitGroup
		for _, filing := range []struct {
			store *evidence.Store
			state string
		}{{one, "killed"}, {other, "survived"}} {
			group.Add(1)
			go func() {
				defer group.Done()
				made := outcomeOf(mutant, filing.state)
				if _, err := filing.store.FileOutcome(made); err != nil {
					t.Error(err)
				}
			}()
		}
		group.Wait()
		got, _, _ := one.GetOutcome(pkgA, sumOne, mutant)
		if got.State != "survived" {
			t.Fatalf("round %d: the kill stands over the survivor", round)
		}
	}
}

// across two stores, a survivor one filed is not replaced by a kill the
// other files afterward, and the kill is not said to have been written.
func TestAReusedSurvivorIsNotReplacedByAKillFromAnotherProcess(t *testing.T) {
	t.Parallel()
	one, repo := open(t)
	other, err := evidence.Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	if _, err := one.FileOutcome(outcomeOf(mutantOne, "survived")); err != nil {
		t.Fatal(err)
	}
	written, err := other.FileOutcome(outcomeOf(mutantOne, "killed"))
	if err != nil || written {
		t.Errorf("a kill over a survivor: written %v, %v", written, err)
	}
	got, _, _ := one.GetOutcome(pkgA, sumOne, mutantOne)
	if got.State != "survived" {
		t.Errorf("the survivor became %q", got.State)
	}
}

// the outcomes of a package are given under every key it has any under,
// each with its key.
func TestAllOutcomesAreGivenUnderEveryKey(t *testing.T) {
	t.Parallel()
	store, _ := open(t)
	for _, sum := range []string{sumOne, sumTwo} {
		made := outcomeOf(mutantOne, "killed")
		made.Sum = sum
		if _, err := store.FileOutcome(made); err != nil {
			t.Fatal(err)
		}
	}
	all, err := store.AllOutcomes(pkgA)
	if err != nil || len(all) != 2 || all[0].Sum == all[1].Sum {
		t.Errorf("all: %+v, %v", all, err)
	}
	if none, _ := store.AllOutcomes("other/pkg"); len(none) != 0 {
		t.Errorf("another package has %+v", none)
	}
}

// an outcome with no key is kept, line by line, in a file of its run,
// under the results' .gitignore; a stamp that leaves the folder is
// refused.
func TestAnUnkeyedOutcomeIsKeptInTheRunsFile(t *testing.T) {
	t.Parallel()
	store, repo := open(t)
	for _, line := range []string{"one", "two"} {
		if err := store.AppendUnkeyed("20260101T000000Z", line); err != nil {
			t.Fatal(err)
		}
	}
	text, err := os.ReadFile(filepath.Join(repo, evidence.ResultsFolder,
		"unkeyed", "20260101T000000Z.txt"))
	if err != nil || string(text) != "one\ntwo\n" {
		t.Errorf("the file holds %q: %v", text, err)
	}
	ignore, err := os.ReadFile(filepath.Join(repo, evidence.ResultsFolder,
		".gitignore"))
	if err != nil || !strings.HasPrefix(string(ignore), "*") {
		t.Errorf("the results' .gitignore: %q, %v", ignore, err)
	}
	if err := store.AppendUnkeyed("../x", "no"); err == nil {
		t.Error("a stamp that leaves the folder was taken")
	}
}

func TestConcurrentPromotionsKeepSurvivor(t *testing.T) {
	store, _ := open(t)
	for i := range 100 {
		id := fmt.Sprintf("%04x", i)
		if _, err := store.FileOutcome(outcomeOf(id, "broken")); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		errs := make(chan error, 2)
		for _, state := range []string{"killed", "survived"} {
			go func() { <-start; _, err := store.FileOutcome(outcomeOf(id, state)); errs <- err }()
		}
		close(start)
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		got, ok, err := store.GetOutcome(pkgA, sumOne, id)
		if err != nil || !ok || got.State != "survived" {
			t.Fatalf("round %d: %+v %v", i, got, err)
		}
	}
}
