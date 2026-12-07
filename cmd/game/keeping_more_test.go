package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
)

// after the store will not take an outcome, what follows goes to the
// run's unkeyed file and not nowhere, and the last line says so: the
// first outcome, which failed, is kept there too.
func TestAfterAStoreErrorOutcomesGoToTheUnkeyedFile(t *testing.T) {
	t.Parallel()
	key := keys.Key{Package: "pkg", Sum: "ab"}
	keep, said, dir := testKeeping(t, map[string]keys.Key{"pkg": key}, nil)
	// a file where the package's folder should be: the store cannot
	// make a path through it, and the unkeyed folder is beside it
	results := filepath.Join(dir, evidence.ResultsFolder)
	if err := os.MkdirAll(results, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(results, "pkg"), nil,
		0o644); err != nil {
		t.Fatal(err)
	}
	keep.file(outcomeOfMutant("pkg", "killed"))
	keep.file(outcomeOfMutant("pkg", "survived"))
	keep.unrun("pkg", "it did not build")
	last := keep.last()
	if !strings.Contains(last, "3 outcomes not filed: pkg, the store "+
		"stopped taking outcomes") || !strings.Contains(last, "(0 filed") {
		t.Errorf("the last line is %q", last)
	}
	kept, err := os.ReadFile(filepath.Join(results, "unkeyed",
		"20260101T000000Z.txt"))
	if err != nil || strings.Count(string(kept), "\n") != 3 {
		t.Errorf("the unkeyed file holds %q: %v", kept, err)
	}
	if strings.Count(said.String(), "stopped taking outcomes") != 2 {
		t.Errorf("the store's failure was not said once:\n%s", said.String())
	}
}

// the anti-test: a store that works is not asked to stop, and nothing
// is kept apart.
func TestAStoreThatWorksKeepsNothingApart(t *testing.T) {
	t.Parallel()
	key := keys.Key{Package: "pkg", Sum: "ab"}
	keep, _, dir := testKeeping(t, map[string]keys.Key{"pkg": key}, nil)
	keep.file(outcomeOfMutant("pkg", "killed"))
	keep.unrun("pkg", "it did not build")
	if last := keep.last(); strings.Contains(last, "not filed") {
		t.Errorf("the last line is %q", last)
	}
	if _, err := os.Stat(filepath.Join(dir, evidence.ResultsFolder,
		"unkeyed")); err == nil {
		t.Error("an unkeyed folder was made")
	}
}

// a digest of what lies beside the tree that could not be made, or that
// the workers' copies do not share, treats every package as moved: none
// is filed or reused, and the reason is said.
func TestADigestThatFailedMakesEveryPackageMoved(t *testing.T) {
	t.Parallel()
	key := keys.Key{Package: "pkg", Sum: "ab"}
	keep, said, _ := testKeeping(t, map[string]keys.Key{"pkg": key}, nil)
	mutant := outcomeOfMutant("pkg", "killed").Mutant()
	if _, err := keep.store.FileOutcome(evidence.Outcome{Package: "pkg",
		Sum: "ab", Mutant: keep.sumOf(mutant, key), Name: mutant.Name(),
		State: "killed"}); err != nil {
		t.Fatal(err)
	}
	keep.beside("", errors.New("worker 1's copy is not worker 0's"))
	if _, reusable := keep.know(mutant); reusable {
		t.Error("an outcome was reused with no digest of what lies beside")
	}
	keep.file(outcomeOfMutant("pkg", "survived"))
	if !strings.Contains(keep.last(), "1 outcomes not filed: pkg, what "+
		"lies beside the tree could not be keyed") ||
		!strings.Contains(said.String(), "no outcome is filed or reused") {
		t.Errorf("last %q, said %q", keep.last(), said.String())
	}
}

// the anti-test: a digest with no error, empty when nothing lies
// beside the tree, moves nothing.
func TestADigestThatWasMadeMovesNothing(t *testing.T) {
	t.Parallel()
	key := keys.Key{Package: "pkg", Sum: "ab"}
	keep, said, _ := testKeeping(t, map[string]keys.Key{"pkg": key}, nil)
	keep.beside("", nil)
	keep.file(outcomeOfMutant("pkg", "killed"))
	if said.Len() != 0 || !strings.Contains(keep.last(), "(1 filed") {
		t.Errorf("said %q, last %q", said.String(), keep.last())
	}
}

// a key that could not be made again after the copy says that, and not
// that the files changed.
func TestARekeyThatFailedSaysSo(t *testing.T) {
	t.Parallel()
	was := keys.Key{Package: "pkg", Sum: "ab"}
	keep, said, _ := testKeeping(t, map[string]keys.Key{"pkg": was}, nil)
	keep.rekey = func() (map[string]keys.Key, map[string]string) {
		return map[string]keys.Key{}, map[string]string{".": "go list broke"}
	}
	keep.recheck()
	if !strings.Contains(said.String(), "keying it again after the copy "+
		"failed: go list broke") || strings.Contains(said.String(),
		"changed between") {
		t.Errorf("said %q", said.String())
	}
}

// the survivors --again runs tell two changes of the same text in one
// function apart: a later kill of one does not hide the other's
// survival, and a later kill of the same one does.
func TestALaterKillOfOneOfTwoSameTextMutantsKeepsTheOthersSurvival(
	t *testing.T) {
	t.Parallel()
	key := keys.Key{Package: "pkg", Sum: "cc"}
	keep, _, _ := testKeeping(t, map[string]keys.Key{"pkg": key}, nil)
	old, later := time.Unix(1000, 0).UTC(), time.Unix(2000, 0).UTC()
	name := "p.go F: if i < n { => if i <= n {"
	for _, made := range []evidence.Outcome{
		{Sum: "aa", Mutant: "01", Name: name, Identity: name,
			State: "survived", When: old},
		{Sum: "aa", Mutant: "02", Name: name, Identity: name + " #1",
			State: "survived", When: old},
		{Sum: "bb", Mutant: "03", Name: name, Identity: name + " #1",
			State: "killed", When: later},
	} {
		made.Package = "pkg"
		if _, err := keep.store.FileOutcome(made); err != nil {
			t.Fatal(err)
		}
	}
	got := newestPerMutant(mustAll(t, keep))
	if got[name].State != "survived" || got[name+" #1"].State != "killed" {
		t.Errorf("newest per mutant: %+v", got)
	}
	if again, err := keep.survivors(); err != nil || len(again) != 1 ||
		!again[name] {
		t.Errorf("again is %v, %v", again, err)
	}
}

// mustAll is every outcome of the keeping's package.
func mustAll(t *testing.T, keep *keeping) []evidence.Outcome {
	t.Helper()
	all, err := keep.store.AllOutcomes("pkg")
	if err != nil {
		t.Fatal(err)
	}
	return all
}
