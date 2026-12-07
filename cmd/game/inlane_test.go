package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// inLanePatience is how long a test gives a run in a lane to end, or a
// run waiting for one to say so, before it fails. defined here: far past
// a lane's own few milliseconds.
const inLanePatience = 20 * time.Second

// gameIn is this binary as game, in dir, under that HOME, with the words,
// as the shell would start it. Its output goes to the buffers given.
func gameIn(t *testing.T, dir, home string, out, errs *bytes.Buffer,
	words ...string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), inLanePatience)
	t.Cleanup(stop)
	child := exec.CommandContext(ctx, self, words...)
	child.Dir = dir
	child.Env = append(os.Environ(), asMain+"=1", "GAME_HOME="+home,
		"HOME="+home, laneMark+"=")
	child.Stdout, child.Stderr = out, errs
	return child
}

// endedWith is the exit code of a child that has ended.
func endedWith(t *testing.T, err error) int {
	t.Helper()
	var exited *exec.ExitError
	if errors.As(err, &exited) {
		return exited.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return exitOK
}

// laneRan is a game lane or game test run to its end: what it said, and
// its exit code.
func laneRan(t *testing.T, dir string, words ...string) gameRan {
	t.Helper()
	var out, errs bytes.Buffer
	child := gameIn(t, dir, t.TempDir(), &out, &errs, words...)
	code := endedWith(t, child.Run())
	return gameRan{out: out.String(), errs: errs.String(), code: code}
}

// a command run in a lane says what it says, and game exits as it does.
func TestLaneRunsTheCommandAndExitsAsItDoes(t *testing.T) {
	t.Parallel()
	got := laneRan(t, t.TempDir(), "lane", "gpu", "--", "sh", "-c",
		"printf 'in the lane'; exit 3")
	if got.code != exitThree || got.out != "in the lane" {
		t.Fatalf("exit %d, said %q (%q)", got.code, got.out, got.errs)
	}
	ok := laneRan(t, t.TempDir(), "lane", "tests", "--", "true")
	if ok.code != exitOK {
		t.Fatalf("a command that succeeds: exit %d (%q)", ok.code,
			ok.errs)
	}
}

// exitThree is a command's own exit code, defined here: neither game's
// success nor its failure, so only the command's can give it.
const exitThree = 3

// a queue that is not one, or no command, is refused and runs nothing.
func TestLaneRefusesNoQueueOrNoCommand(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	made := filepath.Join(dir, "made")
	none := laneRan(t, dir, "lane", "nowhere", "--", "touch", made)
	empty := laneRan(t, dir, "lane", "gpu")
	_, err := os.Stat(made)
	if none.code != exitFailed || !strings.Contains(none.errs,
		`"nowhere" is no queue; the queues are mutants, tests, render, training, gpu`) ||
		empty.code != exitFailed || !strings.Contains(empty.errs,
		"lane wants a queue and a command") || err == nil {
		t.Fatalf("refusals: %q %q, made: %v", none.errs, empty.errs, err)
	}
}

// a command that cannot start is the error, and game says which.
func TestLaneSaysACommandThatCannotStart(t *testing.T) {
	t.Parallel()
	got := laneRan(t, t.TempDir(), "lane", "tests", "--",
		"no-such-command-here")
	if got.code != exitFailed || !strings.Contains(got.errs,
		"starting no-such-command-here") {
		t.Fatalf("exit %d, said %q", got.code, got.errs)
	}
}

// waitForLine waits until the file holds the text, failing the test if
// it does not come in inLanePatience.
func waitForLine(t *testing.T, path, text string) {
	t.Helper()
	deadline := time.Now().Add(inLanePatience)
	for time.Now().Before(deadline) {
		said, _ := os.ReadFile(path)
		if strings.Contains(string(said), text) {
			return
		}
		time.Sleep(laneWait)
	}
	said, _ := os.ReadFile(path)
	t.Fatalf("%s never held %q:\n%s", path, text, said)
}

// a command whose queue's lane is taken waits, is told so, and runs when
// the lane is let go; the board names it while it runs.
func TestLaneWaitsForItsLaneAndIsNamedOnTheBoard(t *testing.T) {
	home := freshHome(t)
	held := holdLane(t, gpuLane)
	dir := t.TempDir()
	said := filepath.Join(dir, "said")
	errs, err := os.Create(said)
	if err != nil {
		t.Fatal(err)
	}
	defer errs.Close()
	var out bytes.Buffer
	done := filepath.Join(dir, "done")
	child := gameIn(t, dir, home, &out, nil, "lane", "gpu", "--", "sh",
		"-c", "while [ ! -f done ]; do sleep 0.05; done")
	child.Stderr = errs
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	waitForLine(t, said, "lanes: the gpu lane is taken; 1 run ahead of you")
	if err := held.Leave(true); err != nil {
		t.Fatal(err)
	}
	waitForBoard(t, "running: sh -c while")
	if err := os.WriteFile(done, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	if code := endedWith(t, child.Wait()); code != exitOK {
		t.Fatalf("the command in its lane ended %d", code)
	}
}

// waitForBoard waits until game lanes shows the text.
func waitForBoard(t *testing.T, text string) {
	t.Helper()
	deadline := time.Now().Add(inLanePatience)
	for time.Now().Before(deadline) {
		if got, _ := board(t); strings.Contains(got, text) {
			return
		}
		time.Sleep(laneWait)
	}
	got, _ := board(t)
	t.Fatalf("game lanes never showed %q:\n%s", text, got)
}

// a game started inside a lane its parent holds runs in that lane, and
// does not queue behind its own parent.
func TestAGameInsideALaneRunsInIt(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	got := laneRan(t, t.TempDir(), "lane", "tests", "--", self, "lane",
		"tests", "--", "sh", "-c", "printf inner")
	if got.code != exitOK || got.out != "inner" {
		t.Fatalf("a lane inside its own: exit %d, said %q (%q)",
			got.code, got.out, got.errs)
	}
}

// waitedFor runs the verb in dir under the test's HOME while the tests
// lane is held, and says whether it was told it waits before the lane
// was let go. It runs to its end either way.
func waitedFor(t *testing.T, dir, verb string) bool {
	t.Helper()
	return waitedIn(t, testsLane, dir, verb)
}

// waitedForGPU is waitedFor, with the gpu lane held and game given the
// words.
func waitedForGPU(t *testing.T, dir string, words ...string) bool {
	t.Helper()
	return waitedIn(t, gpuLane, dir, words...)
}

// waitedIn runs game with the words in dir under the test's HOME while a
// lane of that kind is held, and says whether it was told it waits for
// it before the lane was let go. It runs to its end either way.
func waitedIn(t *testing.T, kind, dir string, words ...string) bool {
	t.Helper()
	home := os.Getenv("HOME")
	held := holdLane(t, kind)
	said := filepath.Join(t.TempDir(), "said")
	errs, err := os.Create(said)
	if err != nil {
		t.Fatal(err)
	}
	defer errs.Close()
	var out bytes.Buffer
	child := gameIn(t, dir, home, &out, nil, words...)
	child.Stderr = errs
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, count.One)
	go waitOn(child, ended)
	waited := toldBeforeEnd(t, said, "the "+kind+" lane is taken", ended)
	if err := held.Leave(true); err != nil {
		t.Fatal(err)
	}
	if waited {
		<-ended
	}
	return waited
}

// waitOn waits for the child and says on ended that it has.
func waitOn(child *exec.Cmd, ended chan<- error) {
	ended <- child.Wait()
}

// toldBeforeEnd is whether the file comes to say the text before the
// child ends. A child that neither says so nor ends in inLanePatience
// fails the test.
func toldBeforeEnd(t *testing.T, path, text string,
	ended <-chan error) bool {
	t.Helper()
	deadline := time.After(inLanePatience)
	for !says(path, text) {
		select {
		case <-ended:
			return says(path, text)
		case <-deadline:
			t.Fatalf("%s neither waited nor ended", path)
		case <-time.After(laneWait):
		}
	}
	return true
}

// says is whether the file holds the text.
func says(path, text string) bool {
	said, _ := os.ReadFile(path)
	return strings.Contains(string(said), text)
}

// in a Go module, lint and sweep each hold the tests lane, and so wait
// for one taken.
func TestLintAndSweepWaitForTheTestsLaneInAModule(t *testing.T) {
	freshHome(t)
	for _, verb := range []string{"lint", "sweep"} {
		if !waitedFor(t, moduleTested(t, true), verb) {
			t.Errorf("%s in a module did not wait for the lane", verb)
		}
	}
}

// the anti-test: outside a Go module lint takes no lane, and runs while
// the lane is held.
func TestAntiLintOutsideAModuleTakesNoLane(t *testing.T) {
	freshHome(t)
	if waitedFor(t, t.TempDir(), "lint") {
		t.Error("lint outside a module waited for the tests lane")
	}
}

// a queue that cannot be joined is the error, and the command, or the
// verb, does not run without its lane.
func TestNoLaneMeansNoRun(t *testing.T) {
	home := freshHome(t)
	blocked(t, lanesUnder(t, home))
	dir := moduleTested(t, true)
	made := filepath.Join(dir, "made")
	var out, errs bytes.Buffer
	child := gameIn(t, dir, home, &out, &errs, "lane", "tests", "--",
		"touch", made)
	code := endedWith(t, child.Run())
	_, err := os.Stat(made)
	if code != exitFailed || err == nil || !strings.Contains(errs.String(),
		"joining the tests queue") {
		t.Fatalf("game lane with no queue: exit %d, made %v, said %q",
			code, err, errs.String())
	}
	var lintOut, lintErrs bytes.Buffer
	lint := gameIn(t, dir, home, &lintOut, &lintErrs, "lint")
	if code := endedWith(t, lint.Run()); code != exitFailed ||
		!strings.Contains(lintErrs.String(), "joining the tests queue") {
		t.Fatalf("lint with no queue: exit %d, said %q", code,
			lintErrs.String())
	}
}

// the same, in this process: the lane that cannot be taken is the error
// before anything runs.
func TestNoLaneIsTheErrorBeforeAnythingRuns(t *testing.T) {
	home := freshHome(t)
	blocked(t, lanesUnder(t, home))
	dir := moduleTested(t, true)
	made := filepath.Join(dir, "made")
	err := inLanes(dir, builtIn, []string{testsLane}, lanes.Of(dir),
		[]string{"touch", made})
	if _, statErr := os.Stat(made); err == nil || statErr == nil {
		t.Fatalf("a command with no lane: %v, made %v", err, statErr)
	}
	verb := inTestsLane(neverRun{t: t}.run)
	if err := verb(repoAt(dir), gamed(t, "name x"), pzm.Call{}); err == nil ||
		!strings.Contains(err.Error(), "joining the tests queue") {
		t.Fatalf("a verb with no lane: %v", err)
	}
}

// neverRun is a verb that fails the test if it runs.
type neverRun struct{ t *testing.T }

// run fails the test.
func (never neverRun) run(repo.Repo, config.Config, pzm.Call) error {
	never.t.Error("a verb with no lane ran")
	return nil
}

// a module of one package and one test, which passes or fails as asked.
func moduleTested(t *testing.T, passes bool) string {
	t.Helper()
	dir := t.TempDir()
	body := "package bare\n\nimport \"testing\"\n\nfunc TestIt(t *testing.T) {\n"
	if !passes {
		body += "\tt.Fatal(\"it fails\")\n"
	}
	write(t, filepath.Join(dir, "go.mod"), "module example.com/bare\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "bare_test.go"), body+"}\n")
	return dir
}

// game test is go test with go test's arguments, in the tests lane: it
// says what go test says, and exits as go test does.
func TestTestIsGoTestInTheTestsLane(t *testing.T) {
	t.Parallel()
	passing := laneRan(t, moduleTested(t, true), "test", "--", "-count=1",
		"-run", "TestIt", ".")
	failing := laneRan(t, moduleTested(t, false), "test", "--",
		"-count=1", ".")
	if passing.code != exitOK || !strings.HasPrefix(passing.out, "ok") ||
		failing.code == exitOK || !strings.Contains(failing.out,
		"it fails") {
		t.Fatalf("passing: %d %q %q; failing: %d %q", passing.code,
			passing.out, passing.errs, failing.code, failing.out)
	}
}
