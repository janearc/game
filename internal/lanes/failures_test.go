package lanes_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
	"go.uber.org/mock/gomock"
)

// errFull and errWorn are writes a disk refuses: the first refused, and
// one refused after it.
var (
	errFull = errors.New("no space left on device")
	errWorn = errors.New("input/output error")
)

// mocked is a System for the test to expect calls of, and the stage it
// gives every other call to.
func mocked(t *testing.T) (*MockSystem, *stage) {
	t.Helper()
	return NewMockSystem(gomock.NewController(t)), staged(t)
}

// rest gives the stage's own answer to every call the test did not
// expect before it. gomock answers a call with the first expectation it
// matches, so what the test expects first is answered first.
func rest(system *MockSystem, play *stage) {
	system.EXPECT().Now().DoAndReturn(play.Now).AnyTimes()
	system.EXPECT().After(gomock.Any()).DoAndReturn(play.After).AnyTimes()
	system.EXPECT().Flock(gomock.Any(), gomock.Any()).
		DoAndReturn(play.Flock).AnyTimes()
	system.EXPECT().Rewrite(gomock.Any(), gomock.Any()).
		DoAndReturn(play.Rewrite).AnyTimes()
	system.EXPECT().Load().DoAndReturn(play.Load).AnyTimes()
}

// remover is a lock that removes a file first, as another run would
// between one look and the next.
type remover struct {
	path string
}

// flock removes the file and takes the lock.
func (gone remover) flock(fd int, how int) error {
	os.Remove(gone.path)
	return syscall.Flock(fd, how)
}

// flockLater is flock, with the path read when it is called and not when
// the lock is given: a test learns the path after it sets the lock up.
func (gone *remover) flockLater(fd int, how int) error {
	return remover{path: gone.path}.flock(fd, how)
}

// flockLater is flock, with the path read when it is called.
func (change *changer) flockLater(fd int, how int) error {
	return changer{path: change.path, mode: change.mode}.flock(fd, how)
}

// changer is a lock or a write that gives a path a mode first, as
// another hand would between one step and the next.
type changer struct {
	path string
	mode fs.FileMode
}

// flock changes the mode and takes the lock.
func (change changer) flock(fd int, how int) error {
	os.Chmod(change.path, change.mode)
	return syscall.Flock(fd, how)
}

// rewrite changes the mode and writes the file.
func (change changer) rewrite(file *os.File, text []byte) error {
	os.Chmod(change.path, change.mode)
	return lanes.Machine().Rewrite(file, text)
}

// emptyFolder fails the test if the folder holds anything.
func emptyFolder(t *testing.T, dir string) {
	t.Helper()
	left, err := os.ReadDir(dir)
	if err != nil || len(left) != count.Nothing {
		t.Fatalf("the folder holds %v, %v", left, err)
	}
}

func TestJoinRefusesWhenTheLockIsRefused(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	system.EXPECT().Flock(gomock.Any(), lockNow).Return(syscall.EBADF)
	rest(system, play)
	queue, dir := queueOn(t, system)
	if _, err := queue.Join(lanes.Of("/x")); !errors.Is(err,
		syscall.EBADF) {
		t.Fatalf("joined with its lock refused: %v", err)
	}
	emptyFolder(t, dir)
}

func TestAntiJoinHoldsItsLock(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	seated(t, queue, "/x")
	file, err := os.Open(tickets(t, dir)[count.First])
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	fd := int(file.Fd())
	if err := syscall.Flock(fd, lockNow); !errors.Is(err,
		syscall.EWOULDBLOCK) {
		t.Fatalf("a joined run's ticket could be locked: %v", err)
	}
}

func TestLockOutlastsInterruptions(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	system.EXPECT().Flock(gomock.Any(), lockNow).Return(syscall.EINTR).
		Times(twice)
	rest(system, play)
	queue, dir := queueOn(t, system)
	seated(t, queue, "/x")
	if got := tickets(t, dir); len(got) != count.One {
		t.Fatalf("a join interrupted twice left %v", got)
	}
}

func TestAntiLockGivesOtherErrorsAfterAnInterruption(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	system.EXPECT().Flock(gomock.Any(), lockNow).Return(syscall.EINTR)
	system.EXPECT().Flock(gomock.Any(), lockNow).Return(syscall.EBADF)
	rest(system, play)
	queue, _ := queueOn(t, system)
	if _, err := queue.Join(lanes.Of("/x")); !errors.Is(err,
		syscall.EBADF) {
		t.Fatalf("a lock refused after an interruption gave %v", err)
	}
}

func TestJoinRefusesATicketItCannotWrite(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	system.EXPECT().Rewrite(gomock.Any(), gomock.Any()).Return(errFull)
	rest(system, play)
	queue, dir := queueOn(t, system)
	if _, err := queue.Join(lanes.Of("/x")); !errors.Is(err, errFull) {
		t.Fatalf("joined with its ticket unwritten: %v", err)
	}
	emptyFolder(t, dir)
}

func TestJoinRefusesATicketItCannotName(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	queue, dir := queueOn(t, system)
	shut := changer{path: dir, mode: readOnly}
	system.EXPECT().Rewrite(gomock.Any(), gomock.Any()).
		DoAndReturn(shut.rewrite)
	rest(system, play)
	t.Cleanup(restorer{dir}.restore)
	if _, err := queue.Join(lanes.Of("/x")); !errors.Is(err,
		fs.ErrPermission) {
		t.Fatalf("joined with no name for its ticket: %v", err)
	}
}

func TestTroubleWritingTheTicketIsReportedOnLeaving(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	system.EXPECT().Rewrite(gomock.Any(), gomock.Any()).
		DoAndReturn(play.Rewrite).Times(twice)
	system.EXPECT().Rewrite(gomock.Any(), gomock.Any()).Return(errFull)
	system.EXPECT().Rewrite(gomock.Any(), gomock.Any()).Return(errWorn)
	rest(system, play)
	queue, _ := queueOn(t, system)
	seat := running(t, queue, "/x")
	seat.Finished()
	seat.Finished()
	if err := seat.Leave(false); !errors.Is(err, errFull) ||
		errors.Is(err, errWorn) {
		t.Fatalf("leaving after two writes refused: %v", err)
	}
}

func TestAntiNoTroubleLeavesQuietly(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	seat := running(t, queue, "/x")
	seat.Finished()
	if err := seat.Leave(false); err != nil {
		t.Fatalf("leaving after every write was made: %v", err)
	}
}

func TestWaitReportsATicketItCannotWriteAsItStarts(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	system.EXPECT().Rewrite(gomock.Any(), gomock.Any()).
		DoAndReturn(play.Rewrite)
	system.EXPECT().Rewrite(gomock.Any(), gomock.Any()).Return(errFull)
	rest(system, play)
	queue, dir := queueOn(t, system)
	seat := seated(t, queue, "/x")
	if err := seat.Wait(patient(t), refused{t}.tell); !errors.Is(
		err, errFull) {
		t.Fatalf("started with its ticket unwritten: %v", err)
	}
	// the lane it had is free again, though its ticket is in line until
	// it leaves
	lane, err := os.OpenFile(filepath.Join(dir, "lane-1"), os.O_RDWR, fileMode)
	if err != nil {
		t.Fatal(err)
	}
	defer lane.Close()
	fd := int(lane.Fd())
	if err := syscall.Flock(fd, lockNow); err != nil {
		t.Fatalf("the lane after a run that could not start: %v", err)
	}
}

// quiet is a telling that hears nothing it must act on.
func quiet(lanes.Standing) {}

func TestWaitReportsAWakingThatFails(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	system.EXPECT().Flock(gomock.Any(), syscall.LOCK_EX).
		Return(syscall.EBADF)
	rest(system, play)
	queue, dir := queueOn(t, play)
	running(t, queue, "/ahead")
	waiting := lanes.At(dir, system)
	seat := seated(t, waiting, "/x")
	if err := seat.Wait(patient(t), quiet); !errors.Is(err,
		syscall.EBADF) {
		t.Fatalf("a failed waking gave %v", err)
	}
}

func TestLookReportsALockThatFails(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	system.EXPECT().Flock(gomock.Any(), lockNow).Return(syscall.EBADF)
	rest(system, play)
	queue, dir := queueOn(t, play)
	seated(t, queue, "/a")
	if _, err := lanes.At(dir, system).Look(); !errors.Is(err,
		syscall.EBADF) {
		t.Fatalf("looked past a lock that failed: %v", err)
	}
}

func TestLookPassesOverATicketGoneBeforeItIsRead(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	queue, dir := queueOn(t, play)
	seated(t, queue, "/first")
	seated(t, queue, "/second")
	found := tickets(t, dir)
	later := remover{path: found[count.Last(len(found))]}
	system.EXPECT().Flock(gomock.Any(), lockNow).DoAndReturn(later.flock)
	rest(system, play)
	looked := lanes.At(dir, system)
	if got := board(t, looked); !strings.Contains(got, "/first") ||
		strings.Contains(got, "/second") {
		t.Fatalf("a ticket gone before it was read:\n%s", got)
	}
}

func TestAntiLookReadsEveryTicketThere(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	seated(t, queue, "/first")
	seated(t, queue, "/second")
	if got := board(t, queue); !strings.Contains(got, "/first") ||
		!strings.Contains(got, "/second") {
		t.Fatalf("two tickets read as\n%s", got)
	}
}

func TestLookPassesOverAHalfMadeTicketGoneBeforeItIsSeen(t *testing.T) {
	t.Parallel()
	system, play := mocked(t)
	queue, dir := queueOn(t, play)
	seated(t, queue, "/first")
	path := halfMade(t, play, dir, stale)
	system.EXPECT().Flock(gomock.Any(), lockNow).
		DoAndReturn(remover{path: path}.flock)
	rest(system, play)
	if _, err := lanes.At(dir, system).Look(); err != nil {
		t.Fatalf("a half-made ticket gone before it was seen: %v", err)
	}
}

// behindTwo is a queue with a run in its lane and one waiting, and a
// System for a third run to join it with: the third's join and its look
// at the run in the lane are the stage's, and its look at the run waiting
// is the lock given. It gives the run in the lane and the waiting run's
// ticket.
func behindTwo(t *testing.T, lock func(int, int) error) (*MockSystem,
	*lanes.Seat, string, string) {
	t.Helper()
	system, play := mocked(t)
	queue, dir := queueOn(t, play)
	first := running(t, queue, "/first")
	play.pass(time.Second)
	seated(t, queue, "/second")
	found := tickets(t, dir)
	second := found[count.Last(len(found))]
	// the third's join, then its look at the first, then at the second
	system.EXPECT().Flock(gomock.Any(), lockNow).DoAndReturn(play.Flock).
		Times(twice)
	system.EXPECT().Flock(gomock.Any(), lockNow).DoAndReturn(lock)
	rest(system, play)
	return system, first, dir, second
}

func TestAWaitingRunWhoseFrontIsGoneLooksAgain(t *testing.T) {
	t.Parallel()
	gone := &remover{}
	system, first, dir, second := behindTwo(t, gone.flockLater)
	gone.path = second
	ear, ctx := listening(holdingOn)
	third := seated(t, lanes.At(dir, system), "/third")
	done := make(chan error, count.One)
	go waitedFor{seat: third, ctx: ctx, ear: ear, done: done}.wait()
	within(t, ear.toldTimes(twice))
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	if err := within(t, done); err != nil {
		t.Fatalf("a run whose front was gone: %v", err)
	}
	told := strings.Join(ear.all()[count.One], "\n")
	if !strings.HasPrefix(told, "lanes: the mutants lane is taken; "+
		"1 run ahead of you") {
		t.Fatalf("once its front was gone the run was told\n%s", told)
	}
}

func TestAwaitReportsAFrontItCannotOpen(t *testing.T) {
	t.Parallel()
	shut := &changer{mode: noAccess}
	system, _, dir, second := behindTwo(t, shut.flockLater)
	shut.path = second
	t.Cleanup(restorer{second}.restore)
	seat := seated(t, lanes.At(dir, system), "/x")
	if err := seat.Wait(patient(t), quiet); !errors.Is(err,
		fs.ErrPermission) {
		t.Fatalf("waited on a front it cannot open: %v", err)
	}
}
