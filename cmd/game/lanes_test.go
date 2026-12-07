package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/contain"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
)

// the waits and modes of the lane tests, defined here.
const (
	laneWait     = 100 * time.Millisecond // defined here: long enough to see a run wait
	laneFolder0  = 0o755                  // defined by stat.h's bits: owner writes, all read
	writeOnly    = 0o300                  // defined by stat.h's bits: the owner writes and enters
	readAndEnter = 0o500                  // defined by stat.h's bits: the owner reads and enters
	fileMode     = 0o644                  // defined by stat.h's bits: owner writes, all read
	estimated    = 3                      // defined here: a run of three mutants
	callRoom     = 64                     // defined here: more calls than a check makes
)

// errFound is what a run found wrong, which a run that ran to its end
// would not have.
var errFound = errors.New("a test failed")

// timesKept is the times a queue under the test's HOME has kept of runs
// that ran to their end.
func timesKept(t *testing.T, home, kind string) []string {
	t.Helper()
	queues := lanesUnder(t, home)
	kept, err := filepath.Glob(filepath.Join(queues, kind, "took", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return kept
}

func TestARunThatFoundNothingWrongLeavesItsTime(t *testing.T) {
	home := freshHome(t)
	var errs bytes.Buffer
	held, err := takeLane(context.Background(), testsLane, lanes.Of("/x"),
		&errs)
	if err != nil {
		t.Fatal(err)
	}
	held.after(nil)
	if kept := timesKept(t, home, testsLane); len(kept) != count.One {
		t.Fatalf("a run that found nothing wrong kept %v", kept)
	}
}

func TestAntiARunThatFoundSomethingLeavesNoTime(t *testing.T) {
	home := freshHome(t)
	var errs bytes.Buffer
	held, err := takeLane(context.Background(), testsLane, lanes.Of("/x"),
		&errs)
	if err != nil {
		t.Fatal(err)
	}
	held.after(errFound)
	if kept := timesKept(t, home, testsLane); len(kept) != count.Nothing {
		t.Fatalf("a run that found something kept %v", kept)
	}
	if got, _ := board(t); !strings.Contains(got, "tests: 1 lane, 0 running") {
		t.Fatalf("a run that found something kept its lane:\n%s", got)
	}
}

// freshHome gives the test a HOME of its own, and so queues of its own,
// and no lane marked as held for it: a lane a test takes is marked in
// the process's environment, and the mark goes with the test.
func freshHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(laneMark, "")
	startedWith(t, "")
	return home
}

// startedWith has this game run as if it was started under that mark,
// until the test ends.
func startedWith(t *testing.T, marked string) {
	t.Helper()
	was := startedUnder
	startedUnder = marked
	t.Cleanup(restarted{mark: was}.restore)
}

// restarted is the mark a test found, to put back.
type restarted struct{ mark string }

// restore puts the mark back.
func (was restarted) restore() { startedUnder = was.mark }

// lanesUnder is the folder of every queue under the test's HOME.
func lanesUnder(t *testing.T, home string) string {
	t.Helper()
	return filepath.Join(home, "Library", "Caches", "game", "lanes")
}

// blocked puts a file where a folder of the queues should be.
func blocked(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), laneFolder0); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, fileMode); err != nil {
		t.Fatal(err)
	}
}

// leaver lets go of a lane when a test ends.
type leaver struct {
	seat *lanes.Seat
}

// leave lets go of the lane.
func (hold leaver) leave() {
	hold.seat.Leave(false)
}

// holdLane takes the lane of that kind under the test's HOME, as another
// run would, and holds it until the test ends or the seat leaves.
func holdLane(t *testing.T, kind string) *lanes.Seat {
	t.Helper()
	dir, err := laneFolder(kind)
	if err != nil {
		t.Fatal(err)
	}
	// one lane, so a run behind this one waits whatever the machine's load
	if err := os.MkdirAll(dir, laneFolder0); err != nil {
		t.Fatal(err)
	}
	most := filepath.Join(dir, "most")
	if err := os.WriteFile(most, []byte("1"), fileMode); err != nil {
		t.Fatal(err)
	}
	queue := lanes.At(dir, lanes.Machine())
	seat, err := queue.Join(lanes.Of("/held"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(leaver{seat: seat}.leave)
	if err := seat.Wait(context.Background(), refuseTelling{t}.tell); err != nil {
		t.Fatal(err)
	}
	return seat
}

// refuseTelling fails a test that is told where it stands, with nothing
// ahead of it.
type refuseTelling struct {
	t *testing.T
}

// tell fails the test.
func (refuse refuseTelling) tell(standing lanes.Standing) {
	refuse.t.Errorf("told %q with nothing ahead", standing.Lines())
}

// board is game lanes' output under the test's HOME.
func board(t *testing.T) (string, error) {
	t.Helper()
	var out bytes.Buffer
	here := repoAt(t.TempDir())
	err := laneBoard(here, gamed(t, "name x"), &out)
	return out.String(), err
}

// shortly is a context that ends after laneWait.
func shortly(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), laneWait)
	t.Cleanup(cancel)
	return ctx
}

func TestLaneBoardShowsEveryQueue(t *testing.T) {
	freshHome(t)
	got, err := board(t)
	// the gpu queue keeps to one lane; the others may open three
	want := "mutants: 1 lane, 0 running, 0 waiting, at most 3\n" +
		"tests: 1 lane, 0 running, 0 waiting, at most 3\n" +
		"render: 1 lane, 0 running, 0 waiting, at most 3\n" +
		"training: 1 lane, 0 running, 0 waiting, at most 1\n" +
		"gpu: 1 lane, 0 running, 0 waiting, at most 1\n"
	if err != nil || got != want {
		t.Fatalf("game lanes with nothing running: %v\n%s", err, got)
	}
}

// leastIn writes a least file into the queue of that kind under the
// test's HOME.
func leastIn(t *testing.T, kind, text string) {
	t.Helper()
	dir, err := laneFolder(kind)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, laneFolder0); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "least"), []byte(text),
		fileMode); err != nil {
		t.Fatal(err)
	}
}

func TestLaneBoardShowsALeast(t *testing.T) {
	freshHome(t)
	leastIn(t, testsLane, "2\n")
	got, err := board(t)
	if err != nil || !strings.Contains(got, "tests: 2 lanes, 0 running, "+
		"0 waiting, at least 2, at most 3\n") {
		t.Fatalf("game lanes with a least of two: %v\n%s", err, got)
	}
}

func TestAntiLaneBoardHoldsALeastToTheGpuQueuesOneLane(t *testing.T) {
	freshHome(t)
	leastIn(t, gpuLane, "2")
	got, err := board(t)
	if err != nil || !strings.Contains(got, "gpu: 1 lane, 0 running, "+
		"0 waiting, at most 1\n  the gpu queue's least of 2 is above its "+
		"most of 1, so it keeps 1 lane open\n") {
		t.Fatalf("game lanes with a least above the gpu's most: %v\n%s", err,
			got)
	}
}

func TestAntiLaneBoardShowsARunInItsLane(t *testing.T) {
	freshHome(t)
	holdLane(t, testsLane)
	got, err := board(t)
	if err != nil || !strings.Contains(got,
		"tests: 1 lane, 1 running, 0 waiting, at most 1\n"+
			"  running: /held, pid ") {
		t.Fatalf("game lanes with a test run: %v\n%s", err, got)
	}
}

func TestLaneBoardClearsWhatADeadRunLeft(t *testing.T) {
	home := freshHome(t)
	left := filepath.Join(t.TempDir(), contain.Lead+"dead")
	if err := os.MkdirAll(filepath.Join(left, "worker0"),
		laneFolder0); err != nil {
		t.Fatal(err)
	}
	// the mark a run leaves in its own folder, naming its ticket
	mark := filepath.Join(left, ".lanes-ticket")
	if err := os.WriteFile(mark, []byte("00000000000000000001-7"),
		fileMode); err != nil {
		t.Fatal(err)
	}
	queues := lanesUnder(t, home)
	dead := filepath.Join(queues, mutantsLane, "00000000000000000001-7.ticket")
	if err := os.MkdirAll(filepath.Dir(dead), laneFolder0); err != nil {
		t.Fatal(err)
	}
	text := []byte("dir /x\npid 7\nleaves " + left + "\n")
	if err := os.WriteFile(dead, text, fileMode); err != nil {
		t.Fatal(err)
	}
	got, err := board(t)
	if err != nil || !strings.Contains(got, "cleared "+left) {
		t.Fatalf("game lanes after a run died: %v\n%s", err, got)
	}
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a dead run's folder is left: %v", err)
	}
}

func TestLaneBoardRefusesWithNoHome(t *testing.T) {
	t.Setenv("HOME", "")
	if _, err := board(t); err == nil ||
		!strings.Contains(err.Error(), "set HOME") {
		t.Fatalf("game lanes with no HOME: %v", err)
	}
}

func TestLaneBoardReportsAQueueItCannotRead(t *testing.T) {
	home := freshHome(t)
	queues := lanesUnder(t, home)
	blocked(t, filepath.Join(queues, mutantsLane))
	if _, err := board(t); err == nil ||
		!strings.Contains(err.Error(), "reading the mutants queue") {
		t.Fatalf("game lanes with the mutants queue a file: %v", err)
	}
}

func TestTakeLaneWaitsAndSaysWhy(t *testing.T) {
	freshHome(t)
	holdLane(t, testsLane)
	var errs bytes.Buffer
	_, err := takeLane(shortly(t), testsLane, lanes.Of("/x"), &errs)
	if err == nil || err.Error() != "stopped while waiting for a tests lane" ||
		!strings.Contains(errs.String(),
			"lanes: the tests lane is taken; 1 run ahead of you\n") {
		t.Fatalf("a run stopped while it waited: %v\n%s", err,
			errs.String())
	}
	if got, _ := board(t); !strings.Contains(got, "0 waiting") {
		t.Fatalf("a run stopped while it waited is still in line:\n%s", got)
	}
}

func TestAntiTakeLaneWithTheLaneFreeSaysNothing(t *testing.T) {
	freshHome(t)
	var errs bytes.Buffer
	held, err := takeLane(context.Background(), testsLane,
		lanes.Of("/x"), &errs)
	if err != nil || errs.Len() != count.Nothing {
		t.Fatalf("a run with the lane free: %v\n%s", err, errs.String())
	}
	held.after(nil)
	if errs.Len() != count.Nothing {
		t.Fatalf("a run leaving its lane said %q", errs.String())
	}
}

func TestTakeLaneRefusesAQueueItCannotJoin(t *testing.T) {
	home := freshHome(t)
	queues := lanesUnder(t, home)
	blocked(t, filepath.Join(queues, testsLane))
	var errs bytes.Buffer
	_, err := takeLane(context.Background(), testsLane, lanes.Of("/x"),
		&errs)
	if err == nil || !strings.HasPrefix(err.Error(),
		"joining the tests queue: ") {
		t.Fatalf("joined a queue that is a file: %v", err)
	}
}

func TestTakeLaneReportsAQueueItCannotRead(t *testing.T) {
	home := freshHome(t)
	dir := filepath.Join(lanesUnder(t, home), testsLane)
	if err := os.MkdirAll(dir, laneFolder0); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, writeOnly); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(folderRestorer{dir}.restore)
	var errs bytes.Buffer
	_, err := takeLane(context.Background(), testsLane, lanes.Of("/x"),
		&errs)
	if err == nil || !strings.HasPrefix(err.Error(),
		"waiting for a tests lane: ") {
		t.Fatalf("waited in a queue it cannot read: %v", err)
	}
}

// folderRestorer gives a folder its mode back when a test ends, so the
// test's own folder can be removed.
type folderRestorer struct {
	dir string
}

// restore gives the folder back its mode.
func (folder folderRestorer) restore() {
	os.Chmod(folder.dir, laneFolder0)
}

func TestTakeLaneRefusesWithNoHome(t *testing.T) {
	t.Setenv("HOME", "")
	var errs bytes.Buffer
	_, err := takeLane(context.Background(), mutantsLane, lanes.Of(""),
		&errs)
	if err == nil || !strings.HasPrefix(err.Error(),
		"where the mutants queue is: ") {
		t.Fatalf("took a lane with no HOME: %v", err)
	}
}

func TestLeaveSaysTroubleAndGoesOn(t *testing.T) {
	home := freshHome(t)
	var errs bytes.Buffer
	held, err := takeLane(context.Background(), testsLane,
		lanes.Of("/x"), &errs)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(lanesUnder(t, home), testsLane)
	if err := os.Chmod(dir, readAndEnter); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(folderRestorer{dir}.restore)
	held.after(errFound)
	if !strings.HasPrefix(errs.String(), "lanes: ") {
		t.Fatalf("leaving a lane it could not clear said %q",
			errs.String())
	}
}

// keptLines keeps the lines a run records.
type keptLines struct {
	lines []string
}

// keep keeps one line.
func (kept *keptLines) keep(line string) {
	kept.lines = append(kept.lines, line)
}

func TestCountingRecordsAndTellsTheQueue(t *testing.T) {
	freshHome(t)
	var errs bytes.Buffer
	held, err := takeLane(context.Background(), mutantsLane,
		lanes.Mutating("/x", twoWorkers, false), &errs)
	if err != nil {
		t.Fatal(err)
	}
	defer held.after(errFound)
	held.seat.Estimated(estimated, time.Hour)
	kept := &keptLines{}
	held.counting(kept.keep)("killed x.go:1")
	got, _ := board(t)
	if len(kept.lines) != count.One || kept.lines[count.First] !=
		"killed x.go:1" || !strings.Contains(got, "1 of 3 mutants") {
		t.Fatalf("recorded %q; the board says\n%s", kept.lines, got)
	}
}

// signalling is a runner that says each call it is given and answers
// nothing.
type signalling struct {
	calls chan string
}

// run says the call.
func (runs signalling) run(dir, name string, args ...string) (string, error) {
	runs.calls <- name
	return "", nil
}

// checked is a check's verdict, once it has one.
type checked struct {
	verdict chan error
}

// check runs check on the tree and keeps its verdict.
func (done checked) check(dir string, runs signalling, cfg config.Config) {
	var out bytes.Buffer
	done.verdict <- check(repoAt(dir), cfg, runs.run, &out)
}

func TestCheckWaitsForTheTestsLane(t *testing.T) {
	home := freshHome(t)
	seat := holdLane(t, testsLane)
	runs := signalling{calls: make(chan string, callRoom)}
	done := checked{verdict: make(chan error, count.One)}
	go done.check(gateTree(t), runs, gamed(t, "name x"))
	select {
	case name := <-runs.calls:
		t.Fatalf("check ran %s with the tests lane taken", name)
	case <-time.After(laneWait):
	}
	seat.Leave(false)
	if err := <-done.verdict; err != nil {
		t.Fatalf("check once the lane was free: %v", err)
	}
	if len(runs.calls) == count.Nothing {
		t.Fatal("check ran nothing once the lane was free")
	}
	if kept := timesKept(t, home, testsLane); len(kept) != count.One {
		t.Fatalf("a check that passed kept %v", kept)
	}
}

// failing is a runner whose every call fails.
func failing(dir, name string, args ...string) (string, error) {
	return "", errFound
}

func TestAntiAFailingCheckLeavesItsLaneAndNoTime(t *testing.T) {
	home := freshHome(t)
	var out bytes.Buffer
	here := repoAt(gateTree(t))
	if err := check(here, gamed(t, "name x"), failing, &out); err == nil {
		t.Fatal("a check whose every call failed passed")
	}
	if kept := timesKept(t, home, testsLane); len(kept) != count.Nothing {
		t.Fatalf("a check that failed kept %v", kept)
	}
	if got, _ := board(t); !strings.Contains(got, "tests: 1 lane, 0 running") {
		t.Fatalf("a check that failed kept its lane:\n%s", got)
	}
}

func TestAntiCheckWithNoGoModTakesNoLane(t *testing.T) {
	freshHome(t)
	holdLane(t, testsLane)
	runs := signalling{calls: make(chan string, callRoom)}
	done := checked{verdict: make(chan error, count.One)}
	go done.check(t.TempDir(), runs, gamed(t, "name x"))
	select {
	case err := <-done.verdict:
		if err != nil {
			t.Fatalf("check of a tree with no go.mod: %v", err)
		}
	case <-time.After(time.Minute):
		t.Fatal("check of a tree with no go.mod waited for a lane")
	}
}

func TestCheckRefusesWithNoHome(t *testing.T) {
	t.Setenv("HOME", "")
	var out bytes.Buffer
	runs := signalling{calls: make(chan string, callRoom)}
	here := repoAt(gateTree(t))
	err := check(here, gamed(t, "name x"), runs.run, &out)
	if err == nil || !strings.HasPrefix(err.Error(),
		"where the tests queue is: ") || len(runs.calls) != count.Nothing {
		t.Fatalf("check with no HOME: %v", err)
	}
}

func TestMutateLetsGoOfItsLane(t *testing.T) {
	freshHome(t)
	call := mustCall(t, "mutants", []string{"--only", "^nowhere\\.go:"})
	told, err := mutantsAsked(call)
	if err != nil {
		t.Fatal(err)
	}
	here := repoAt(gateTree(t))
	mutate(here, config.Config{}, told, call)
	if got, _ := board(t); !strings.Contains(got,
		"mutants: 1 lane, 0 running, 0 waiting") {
		t.Fatalf("a mutation run kept its lane:\n%s", got)
	}
}

func TestMutateSaysInItsReportThatItDidNotRun(t *testing.T) {
	home := freshHome(t)
	queues := lanesUnder(t, home)
	blocked(t, filepath.Join(queues, mutantsLane))
	path := filepath.Join(t.TempDir(), "report.txt")
	call := mustCall(t, "mutants", []string{"--report", path})
	told, err := mutantsAsked(call)
	if err != nil {
		t.Fatal(err)
	}
	here := repoAt(gateTree(t))
	err = mutate(here, config.Config{}, told, call)
	written, _ := os.ReadFile(path)
	if err == nil || !strings.HasPrefix(string(written),
		"not run: joining the mutants queue: ") {
		t.Fatalf("a run with no lane: %v; its report: %q", err, written)
	}
}

func TestAntiUnrunWithNoFileWritesNothing(t *testing.T) {
	t.Parallel()
	(&reportFile{}).unrun(errors.New("no lane"))
	closed, err := os.CreateTemp(t.TempDir(), "report")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	(&reportFile{file: closed}).unrun(errors.New("no lane"))
	if written, _ := os.ReadFile(closed.Name()); len(written) !=
		count.Nothing {
		t.Fatalf("a closed report was written: %q", written)
	}
}
