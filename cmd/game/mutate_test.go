package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/mutants"
)

// with no flags, a run has the machine's workers and no timeout of its
// own: each package's mutants get the time measured for it.
func TestMutantsDefaultsAreTheDocumentedOnes(t *testing.T) {
	t.Parallel()
	told, err := mutantsAsked(mustCall(t, "mutants", nil))
	if err != nil || told.workers != defaultWorkers() ||
		told.timeout != noTime ||
		told.bench || told.only != "" || told.again != "" ||
		told.report != "" {
		t.Errorf("%+v %v", told, err)
	}
}

// the word that is not a flag is refused and named. nothing is run: a
// run would say something.
func TestMutantsRefusesAWordThatIsNoFlag(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"stray"}, {"--workers", "3", "stray"}} {
		said, err := mutated(t, args...)
		if err == nil || !strings.Contains(err.Error(), `"stray"`) ||
			said != "" {
			t.Errorf("%v: %v, said %q", args, err, said)
		}
	}
}

// the flag alone is no stray word.
func TestMutantsTakesAFlagAlone(t *testing.T) {
	t.Parallel()
	some := int(held(t, "some-workers"))
	call := mustCall(t, "mutants", []string{"--workers", strconv.Itoa(some)})
	told, err := mutantsAsked(call)
	if err != nil || told.workers != some {
		t.Errorf("one flag alone: %+v %v", told, err)
	}
}

// options that make no sense are refused before anything runs: nothing
// is said.
func TestMutantsRefusesNonsenseBeforeItRuns(t *testing.T) {
	t.Parallel()
	for want, args := range map[string][]string{
		"--workers": {"--workers", "0"},
		"--report":  {"--bench", "--report", "r.txt"},
	} {
		said, err := mutated(t, args...)
		if err == nil || !strings.Contains(err.Error(), want) ||
			said != "" {
			t.Errorf("%v: %v, said %q", args, err, said)
		}
	}
}

// the shortest timeout there is is a nanosecond. it is a timeout.
func TestATimeoutOfANanosecondIsOne(t *testing.T) {
	t.Parallel()
	if _, err := mutantOptions("", "", count.One, time.Nanosecond); err != nil {
		t.Error(err)
	}
}

// a timeout the unchanged suite cannot meet is refused before any
// mutant runs, which shows the verb gave the run the timeout it was
// told; with none given the run measures one and is not refused.
func TestMutantsGivesTheTimeoutItWasTold(t *testing.T) {
	t.Parallel()
	_, err := mutated(t, "--timeout", "1ns")
	if err == nil || !strings.Contains(err.Error(), "--timeout is 0.0s") ||
		!strings.Contains(err.Error(), "use --timeout") {
		t.Errorf("a timeout nothing meets: %v", err)
	}
	said, err := mutated(t)
	if err != nil && strings.Contains(err.Error(), "--timeout") {
		t.Errorf("a run with no timeout was refused one: %v\n%s", err,
			said)
	}
}

// the run that fails is the error. nothing it returned is read, so
// nothing is tallied.
func TestMutantsGivesARunsFailure(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	gone := repoAt(filepath.Join(t.TempDir(), "gone"))
	err := argsMutate(t, gone, nil, &out)
	if err == nil || out.String() != "" {
		t.Errorf("a run over a tree that is not there: %v, said %q",
			err, out.String())
	}
}

// the report holds every mutant's line, and a report that cannot be
// written is the error.
func TestMutantsWritesTheReportWhereAsked(t *testing.T) {
	t.Parallel()
	report := filepath.Join(t.TempDir(), "r.txt")
	said, err := mutated(t, "--report", report)
	if err == nil || !strings.Contains(err.Error(), "survived") {
		t.Fatalf("a run over a tree with a survivor: %v", err)
	}
	checkCensusOutput(t, said)
	written, readErr := os.ReadFile(report)
	text := string(written)
	if readErr != nil || strings.Contains(text, "partial") ||
		strings.Contains(text, runningLine) ||
		!strings.Contains(text, "survived   tiny.go:") ||
		!strings.Contains(text, "killed     tiny.go:") {
		t.Errorf("wrote %q (%v), said:\n%s", written, readErr, said)
	}
	if strings.Contains(said, "sample:") || strings.Contains(text, "sample:") {
		t.Errorf("a census said or wrote a sample: %s\n%s", said, text)
	}
	info, statErr := os.Stat(report)
	if statErr != nil {
		t.Fatal(statErr)
	}
	perm := info.Mode().Perm()
	owner, run, others := os.FileMode(0o600), os.FileMode(0o111),
		os.FileMode(0o022)
	if perm&owner != owner || perm&run != count.Nothing ||
		perm&others != count.Nothing {
		t.Errorf("the report is mode %v", perm)
	}
	nowhere := filepath.Join(t.TempDir(), "no", "r.txt")
	said, err = mutated(t, "--report", nowhere)
	if err == nil || !strings.Contains(err.Error(), "--report") ||
		strings.Contains(said, "mutants: ") {
		t.Errorf("a report that could not be written was not refused "+
			"before the run: %v\n%s", err, said)
	}
}

// TestTheReportHoldsEachFinishedMutantAsItComes: a mutant's line is in the
// report file the moment it finishes, killed or not, before the run
// settles, so a run killed outright has still left it. --again reads the
// survivor back, and nothing is said on out.
func TestTheReportHoldsEachFinishedMutantAsItComes(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "r.txt")
	written, err := openReport(path)
	if err != nil {
		t.Fatal(err)
	}
	defer written.close()
	var out strings.Builder
	record := written.recordOn(&out)
	survived := "survived   tiny.go:7 unheld\tthe tests pass"
	killed := "killed     tiny.go:9 held\tTestHeld"
	record(survived)
	record(killed)
	text, err := os.ReadFile(path)
	want := runningLine + "\n" + survived + "\n" + killed + "\n"
	if err != nil || string(text) != want {
		t.Errorf("the report holds %q: %v", text, err)
	}
	if out.Len() != count.Nothing {
		t.Errorf("recording said %q", out.String())
	}
	again := mutants.ParseAgain(string(text))
	if !again["unheld"] || len(again) != len([]string{"unheld"}) {
		t.Errorf("--again reads %v from the report", again)
	}
}

// TestAReportThatStopsBeingWrittenIsSaidOnce is the anti-test: when the
// file can no longer be written, the run says so once on out, and goes
// on.
func TestAReportThatStopsBeingWrittenIsSaidOnce(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "r.txt")
	written, err := openReport(path)
	if err != nil {
		t.Fatal(err)
	}
	written.file.Close()
	var out strings.Builder
	record := written.recordOn(&out)
	record("survived   tiny.go:7 first\twhy")
	record("survived   tiny.go:8 second\twhy")
	said := out.String()
	if strings.Count(said, "stopped being written") != len([]string{said}) {
		t.Errorf("said:\n%s", said)
	}
}

// TestNoReportAskedForWritesNoFile is the anti-test: with no --report,
// recording writes nothing and says nothing.
func TestNoReportAskedForWritesNoFile(t *testing.T) {
	t.Parallel()
	written, err := openReport("")
	if err != nil || written.file != nil {
		t.Fatalf("no report asked for opened %v: %v", written.file, err)
	}
	defer written.close()
	var out strings.Builder
	written.recordOn(&out)("survived   tiny.go:7 alone\twhy")
	if out.Len() != count.Nothing {
		t.Errorf("said %q", out.String())
	}
}

// benchSuites is three suites whose costs alone differ: a cheap one, a
// middling one and a dear one.
func benchSuites(t *testing.T) []mutants.Suite {
	t.Helper()
	return []mutants.Suite{
		suiteOf("cheap", secondsHeld(t, "cheap-seconds"),
			countHeld(t, "cheap-mutants")),
		suiteOf("dear", secondsHeld(t, "bench-slow-seconds"),
			countHeld(t, "bench-slow-mutants")),
		suiteOf("middling", secondsHeld(t, "middling-seconds"),
			countHeld(t, "middling-mutants")),
	}
}

// the bench lists the suites dearest first. each has what its mutants cost
// alone. the stopped bench says so. the last line gives the run at the
// workers asked and at four times as many. the report estimates both.
func TestBenchSaysEachSuitesCostDearestFirst(t *testing.T) {
	t.Parallel()
	suites := benchSuites(t)
	workers := int(held(t, "some-workers"))
	found := benchOf(suites, nil, nil)
	asked, later := found.Estimate(workers), found.Estimate(fourTimes*workers)
	var out bytes.Buffer
	if err := tellBench(&out, found, workers, false); err != nil {
		t.Fatal(err)
	}
	said := out.String()
	dear := strings.Index(said, "dear ")
	middling := strings.Index(said, "middling ")
	cheap := strings.Index(said, "cheap ")
	if dear < count.Nothing || !(dear < middling && middling < cheap) {
		t.Errorf("not dearest first:\n%s", said)
	}
	for _, suite := range suites {
		want := "at most " + mutants.About(suite.Alone()) + " alone"
		if !strings.Contains(said, want) {
			t.Errorf("want %q in:\n%s", want, said)
		}
	}
	tail := fmt.Sprintf("bench: at most about %s at %d workers; %s at %d\n",
		mutants.About(asked), workers, mutants.About(later),
		fourTimes*workers)
	if !strings.Contains(said, tail) {
		t.Errorf("want %q in:\n%s", tail, said)
	}
	if strings.Contains(said, "stopped") {
		t.Errorf("a whole bench said it was stopped:\n%s", said)
	}
	out.Reset()
	_ = tellBench(&out, found, workers, true)
	if !strings.Contains(out.String(),
		"bench: stopped before every suite ran; partial\n") {
		t.Errorf("a stopped bench:\n%s", out.String())
	}
}

// suiteOf is a suite that took this long and has this many mutants.
func suiteOf(dir string, took time.Duration, many int) mutants.Suite {
	return mutants.NewSuite(dir, took, many)
}
