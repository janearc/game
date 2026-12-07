package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/mutants"
)

// slowTree is a module whose one package has a suite of a few seconds,
// longer than a test of its size has any reason to be.
func slowTree(t *testing.T, test string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod":       "module slow\n\ngo 1.26\n",
		"slow.go":      "package slow\n\nfunc One() int { return 1 }\n",
		"slow_test.go": test,
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text),
			0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// slowTest is a test that takes a few seconds and passes.
const slowTest = `package slow

import (
	"testing"
	"time"
)

func TestSlow(t *testing.T) {
	time.Sleep(3 * time.Second)
	if One() != 1 {
		t.Fatal("one")
	}
}
`

// brokenSuiteTest is a test that fails with the package as it is.
const brokenSuiteTest = `package slow

import "testing"

func TestNo(t *testing.T) { t.Fatal("no") }
`

// a package whose own tests fail unchanged fails the run, with the
// failing test named. its report keeps the package and why, the store
// has it, and status says it.
func TestAPackageWhoseTestsFailFailsTheRunAndIsKept(t *testing.T) {
	t.Setenv("GOWORK", "off")
	dir := slowTree(t, brokenSuiteTest)
	report := filepath.Join(t.TempDir(), "r.txt")
	said, err := keptRun(t, dir, "--report", report)
	if err == nil || !strings.Contains(err.Error(), "could not be run") {
		t.Errorf("a run that learned nothing succeeded: %v", err)
	}
	if !strings.Contains(said, "the unchanged tests fail: TestNo") {
		t.Errorf("the failing test was not named:\n%s", said)
	}
	written, readErr := os.ReadFile(report)
	text := string(written)
	if readErr != nil || !strings.HasPrefix(text,
		"broken     .: the unchanged tests fail: TestNo") {
		t.Errorf("the report holds %q: %v", text, readErr)
	}
	made, keyErr := testKeys(dir, config.Config{}, run, false)
	if keyErr != nil || len(made) != count.One {
		t.Fatalf("keys %v: %v", made, keyErr)
	}
	filed, _ := openStore(t, dir).Outcomes(made[count.First].Package,
		made[count.First].Sum)
	if len(filed) != count.One || filed[0].Name != evidence.PackageName ||
		filed[0].State != "broken" {
		t.Errorf("the store holds %+v", filed)
	}
	status, _ := soFarSaid(openStore(t, dir), made[count.First],
		&bytes.Buffer{})
	if !strings.HasPrefix(status, "broken: ") {
		t.Errorf("status says %q", status)
	}
}

// with no --timeout a package with a slow suite runs its mutants, each
// given the time measured for its package, and the header line says it.
func TestASlowSuiteRunsItsMutantsWithNoTimeoutGiven(t *testing.T) {
	t.Setenv("GOWORK", "off")
	dir := slowTree(t, slowTest)
	var said bytes.Buffer
	args := []string{"--workers", "1"}
	argsMutate(t, repoAt(dir), args, &said)
	if !strings.Contains(said.String(), "mutants: ") ||
		strings.Contains(said.String(), "mutants: 0 run") {
		t.Errorf("no mutant ran:\n%s", said.String())
	}
	if !strings.Contains(said.String(), "could not be run") &&
		strings.Contains(said.String(), "broken:") {
		t.Errorf("a slow suite was broken:\n%s", said.String())
	}
}

// the report of a run that could only say a package was broken holds
// that line, and the one of a run that ran nothing and broke nothing
// is not empty.
func TestAReportIsNeverEmpty(t *testing.T) {
	t.Parallel()
	broken := mutants.NewReport(nil, nil, []string{"arid: it failed"},
		nil, nil)
	if got := reportText(broken, false); got !=
		"broken     arid: it failed\n" {
		t.Errorf("the report is %q", got)
	}
	empty := mutants.NewReport(nil, nil, nil, nil, nil)
	if got := reportText(empty, false); got != noMutants+"\n" {
		t.Errorf("the report is %q", got)
	}
}

// a run in which any package could not be run is an error, whatever
// else it found.
func TestAnUnrunPackageIsAnError(t *testing.T) {
	t.Parallel()
	if err := mutantsVerdict(1, 0, map[string]int{}, false); err == nil {
		t.Error("a package that could not be run was no error")
	}
	if err := mutantsVerdict(0, 0, map[string]int{}, false); err != nil {
		t.Errorf("a clean run was an error: %v", err)
	}
}

// a mutant that timed out counts as killed in the tally, which says
// how many by timeout, the line naming it stays, and it is no reason
// to fail the run.
func TestATimedOutMutantIsKilledInTheTally(t *testing.T) {
	t.Parallel()
	mutant := mutants.NewMutant("a.go", "F", 3, "+", "-", nil)
	found := mutants.NewReport([]mutants.Outcome{
		mutants.NewOutcome(mutant, "timed out", ""),
		mutants.NewOutcome(mutant, "killed", "TestF")}, nil, nil, nil,
		nil)
	var said bytes.Buffer
	err := tellMutants(&said, found, false)
	if err != nil {
		t.Errorf("a timeout failed the run: %v", err)
	}
	if !strings.Contains(said.String(),
		"mutants: 2 run; killed 2 (1 by timeout), survived 0") ||
		!strings.Contains(said.String(), "timed out: a.go:3") {
		t.Errorf("the tally:\n%s", said.String())
	}
}

// the anti-test: a survivor is still a reason to fail, beside the
// timeout.
func TestASurvivorStillFailsBesideATimeout(t *testing.T) {
	t.Parallel()
	if err := mutantsVerdict(0, 0, map[string]int{"timed out": 3,
		"survived": 1}, false); err == nil {
		t.Error("a survivor was no error")
	}
	if err := mutantsVerdict(0, 0, map[string]int{"timed out": 3},
		false); err != nil {
		t.Errorf("timeouts alone failed the run: %v", err)
	}
}

// --again with no path runs the survivors and not the timeouts the
// store holds.
func TestABareAgainDoesNotRunTheTimeouts(t *testing.T) {
	t.Parallel()
	store := openStore(t, t.TempDir())
	key := keys.Key{Package: "ex.com/m/a", Sum: "ab"}
	for mutant, state := range map[string]string{"01": "survived",
		"02": "timed out", "03": "killed"} {
		_, err := store.FileOutcome(evidence.Outcome{Package: key.Package,
			Sum: key.Sum, Mutant: mutant, Name: "n" + mutant,
			State: state})
		if err != nil {
			t.Fatal(err)
		}
	}
	keep := &keeping{store: store, errs: &bytes.Buffer{},
		byDir: map[string]keys.Key{"a": key}}
	again, err := keep.survivors()
	if err != nil || len(again) != 1 || !again["n01"] {
		t.Errorf("again is %v, %v", again, err)
	}
}
