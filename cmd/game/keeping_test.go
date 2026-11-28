package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/evidence"
	"github.com/janearc/game/internal/keys"
	"github.com/janearc/game/internal/mutants"
)

// a package with outcomes under its key and no settled score shows
// what it has so far in status's mutation column.
func TestStatusSaysWhatARunHasSoFar(t *testing.T) {
	t.Parallel()
	store := openStore(t, t.TempDir())
	key := keys.Key{Package: "ex.com/m/a", Sum: "ab"}
	for mutant, state := range map[string]string{"01": "killed",
		"02": "killed", "03": "survived", "04": "timed out"} {
		err := store.PutOutcome(evidence.Outcome{Package: key.Package,
			Sum: key.Sum, Mutant: mutant, Name: mutant, State: state})
		if err != nil {
			t.Fatal(err)
		}
	}
	said, err := mutationSaid(store, key, current, &bytes.Buffer{})
	if err != nil || said != "3 killed, 1 survived so far" {
		t.Errorf("status said %q, %v", said, err)
	}
}

// the anti-test: a settled score wins over what is so far, and a key
// with no outcome says what it always did.
func TestStatusSaysNoSoFarWithNoOutcomes(t *testing.T) {
	t.Parallel()
	store := openStore(t, t.TempDir())
	key := keys.Key{Package: "ex.com/m/a", Sum: "ab"}
	said, err := mutationSaid(store, key, current, &bytes.Buffer{})
	if err != nil || said != "-" {
		t.Errorf("status said %q, %v", said, err)
	}
	made := evidence.Mutation{Package: key.Package, Sum: key.Sum,
		Score: 50, Low: 50, High: 50, Run: 2, Total: 2, Stopped: "every"}
	if err := store.PutMutation(made); err != nil {
		t.Fatal(err)
	}
	if err := store.PutOutcome(evidence.Outcome{Package: key.Package,
		Sum: key.Sum, Mutant: "01", State: "killed"}); err != nil {
		t.Fatal(err)
	}
	said, err = mutationSaid(store, key, current, &bytes.Buffer{})
	if err != nil || said != "50.0%" {
		t.Errorf("status said %q, %v", said, err)
	}
}

// outcomesLine is the last line a run said that begins outcomes: , which
// is the last of what it says on its output; a child run's error follows
// it on the same stream.
func outcomesLine(said string) string {
	lines := strings.Split(said, "\n")
	for at := len(lines) - 1; at >= 0; at-- {
		if strings.HasPrefix(lines[at], "outcomes: ") {
			return lines[at]
		}
	}
	return ""
}

// filedFor is the outcomes filed for the one package of the tiny tree
// under the key it has now.
func filedFor(t *testing.T, dir string) []evidence.Outcome {
	t.Helper()
	made, err := testKeys(dir, config.Config{}, run, false)
	if err != nil || len(made) != count.One {
		t.Fatalf("keys %v: %v", made, err)
	}
	filed, err := openStore(t, dir).Outcomes(made[count.First].Package,
		made[count.First].Sum)
	if err != nil {
		t.Fatal(err)
	}
	return filed
}

// keptRun runs game mutants over the tree with one worker and these
// words, and says what it said.
func keptRun(t *testing.T, dir string, words ...string) (string, error) {
	t.Helper()
	var said bytes.Buffer
	args := append([]string{"--workers", "1"}, words...)
	err := argsMutate(t, repoAt(dir), args, &said)
	return said.String(), err
}

// a run with no flag files every outcome it finished in the store, and
// its last line says where they are. no --report was given, and none
// is written.
func TestARunWithNoFlagKeepsItsOutcomes(t *testing.T) {
	t.Setenv("GOWORK", "off")
	tiny := tinyTree(t)
	said, err := keptRun(t, tiny)
	if err != nil && !strings.Contains(err.Error(), "survived") {
		t.Fatalf("run: %v", err)
	}
	filed := filedFor(t, tiny)
	if !count.Positive(len(filed)) {
		t.Fatalf("no outcomes were filed:\n%s", said)
	}
	last := lastLine(said)
	where := filepath.Join(tiny, evidence.ResultsFolder)
	if !strings.HasPrefix(last, "outcomes: "+where) ||
		!strings.Contains(last, "filed, 0 reused") {
		t.Errorf("the last line is %q", last)
	}
}

// a second run over the same bytes runs nothing that is filed: every
// killed and survived outcome is reused, and none is filed again.
func TestASecondRunReusesWhatTheFirstFiled(t *testing.T) {
	t.Setenv("GOWORK", "off")
	tiny := tinyTree(t)
	keptRun(t, tiny)
	total := len(filedFor(t, tiny))
	said, _ := keptRun(t, tiny)
	last := lastLine(said)
	if !strings.Contains(last, "reused") || strings.Contains(last,
		"0 reused") {
		t.Errorf("the second run reused nothing: %q", last)
	}
	if again := len(filedFor(t, tiny)); again != total {
		t.Errorf("the second run left %d outcomes, was %d", again, total)
	}
}

// the anti-test: once a test changes the key is another, and nothing
// filed under the old one is reused.
func TestARunAfterATestChangesReusesNothing(t *testing.T) {
	t.Setenv("GOWORK", "off")
	tiny := tinyTree(t)
	keptRun(t, tiny)
	test := filepath.Join(tiny, "tiny_test.go")
	body, err := os.ReadFile(test)
	if err != nil {
		t.Fatal(err)
	}
	changed := append(body, []byte("\n// moved\n")...)
	if err := os.WriteFile(test, changed, 0o644); err != nil {
		t.Fatal(err)
	}
	said, _ := keptRun(t, tiny)
	if last := lastLine(said); !strings.Contains(last, " 0 reused)") {
		t.Errorf("a changed key reused outcomes: %q", last)
	}
}

// --again with no path runs the survivors the store holds, whatever
// the key they were filed under: the tests are what changed since.
func TestABareAgainRunsTheFiledSurvivors(t *testing.T) {
	t.Setenv("GOWORK", "off")
	tiny := tinyTree(t)
	keptRun(t, tiny)
	survivors := 0
	for _, made := range filedFor(t, tiny) {
		if made.State == "survived" {
			survivors++
		}
	}
	said, _ := keptRun(t, tiny, "--again=")
	if !strings.Contains(said, "mutants: ") || lastLine(said) == "" ||
		!strings.HasPrefix(lastLine(said), "outcomes: ") {
		t.Errorf("a bare --again said:\n%s", said)
	}
	if survivors == 0 {
		t.Skip("the tiny tree has no survivor to run again")
	}
	if !strings.Contains(said, "survived") {
		t.Errorf("a bare --again did not run the survivors:\n%s", said)
	}
}

// the anti-test: with nothing filed, --again with no path is an error
// that says what to do, and nothing runs.
func TestABareAgainWithNothingFiledIsRefused(t *testing.T) {
	t.Setenv("GOWORK", "off")
	_, err := keptRun(t, tinyTree(t), "--again=")
	if err == nil || !strings.Contains(err.Error(), "run game mutants first") {
		t.Errorf("a bare --again with nothing filed: %v", err)
	}
}

// a bare --again, last or before another flag, is --again with a value
// that is empty; one with a path is as it was, and the legacy single
// dash is read as it always was.
func TestABareAgainIsToldWithNoPath(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"last":   {"--again"},
		"before": {"--again", "--workers", "1"},
		"dash":   {"-again"},
	}
	for name, words := range cases {
		line := normalizePzmArgs(append([]string{"mutants"}, words...))
		told, err := mutantsAsked(mustCall(t, "mutants", line[count.One:]))
		if err != nil || !told.newest || told.again != "" {
			t.Errorf("%s: %+v, %v", name, told, err)
		}
	}
}

// the anti-test: --again with a path is not bare, and neither is a line
// without it, nor a verb that is not mutants.
func TestAnAgainWithAPathIsNotBare(t *testing.T) {
	t.Parallel()
	line := normalizePzmArgs([]string{"mutants", "--again", "r.txt"})
	told, err := mutantsAsked(mustCall(t, "mutants", line[count.One:]))
	if err != nil || told.newest || told.again != "r.txt" {
		t.Errorf("%+v, %v", told, err)
	}
	none, _ := mutantsAsked(mustCall(t, "mutants", nil))
	if none.newest {
		t.Error("a line with no --again was bare")
	}
	other := normalizePzmArgs([]string{"check", "--again"})
	if other[count.One] != "--again" {
		t.Errorf("another verb's line was changed: %v", other)
	}
}

// installed is a report as the installed build, 3b61b39 of rc-v0.5.4,
// writes one: the running line is replaced when the run settles by a
// first line for a stopped run, then one line a mutant.
const installed = "partial run: 2 of 5 mutants not reached\n" +
	"killed     tiny.go:9 tiny.go held: a + b => a - b\tTestHeld\n" +
	"survived   tiny.go:7 tiny.go unheld: a > b => a >= b\t" +
	"the tests pass\n" +
	"timed out  tiny.go:12 tiny.go slow: n++ => n--\t\n" +
	"stopped    tiny.go:20 tiny.go late: x * y => x / y\t\n"

// --again PATH reads a report the installed build wrote: the survivors,
// by name. its timed out line is not read: that mutant counts killed.
func TestAgainReadsAReportTheInstalledBuildWrote(t *testing.T) {
	t.Parallel()
	again := mutants.ParseAgain(installed)
	want := []string{"tiny.go unheld: a > b => a >= b"}
	if len(again) != len(want) {
		t.Errorf("read %v", again)
	}
	for _, name := range want {
		if !again[name] {
			t.Errorf("%q was not read from the report: %v", name, again)
		}
	}
}

// the report this build writes for a mutant is the line the installed
// build wrote, so a report of either is read the same.
func TestThisBuildWritesTheLineTheInstalledBuildWrote(t *testing.T) {
	t.Parallel()
	mutant := mutants.NewMutant("tiny.go", "unheld", 7, "a > b", "a >= b",
		nil)
	made := mutants.NewOutcome(mutant, "survived", "the tests pass")
	lines := mutants.NewReport([]mutants.Outcome{made}, nil, nil, nil,
		nil).Lines()
	want := "survived   tiny.go:7 tiny.go unheld: a > b => a >= b\t" +
		"the tests pass"
	if len(lines) != count.One || lines[count.First] != want {
		t.Errorf("this build writes %q", lines)
	}
}

// a repository with only a .game reads as before after a run has
// filed outcomes in its .game5: no warning is new, and convert is as
// free as it was.
func TestAGameRepositoryReadsAsBeforeAfterOutcomesAreFiled(t *testing.T) {
	t.Setenv("GOWORK", "off")
	tiny := tinyTree(t)
	if err := os.WriteFile(filepath.Join(tiny, ".game"), []byte("name x\n"),
		0o644); err != nil {
		t.Fatal(err)
	}
	before, err := config.Load(t.TempDir(), t.TempDir(), tiny)
	if err != nil {
		t.Fatal(err)
	}
	keptRun(t, tiny)
	if !count.Positive(len(filedFor(t, tiny))) {
		t.Fatal("nothing was filed")
	}
	after, err := config.Load(t.TempDir(), t.TempDir(), tiny)
	if err != nil || len(after.Warnings()) != len(before.Warnings()) {
		t.Errorf("warnings %v then %v, err %v", before.Warnings(),
			after.Warnings(), err)
	}
	if _, err := config.Convert(tiny); err != nil {
		t.Errorf("convert refused after outcomes were filed: %v", err)
	}
}

// outcomeFiles is the files of the outcomes under a module's .game5.
func outcomeFiles(t *testing.T, module string) []string {
	t.Helper()
	var found []string
	root := filepath.Join(module, evidence.ResultsFolder)
	filepath.WalkDir(root, func(at string, entry fs.DirEntry,
		err error) error {
		if err == nil && strings.HasSuffix(at, ".json") &&
			strings.Contains(at, ".mutants"+string(filepath.Separator)) {
			found = append(found, at)
		}
		return nil
	})
	return found
}

// waitForOutcome waits until the run has filed an outcome.
func (run stoppable) waitForOutcome() string {
	run.t.Helper()
	for range stopLooks {
		if found := outcomeFiles(run.t, run.module); len(found) > 0 {
			return found[0]
		}
		time.Sleep(stopEvery)
	}
	run.t.Fatal("the run never filed an outcome")
	return ""
}

// a run killed outright, with no --report, has kept the outcome it
// finished, in the store, whole.
func TestAKilledRunWithNoReportFlagHasKeptItsOutcomes(t *testing.T) {
	t.Parallel()
	run := startRunAsking(t, t.TempDir(), stopPlace(t), false)
	run.waitForNote(notedRuns)
	filed := run.waitForOutcome()
	pid := run.cmd.Process.Pid
	if pid < lowestGroup {
		t.Fatalf("the run's pid %d leads no group of its own", pid)
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	run.cmd.Wait()
	body, err := os.ReadFile(filed)
	var made evidence.Outcome
	if err != nil || json.Unmarshal(body, &made) != nil ||
		made.State != "killed" {
		t.Errorf("a killed run left %q: %v\n%s", body, err, run.out)
	}
	if _, err := os.Stat(run.report); err == nil {
		t.Error("a report file was written with no --report")
	}
}

// a run stopped by SIGTERM, with no --report, says where its outcomes
// are on its last line.
func TestAStoppedRunWithNoReportFlagSaysWhereItsOutcomesAre(t *testing.T) {
	t.Parallel()
	run := startRunAsking(t, t.TempDir(), stopPlace(t), false)
	run.waitForNote(notedRuns)
	run.waitForOutcome()
	run.stop()
	last := outcomesLine(run.out.String())
	if !strings.HasPrefix(last, "outcomes: ") ||
		!strings.Contains(last, evidence.ResultsFolder) {
		t.Errorf("the last line is %q:\n%s", last, run.out)
	}
}

// the anti-test: with --report, the last line says the report too.
func TestAReportedRunSaysItsReportOnTheLastLine(t *testing.T) {
	t.Parallel()
	run := startRunAsking(t, t.TempDir(), stopPlace(t), true)
	run.waitForNote(notedRuns)
	run.stop()
	if last := outcomesLine(run.out.String()); !strings.HasSuffix(last,
		"; report: "+run.report) {
		t.Errorf("the last line is %q", last)
	}
}
