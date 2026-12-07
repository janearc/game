package lanes_test

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
	"go.uber.org/mock/gomock"
)

// turning, set in a child's environment to a queue's folder, makes this
// test binary take a turn in that queue: wait for a lane, stand in the
// room while it has it, and leave. room is the folder it stands in.
const (
	turning = "LANES_TEST_TURNING"
	room    = "LANES_TEST_ROOM"
	takes   = "LANES_TEST_TAKES"
)

// the figures of the turn and the opening tests, defined here.
const (
	turns      = 6                     // defined here: runs that want the one lane at once
	inRoom     = 20 * time.Millisecond // defined here: long enough to be found in it
	soon       = 50 * time.Millisecond // defined here: long enough to see a run wait
	thinMemory = 49                    // defined here: just under half the memory free
	halfFree   = 50                    // defined by the lanes: the least free that has room
	fullLoad   = 16.0                  // defined here: a load of one a core
)

// busyMachine is the machine's own clock, locks and files, and a load
// past its cores, so a turn never measures room for another lane.
type busyMachine struct {
	lanes.System
}

// Load is a machine with no room.
func (busyMachine) Load() (float64, int, int, error) {
	return busyLoad, manyCores, mostFree, nil
}

// turn takes one turn in the queue and the room: a turn that finds the
// room taken writes so in it.
func turn(dir, standIn string) {
	time.AfterFunc(holdFor, heldLongEnough)
	queue := lanes.At(dir, busyMachine{lanes.Machine()})
	seat, err := queue.Join(lanes.Of("turn"))
	if err == nil {
		err = seat.Wait(context.Background(), nothingToSay)
	}
	if err != nil {
		os.Exit(count.One)
	}
	pid := strconv.Itoa(os.Getpid())
	mine := filepath.Join(standIn, pid)
	os.WriteFile(mine, nil, fileMode)
	if others, _ := os.ReadDir(standIn); len(others) != count.One {
		crowded := filepath.Join(standIn, "crowded-"+pid)
		os.WriteFile(crowded, nil, fileMode)
	}
	time.Sleep(inRoom)
	os.Remove(mine)
	seat.Leave(false)
	os.Exit(count.Nothing)
}

// nothingToSay is a telling a turn does not need.
func nothingToSay(lanes.Standing) {}

func TestRunsInOtherProcessesNeverShareTheOneLane(t *testing.T) {
	// it starts children, so it runs alone, as
	// TestKilledRunsTicketIsCleared says why
	dir := filepath.Join(t.TempDir(), "mutants")
	standIn := t.TempDir()
	var children []*exec.Cmd
	for range turns {
		child := exec.Command(os.Args[count.First], "-test.run=^$")
		child.Env = append(os.Environ(), turning+"="+dir, room+"="+standIn)
		started(t, child)
		children = append(children, child)
	}
	for _, child := range children {
		if err := child.Wait(); err != nil {
			t.Errorf("a turn ended with %v", err)
		}
	}
	if left, _ := os.ReadDir(standIn); len(left) != count.Nothing {
		t.Fatalf("the room after %d turns holds %v", turns, left)
	}
}

func TestAKilledRunsLaneGoesToTheRunWaitingForIt(t *testing.T) {
	// it starts a child, so it runs alone
	dir := filepath.Join(t.TempDir(), "mutants")
	child := exec.Command(os.Args[count.First], "-test.run=^$")
	child.Env = append(os.Environ(), holding+"="+dir, takes+"=1")
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	started(t, child)
	said := bufio.NewReader(out)
	if line, _ := said.ReadString('\n'); line != "joined\n" {
		t.Fatalf("the holding run said %q", line)
	}
	queue := lanes.At(dir, staged(t))
	ear, ctx := listening(holdingOn)
	waiting := seated(t, queue, "/waiting")
	done := make(chan error, count.One)
	go waitedFor{seat: waiting, ctx: ctx, ear: ear, done: done}.wait()
	within(t, ear.first)
	child.Process.Signal(syscall.SIGKILL)
	if err := within(t, done); err != nil {
		t.Fatalf("the run waiting for a killed run's lane: %v", err)
	}
}

// opened is what a run is told when the machine has room for it: its
// lane is open at once, and why.
func opened(t *testing.T, play *stage) ([]string, lanes.Queue) {
	t.Helper()
	queue, _ := queueOn(t, play)
	running(t, queue, "/first")
	ear, _ := listening(holdingOn)
	second := seated(t, queue, "/second")
	if err := second.Wait(patient(t), ear.tell); err != nil {
		t.Fatal(err)
	}
	heard := ear.all()
	if len(heard) != count.One {
		t.Fatalf("a run opened a lane was told %q", heard)
	}
	return heard[count.First], queue
}

func TestARoomyMachineOpensAnotherLane(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	got, queue := opened(t, play)
	want := []string{"lanes: your mutants lane is open after a wait of " +
		"under a minute", "  another mutants lane opened: for 1m the load " +
		"stayed under the cores, at most 2.0, and at least 80% of memory " +
		"was free"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("a run opened a lane was told %q", got)
	}
	if board := board(t, queue); !strings.Contains(board, "2 running") {
		t.Fatalf("after a lane opened:\n%s", board)
	}
}

// measured is the line a waiting run is told of the machine.
func measured(t *testing.T, play *stage) string {
	t.Helper()
	queue, _ := queueOn(t, play)
	running(t, queue, "/first")
	got := told(t, seated(t, queue, "/second"))
	lines := strings.Split(got, "\n")
	return strings.TrimSpace(lines[count.Next(count.One)])
}

func TestAntiABusyMachineOpensNoLane(t *testing.T) {
	t.Parallel()
	play := staged(t)
	if got := measured(t, play); got != "no other mutants lane: the "+
		"machine is busy, at a load of 20.0 on 16 cores, with 80% of its "+
		"memory free" {
		t.Fatalf("told %q", got)
	}
	if play.looked() != count.One {
		t.Fatalf("looked at a busy machine %d times", play.looked())
	}
}

func TestOneBusyLookIsEnoughToSayNo(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy, roomy, roomy, busy)
	if got := measured(t, play); !strings.HasPrefix(got, "no other") {
		t.Fatalf("told %q", got)
	}
	if play.looked() != count.Next(twice+count.One) {
		t.Fatalf("looked %d times", play.looked())
	}
}

func TestThinMemoryOpensNoLane(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(load{average: lightLoad, cores: manyCores, free: thinMemory})
	if got := measured(t, play); !strings.HasSuffix(got,
		"with 49% of its memory free") {
		t.Fatalf("told %q", got)
	}
}

func TestAntiHalfTheMemoryFreeIsRoom(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(load{average: lightLoad, cores: manyCores, free: halfFree})
	if got, _ := opened(t, play); !strings.Contains(got[count.One],
		"another mutants lane opened") {
		t.Fatalf("told %q", got)
	}
}

func TestALoadOfACoreEachIsBusy(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(load{average: fullLoad, cores: manyCores, free: mostFree})
	if got := measured(t, play); !strings.HasPrefix(got, "no other") {
		t.Fatalf("told %q", got)
	}
}

func TestAMachineThatCannotBeMeasuredOpensNoLane(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(load{err: errWorn})
	if got := measured(t, play); got != "could not measure the machine "+
		"for another lane: input/output error" {
		t.Fatalf("told %q", got)
	}
}

func TestAQueueOpensAtMostThreeLanes(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, _ := queueOn(t, play)
	running(t, queue, "/first")
	for _, dir := range []string{"/second", "/third"} {
		seat := seated(t, queue, dir)
		if err := seat.Wait(patient(t), nothingToSay); err != nil {
			t.Fatal(err)
		}
	}
	looks := play.looked()
	got := told(t, seated(t, queue, "/fourth"))
	if play.looked() != looks || strings.Contains(got, "lane opened") ||
		!strings.Contains(got, "3 runs ahead of you") {
		t.Fatalf("a fourth run, looking %d times, was told\n%s",
			play.looked()-looks, got)
	}
}

// heldLanes holds the lanes after the first as other runs would, until
// the test ends.
func heldLanes(t *testing.T, dir string) {
	t.Helper()
	for at := count.Next(count.One); at <= mostLanes; at++ {
		path := filepath.Join(dir, "lane-"+strconv.Itoa(at))
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, fileMode)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(closer{file}.close)
		fd := int(file.Fd())
		if err := syscall.Flock(fd, lockNow); err != nil {
			t.Fatal(err)
		}
	}
}

// mostLanes is the most lanes a queue opens, as the lanes define it.
const mostLanes = 3 // defined by the lanes: one lane and two more

func TestRoomWithEveryLaneTakenOpensNone(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	running(t, queue, "/first")
	heldLanes(t, dir)
	if got := measuredIn(t, queue); got != "the machine has room, but "+
		"all 3 mutants lanes are taken" {
		t.Fatalf("told %q", got)
	}
}

// measuredIn is the line a second run in the queue is told of the
// machine.
func measuredIn(t *testing.T, queue lanes.Queue) string {
	t.Helper()
	got := told(t, seated(t, queue, "/second"))
	lines := strings.Split(got, "\n")
	return strings.TrimSpace(lines[count.Next(count.One)])
}

func TestARunBehindAnotherDoesNotMeasure(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, _ := queueOn(t, play)
	running(t, queue, "/first")
	seated(t, queue, "/second")
	got := told(t, seated(t, queue, "/third"))
	if play.looked() != count.Nothing || strings.Contains(got, "lane") &&
		strings.Contains(got, "opened") {
		t.Fatalf("a run behind another looked %d times:\n%s",
			play.looked(), got)
	}
}

func TestAMeasureEndsWithTheRun(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	play.stall()
	queue, _ := queueOn(t, play)
	running(t, queue, "/first")
	second := seated(t, queue, "/second")
	ctx, stop := context.WithTimeout(context.Background(), soon)
	defer stop()
	if err := second.Wait(ctx, nothingToSay); !errors.Is(err,
		context.DeadlineExceeded) {
		t.Fatalf("a run stopped while it measured: %v", err)
	}
}

func TestARunBehindAWaitingRunWakesWhenItLeaves(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	first := running(t, queue, "/first")
	second := seated(t, queue, "/second")
	ear, ctx := listening(holdingOn)
	third := seated(t, queue, "/third")
	done := make(chan error, count.One)
	go waitedFor{seat: third, ctx: ctx, ear: ear, done: done}.wait()
	within(t, ear.first)
	second.Leave(false)
	within(t, ear.toldTimes(twice))
	first.Leave(false)
	if err := within(t, done); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ear.all()[count.One], "\n"); !strings.Contains(
		got, "1 run ahead of you") {
		t.Fatalf("once the run ahead left, the run was told\n%s", got)
	}
}

func TestAntiAStoppedWaitLeavesTheLaneForTheNext(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	first := running(t, queue, "/first")
	second := seated(t, queue, "/second")
	ctx, stop := context.WithTimeout(context.Background(), soon)
	defer stop()
	second.Wait(ctx, nothingToSay)
	second.Leave(false)
	first.Leave(false)
	third := seated(t, queue, "/third")
	waited, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	if err := third.Wait(waited, nothingToSay); err != nil {
		t.Fatalf("the lane after a stopped wait: %v", err)
	}
}

func TestATakeThatCannotMakeTheLaneIsTrouble(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	seat := seated(t, queue, "/x")
	lockedOut(t, dir, readOnly)
	if err := seat.Wait(patient(t), refused{t}.tell); !errors.Is(
		err, fs.ErrPermission) {
		t.Fatalf("waited with no lane to make: %v", err)
	}
}

func TestALaneThatCannotBeLockedIsTrouble(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	// its join, then its look at its own ticket, and then its lane
	system.EXPECT().Flock(gomock.Any(), lockNow).DoAndReturn(play.Flock).
		Times(twice)
	system.EXPECT().Flock(gomock.Any(), lockNow).Return(syscall.EBADF)
	rest(system, play)
	queue, _ := queueOn(t, system)
	seat := seated(t, queue, "/x")
	if err := seat.Wait(patient(t), refused{t}.tell); !errors.Is(
		err, syscall.EBADF) {
		t.Fatalf("waited with a lane whose lock failed: %v", err)
	}
}

func TestAMarkThatCannotBeWrittenIsTrouble(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	seat := seated(t, queue, "/x")
	nowhere := filepath.Join(t.TempDir(), "never", "made")
	seat.Leaves(nowhere)
	if err := seat.Leave(false); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("leaving with its folder unmarked: %v", err)
	}
}

func TestAHalfMadeTicketStillHeldIsKept(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	seated(t, queue, "/x")
	path := halfMade(t, play, dir, stale)
	held, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closer{held}.close)
	fd := int(held.Fd())
	if err := syscall.Flock(fd, lockNow); err != nil {
		t.Fatal(err)
	}
	board(t, queue)
	there(t, path)
}

func TestAHalfMadeTicketThatCannotBeOpenedIsTrouble(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	seated(t, queue, "/x")
	path := halfMade(t, play, dir, stale)
	lockedOut(t, path, noAccess)
	if _, err := queue.Look(); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("looked past a half-made ticket it cannot open: %v", err)
	}
}

func TestTheMachineSaysItsLoad(t *testing.T) {
	t.Parallel()
	average, cores, free, err := lanes.Machine().Load()
	if err != nil || cores != runtime.NumCPU() || average < noLoad ||
		average > float64(cores*cores) || free < count.Nothing ||
		free > wholeMemory {
		t.Fatalf("the machine says a load of %v on %d cores, %d%% free: %v",
			average, cores, free, err)
	}
}

// the bounds of a machine's load, defined by the load average and by
// percent.
const (
	noLoad      = 0.0 // defined by the load average: an idle machine
	wholeMemory = 100 // defined by percent: all of it
)

// mostOf writes the most lanes a queue may open into its folder.
func mostOf(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.MkdirAll(dir, writable); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "most"), []byte(text),
		fileMode); err != nil {
		t.Fatal(err)
	}
}

func TestAMostOfOneKeepsTheQueueToOneLane(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	mostOf(t, dir, "1\n")
	running(t, queue, "/first")
	got := told(t, seated(t, queue, "/second"))
	if play.looked() != count.Nothing || strings.Contains(got, "opened") {
		t.Fatalf("a queue of at most one lane looked %d times:\n%s",
			play.looked(), got)
	}
}

func TestAMostOfTwoOpensOneMore(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	mostOf(t, dir, "2")
	running(t, queue, "/first")
	second := seated(t, queue, "/second")
	if err := second.Wait(patient(t), nothingToSay); err != nil {
		t.Fatal(err)
	}
	looks := play.looked()
	got := told(t, seated(t, queue, "/third"))
	if play.looked() != looks || !strings.Contains(got, "2 runs ahead") {
		t.Fatalf("a third run in a queue of two lanes:\n%s", got)
	}
}

func TestAMostThatIsNotACountIsTheQueuesOwn(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"lots", "0", "-2", ""} {
		play := staged(t)
		play.loading(roomy)
		queue, dir := queueOn(t, play)
		mostOf(t, dir, text)
		running(t, queue, "/first")
		for _, tree := range []string{"/second", "/third"} {
			seat := seated(t, queue, tree)
			if err := seat.Wait(patient(t),
				nothingToSay); err != nil {
				t.Fatal(err)
			}
		}
		if got := board(t, queue); !strings.Contains(got, "3 running") {
			t.Errorf("a most of %q opened:\n%s", text, got)
		}
	}
}

func TestAMostAboveTheQueuesOwnIsItsOwn(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	mostOf(t, dir, "10")
	running(t, queue, "/first")
	for _, tree := range []string{"/second", "/third"} {
		seat := seated(t, queue, tree)
		if err := seat.Wait(patient(t), nothingToSay); err != nil {
			t.Fatal(err)
		}
	}
	looks := play.looked()
	got := told(t, seated(t, queue, "/fourth"))
	if play.looked() != looks || !strings.Contains(got,
		"3 runs ahead of you") {
		t.Fatalf("a most of ten opened a fourth lane, or measured:\n%s", got)
	}
}

// with a lane opened past the first, more runs are in lanes than the one
// lane open from the start, and the run behind them starts when the
// first of them ends, not the second.
func TestARunBehindTwoLanesStartsWhenTheFirstEnds(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	mostOf(t, dir, "2")
	first := running(t, queue, "/first")
	second := seated(t, queue, "/second")
	if err := second.Wait(patient(t), nothingToSay); err != nil {
		t.Fatal(err)
	}
	first.Estimated(count.One, span(t, "20m"))
	second.Estimated(count.One, span(t, "10m"))
	got := told(t, seated(t, queue, "/behind"))
	if !strings.Contains(got, "you start in about 10m") {
		t.Fatalf("behind lanes ending in 10m and 20m:\n%s", got)
	}
}

func TestARunThatOpensALaneKeepsNoOther(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	first := running(t, queue, "/first")
	ear, ctx := listening(holdingOn)
	second := seated(t, queue, "/second")
	done := make(chan error, count.One)
	go waitedFor{seat: second, ctx: ctx, ear: ear, done: done}.wait()
	// it waits on the first lane, then measures room at its retelling
	within(t, ear.first)
	play.loading(roomy)
	sendWithin(t, play.retold, play.Now())
	if err := within(t, done); err != nil {
		t.Fatal(err)
	}
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	third := seated(t, queue, "/third")
	waited, stop := context.WithTimeout(context.Background(), patience)
	defer stop()
	if err := third.Wait(waited, nothingToSay); err != nil {
		t.Fatalf("the first lane after the run in the second: %v", err)
	}
	if got := board(t, queue); !strings.Contains(got, "2 running") {
		t.Fatalf("after the third run started:\n%s", got)
	}
}

// shutting is a folder to make read-only later.
type shutting struct {
	dir string
}

// shut makes the folder read-only.
func (later shutting) shut() {
	os.Chmod(later.dir, readOnly)
}

func TestAnotherLaneThatCannotBeMadeIsTrouble(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	running(t, queue, "/first")
	second := seated(t, queue, "/second")
	play.onFirstLook(shutting{dir}.shut)
	t.Cleanup(restorer{dir}.restore)
	if err := second.Wait(patient(t), nothingToSay); !errors.Is(
		err, fs.ErrPermission) {
		t.Fatalf("opened a lane it could not make: %v", err)
	}
}

// leaving is a run's Leave to call later.
type leaving struct {
	seat *lanes.Seat
}

// leave leaves.
func (gone leaving) leave() {
	gone.seat.Leave(false)
}

func TestALaneFreedWhileMeasuringIsTakenFirst(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	first := running(t, queue, "/first")
	play.onFirstLook(leaving{first}.leave)
	ear, _ := listening(holdingOn)
	second := seated(t, queue, "/second")
	if err := second.Wait(patient(t), ear.tell); err != nil {
		t.Fatal(err)
	}
	if heard := ear.all(); len(heard) != count.Nothing {
		t.Fatalf("a run that took the first lane was told %q", heard)
	}
	// it took the lane at its first pause and gave up the other eleven looks
	if play.looked() != count.One || len(play.waitsBetween()) != count.One {
		t.Fatalf("a lane freed at the first look was taken after %d looks "+
			"and %d waits", play.looked(), len(play.waitsBetween()))
	}
	path := filepath.Join(dir, "lane-2")
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, fileMode)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	fd := int(file.Fd())
	if err := syscall.Flock(fd, lockNow); err != nil {
		t.Fatalf("the second lane was opened with the first free: %v", err)
	}
}

func TestAFileBesideATicketIsNotReadAsOne(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	ticketByHand(t, dir, "dir /once\npid 9\n")
	beside := filepath.Join(dir, "00000000000000000001-1")
	if err := os.WriteFile(beside, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	if got := board(t, queue); strings.Count(got, "/once") != count.One {
		t.Fatalf("a ticket with a file of its name beside it:\n%s", got)
	}
}

func TestAHalfMadeTicketAMinuteOldIsStale(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	seated(t, queue, "/x")
	path := halfMade(t, play, dir, time.Minute)
	board(t, queue)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a half-made ticket a minute old is left: %v", err)
	}
}

func TestARunOfANanosecondHasATime(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	finished(t, play, queue, "/quick", time.Nanosecond)
	running(t, queue, "/first")
	seated(t, queue, "/quick")
	if got := board(t, queue); !strings.Contains(got,
		"its last run took under a minute") {
		t.Fatalf("a run of a nanosecond left no time:\n%s", got)
	}
}

func TestATroubleIsKeptPastAWriteThatWorks(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	system.EXPECT().Rewrite(gomock.Any(), gomock.Any()).
		DoAndReturn(play.Rewrite).Times(twice)
	system.EXPECT().Rewrite(gomock.Any(), gomock.Any()).Return(errFull)
	rest(system, play)
	queue, _ := queueOn(t, system)
	seat := running(t, queue, "/x")
	seat.Finished()
	seat.Leaves(t.TempDir())
	if err := seat.Leave(false); !errors.Is(err, errFull) {
		t.Fatalf("a trouble before a mark that was made: %v", err)
	}
}

func TestAWaitOnAQueueItCannotReadIsTroubleWhereALaneIsFree(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	other := seated(t, queue, "/other")
	seat := seated(t, queue, "/x")
	found := tickets(t, dir)
	lockedOut(t, found[count.First], noAccess)
	if err := seat.Wait(patient(t), refused{t}.tell); !errors.Is(
		err, fs.ErrPermission) {
		t.Fatalf("waited past a ticket it could not read: %v", err)
	}
	other.Leave(false)
}

// pathError is the operation a refused file call names.
func pathError(t *testing.T, err error) string {
	t.Helper()
	var refused *fs.PathError
	if !errors.As(err, &refused) {
		t.Fatalf("%v names no file", err)
	}
	return refused.Op
}

func TestTheMachineSaysItCouldNotWrite(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ticket")
	if err := os.WriteFile(path, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	reading, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reading.Close()
	err = lanes.Machine().Rewrite(reading, []byte("x"))
	if op := pathError(t, err); op != "write" {
		t.Fatalf("a rewrite of a file open to read failed at %s", op)
	}
}

func TestATimeWithNoFolderSaysWhichFolder(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	seat := running(t, queue, "/x")
	blocker := filepath.Join(dir, "took")
	if err := os.WriteFile(blocker, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	if op := pathError(t, seat.Leave(true)); op != "mkdir" {
		t.Fatalf("a time with nowhere to go failed at %s", op)
	}
}

func TestAMeasureLooksEveryFiveSecondsForAMinute(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	opened(t, play)
	waits := play.waitsBetween()
	if len(waits) != looksAMinute-count.One {
		t.Fatalf("a minute's measure waited %d times: %v", len(waits), waits)
	}
	for _, span := range waits {
		if span != betweenLooks {
			t.Fatalf("a measure waited %s between looks", span)
		}
	}
}

// the rhythm of a measure, defined by the lanes: twelve looks five
// seconds apart; and the moment a run waits to try the lanes again.
const (
	looksAMinute = 12                     // defined by the lanes: a minute of looks
	betweenLooks = 5 * time.Second        // defined by the lanes: between looks
	aMoment      = 100 * time.Millisecond // defined by the lanes: before a second try
)

// a lane let go is held for an instant by a wait another run gave up on
// it. a run first in line that finds it held then tries again a moment
// on, and takes it, without a minute's measure.
func TestARunFirstInLineTriesTheLanesAgainBeforeItMeasures(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	first := running(t, queue, "/first")
	second := seated(t, queue, "/second")
	if err := second.Wait(patient(t), nothingToSay); err != nil {
		t.Fatal(err)
	}
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	instant, err := os.OpenFile(filepath.Join(dir, "lane-1"), os.O_RDWR,
		fileMode)
	if err != nil {
		t.Fatal(err)
	}
	defer instant.Close()
	fd := int(instant.Fd())
	if err := syscall.Flock(fd, syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	play.onAgain(closing{file: instant}.close)
	looks := play.looked()
	third := seated(t, queue, "/third")
	if err := third.Wait(patient(t), nothingToSay); err != nil {
		t.Fatal(err)
	}
	if play.looked() != looks {
		t.Fatalf("a lane held for an instant was measured for: %d looks",
			play.looked()-looks)
	}
	if got := board(t, queue); !strings.Contains(got, "2 running") {
		t.Fatalf("the third did not take the first lane:\n%s", got)
	}
}

// a run stopped while it waits a moment to try the lanes again takes no
// lane and measures nothing.
func TestARunStoppedBeforeItsSecondTryTakesNoLane(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, _ := queueOn(t, play)
	running(t, queue, "/first")
	play.stallAgain()
	ctx, stop := context.WithCancel(patient(t))
	play.onAgain(stop)
	second := seated(t, queue, "/second")
	err := second.Wait(ctx, nothingToSay)
	if !errors.Is(err, context.Canceled) || play.looked() != count.Nothing {
		t.Fatalf("stopped before a second try: %v, %d looks", err,
			play.looked())
	}
	if got := board(t, queue); !strings.Contains(got, "1 running") {
		t.Fatalf("a stopped run took a lane:\n%s", got)
	}
}

// closing is a file to close when the stage is next asked to wait a
// moment.
type closing struct{ file *os.File }

// close lets go of the file and the lock on it.
func (done closing) close() { done.file.Close() }

func TestAStoppedWaitThatComesToALaneGivesItBack(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	first := running(t, queue, "/first")
	second := seated(t, queue, "/second")
	ctx, stop := context.WithTimeout(context.Background(), soon)
	defer stop()
	second.Wait(ctx, nothingToSay)
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	// the stopped wait comes to the lane, and must give it back
	within(t, play.grabbed)
	third := seated(t, queue, "/third")
	if err := third.Wait(patient(t), nothingToSay); err != nil {
		t.Fatalf("the lane a stopped wait came to: %v", err)
	}
}

func TestARunThatTakesTheFirstLaneDoesNotMeasure(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, _ := queueOn(t, play)
	first := running(t, queue, "/first")
	for _, tree := range []string{"/second", "/third"} {
		seat := seated(t, queue, tree)
		if err := seat.Wait(patient(t), nothingToSay); err != nil {
			t.Fatal(err)
		}
	}
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	looks := play.looked()
	fourth := seated(t, queue, "/fourth")
	if err := fourth.Wait(patient(t), refused{t}.tell); err != nil {
		t.Fatal(err)
	}
	if play.looked() != looks {
		t.Fatalf("a run that took the first lane looked %d more times",
			play.looked()-looks)
	}
}

// lockedNow is whether the file's lock is held by anyone, as a try to
// take it finds.
func lockedNow(t *testing.T, path string) bool {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	fd := int(file.Fd())
	err = syscall.Flock(fd, lockNow)
	if err == nil {
		syscall.Flock(fd, syscall.LOCK_UN)
	}
	return errors.Is(err, syscall.EWOULDBLOCK)
}

func TestALaneWaitedForIsHeld(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	first := running(t, queue, "/first")
	ear, ctx := listening(holdingOn)
	second := seated(t, queue, "/second")
	done := make(chan error, count.One)
	go waitedFor{seat: second, ctx: ctx, ear: ear, done: done}.wait()
	within(t, ear.first)
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	if err := within(t, done); err != nil {
		t.Fatal(err)
	}
	if !lockedNow(t, filepath.Join(dir, "lane-1")) {
		t.Fatal("a run that waited for the first lane does not hold it")
	}
}

func TestAStoppedWaitGivesBackALaneItCameTo(t *testing.T) {
	// no collection runs while it watches: a file left open is closed
	// when it is collected, which would hide one that was not given back
	collecting := debug.SetGCPercent(count.Last(count.Nothing))
	defer debug.SetGCPercent(collecting)
	play := staged(t)
	queue, dir := queueOn(t, play)
	first := running(t, queue, "/first")
	second := seated(t, queue, "/second")
	ctx, stop := context.WithTimeout(context.Background(), soon)
	defer stop()
	second.Wait(ctx, nothingToSay)
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	within(t, play.grabbed)
	lane := filepath.Join(dir, "lane-1")
	deadline := time.Now().Add(patience)
	for lockedNow(t, lane) {
		if time.Now().After(deadline) {
			t.Fatal("a stopped wait kept the lane it came to")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestARunWhoseFrontsTicketIsRemovedWaitsOnTheLane(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	first := running(t, queue, "/first")
	front := heldTicket(t, dir)
	ear, ctx := listening(holdingOn)
	behind := seated(t, queue, "/behind")
	done := make(chan error, count.One)
	go waitedFor{seat: behind, ctx: ctx, ear: ear, done: done}.wait()
	within(t, ear.first)
	// the ticket ahead is taken away by hand while its run lives on
	if err := os.Remove(front.Name()); err != nil {
		t.Fatal(err)
	}
	sendWithin(t, play.retold, play.Now())
	within(t, ear.toldTimes(twice))
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	if err := within(t, done); err != nil {
		t.Fatalf("a run whose front's ticket went: %v", err)
	}
}

// heldTicket writes a ticket into the folder for a run that waits, and
// holds its lock as that run would, until the run dies by its file
// closing.
func heldTicket(t *testing.T, dir string) *os.File {
	t.Helper()
	path := filepath.Join(dir, "00000000000000000001-1.ticket")
	if err := os.WriteFile(path, []byte("dir /dying\npid 1\n"),
		fileMode); err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closer{held}.close)
	fd := int(held.Fd())
	if err := syscall.Flock(fd, lockNow); err != nil {
		t.Fatal(err)
	}
	return held
}

func TestARunWhoseFrontDiesLetsGoOfItsTicket(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	first := running(t, queue, "/first")
	dying := heldTicket(t, dir)
	ear, ctx := listening(holdingOn)
	behind := seated(t, queue, "/behind")
	done := make(chan error, count.One)
	go waitedFor{seat: behind, ctx: ctx, ear: ear, done: done}.wait()
	within(t, ear.first)
	dying.Close()
	within(t, ear.toldTimes(twice))
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	if err := within(t, done); err != nil {
		t.Fatalf("a run behind one that died: %v", err)
	}
}
