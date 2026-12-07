package lanes_test

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
	"pgregory.net/rapid"
)

// holding, set in a child's environment to a queue's folder, makes this
// test binary join that queue, say so, and wait to be killed. It is how
// a test has a run die outright with its ticket in the queue.
const holding = "LANES_TEST_HOLDING"

// the times, counts and modes of the queue tests.
const (
	stageStart  = "2026-11-06T21:00:00Z" // defined here: the stage clock's first time
	holdFor     = 5 * time.Second        // defined here: as long as a test waits for anything
	ranFor      = 9 * time.Minute        // defined here: a run's length
	waitFor     = 3 * time.Minute        // defined here: a wait's length
	stale       = time.Hour              // defined here: well past a ticket's making
	quietly     = 200 * time.Millisecond // defined here: long enough to see no retelling
	fiveMinutes = 5 * time.Minute        // defined by the docs: how often a waiting run is told again
	workers     = 2                      // defined here: a run's workers
	readOnly    = 0o500                  // defined by stat.h's bits: the owner reads and enters
	noAccess    = 0o000                  // defined by stat.h's bits: nobody reads or writes
	writable    = 0o755                  // defined by stat.h's bits: owner writes, all read
	fileMode    = 0o644                  // defined by stat.h's bits: owner writes, all read
	twice       = 2                      // defined here: interruptions before a lock is had
	lockNow     = syscall.LOCK_EX | syscall.LOCK_NB
)

// TestMain runs this binary as a run that holds a ticket when asked to.
func TestMain(suite *testing.M) {
	if dir := os.Getenv(holding); dir != "" {
		hold(dir)
	}
	if dir := os.Getenv(turning); dir != "" {
		turn(dir, os.Getenv(room))
	}
	os.Exit(suite.Run())
}

// hold joins the queue in the folder, says it has, and waits.
//
// It ends itself once holdFor has passed, whatever it is doing, so a
// child whose parent died, or whose code a mutant broke, does not run on.
func hold(dir string) {
	time.AfterFunc(holdFor, heldLongEnough)
	queue := lanes.At(dir, lanes.Machine())
	seat, err := queue.Join(lanes.Of("held"))
	if err != nil {
		os.Exit(count.One)
	}
	if folder := os.Getenv(leavesFolder); folder != "" {
		seat.Leaves(folder)
	}
	if os.Getenv(takes) != "" {
		seat.Wait(context.Background(), nothingToSay)
	}
	os.Stdout.WriteString("joined\n")
	time.Sleep(holdFor)
	heldLongEnough()
}

// heldLongEnough ends a holding child.
func heldLongEnough() {
	os.Exit(count.Nothing)
}

// started starts a holding child and kills it when the test ends, however
// the test ends.
func started(t *testing.T, child *exec.Cmd) {
	t.Helper()
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(childEnder{child}.end)
}

// childEnder kills a child when a test ends.
type childEnder struct {
	child *exec.Cmd
}

// end kills the child and waits for it.
func (ender childEnder) end() {
	ender.child.Process.Kill()
	ender.child.Wait()
}

// stage is the machine as the tests run it: the machine's own locks and
// writes, a clock the test moves, a retelling the test sends, and the
// loads the test has it answer, busy unless it is told otherwise.
type stage struct {
	mu      sync.Mutex
	at      time.Time
	retold  chan time.Time
	asked   time.Duration
	loads   []load
	looks   int
	stalled bool
	// firstLook is what the stage does the first time it is asked its
	// load, if anything.
	firstLook func()
	// between is the waits asked for between looks, and grabbed is told
	// each time a lock waited for is had.
	between []time.Duration
	grabbed chan struct{}
	// again is what the stage does the next time a run waits a moment to
	// try the lanes again, if anything, and stalledAgain is whether that
	// moment never ends.
	again        func()
	stalledAgain bool
	// polled is the time the test sends for a run first in line to look
	// at the lanes after the first, and rechecks how often one asked to.
	// lookThen is what the stage does at a look at its load, by the
	// number of the look.
	polled   chan time.Time
	rechecks int
	lookThen map[int]func()
}

// staged is a stage at its first time, with no retelling sent.
func staged(t *testing.T) *stage {
	t.Helper()
	at, err := time.Parse(time.RFC3339, stageStart)
	if err != nil {
		t.Fatal(err)
	}
	return &stage{at: at, retold: make(chan time.Time),
		polled: make(chan time.Time), lookThen: map[int]func(){},
		loads: []load{busy}, grabbed: make(chan struct{}, tellingsKept)}
}

// load is one answer the stage gives when it is asked how loaded the
// machine is.
type load struct {
	average float64
	cores   int
	free    int
	err     error
}

// the machines the tests stand for, defined here: one busy past its
// cores, and one with room for another lane.
var (
	busy  = load{average: busyLoad, cores: manyCores, free: mostFree}
	roomy = load{average: lightLoad, cores: manyCores, free: mostFree}
)

// the loads of the stage's machines, defined here.
const (
	busyLoad  = 20.0 // defined here: more runnable work than cores
	lightLoad = 2.0  // defined here: most cores idle
	manyCores = 16   // defined here: the cores of the machine the lanes were built on
	mostFree  = 80   // defined here: a percentage of memory free
)

// loading has the stage answer each load in turn, and the last ever
// after.
func (play *stage) loading(each ...load) {
	play.mu.Lock()
	defer play.mu.Unlock()
	play.loads = each
}

// Load is the stage's next answer.
//
// The first look does what the test asked it to, if it asked.
func (play *stage) Load() (float64, int, int, error) {
	play.mu.Lock()
	play.looks++
	next := play.loads[count.First]
	if len(play.loads) > count.One {
		play.loads = play.loads[count.One:]
	}
	then := play.firstLook
	play.firstLook = nil
	later := play.lookThen[play.looks]
	play.mu.Unlock()
	if then != nil {
		then()
	}
	if later != nil {
		later()
	}
	return next.average, next.cores, next.free, next.err
}

// onLook has the stage do that at its look at the load of that number,
// counted from one.
func (play *stage) onLook(number int, then func()) {
	play.mu.Lock()
	defer play.mu.Unlock()
	play.lookThen[number] = then
}

// rechecked is how many times a run first in line asked the stage for the
// time of its next look at the lanes after the first.
func (play *stage) rechecked() int {
	play.mu.Lock()
	defer play.mu.Unlock()
	return play.rechecks
}

// onFirstLook has the stage do that when it is first asked its load.
func (play *stage) onFirstLook(then func()) {
	play.mu.Lock()
	defer play.mu.Unlock()
	play.firstLook = then
}

// looked is how many times the stage was asked how loaded it is.
func (play *stage) looked() int {
	play.mu.Lock()
	defer play.mu.Unlock()
	return play.looks
}

// Now is the stage's time.
func (play *stage) Now() time.Time {
	play.mu.Lock()
	defer play.mu.Unlock()
	return play.at
}

// pass moves the stage's clock on.
func (play *stage) pass(span time.Duration) {
	play.mu.Lock()
	defer play.mu.Unlock()
	play.at = play.at.Add(span)
}

// After is the stage's retelling, whatever the span. It keeps the span
// it was asked for.
//
// A wait between looks at the machine is over at once, unless the stage
// is stalled, when it is never over. A moment's wait to try the lanes
// again is the same, stalled on its own, after what the test asked the
// stage to do then.
func (play *stage) After(span time.Duration) <-chan time.Time {
	play.mu.Lock()
	defer play.mu.Unlock()
	over := make(chan time.Time, count.One)
	over <- play.at
	switch {
	case span == fiveMinutes:
		play.asked = span
		return play.retold
	case span == betweenPolls:
		play.rechecks++
		return play.polled
	case span == aMoment:
		if play.again != nil {
			play.again()
			play.again = nil
		}
		if play.stalledAgain {
			return nil
		}
		return over
	}
	play.between = append(play.between, span)
	if play.stalled {
		return nil
	}
	return over
}

// onAgain has the stage do that the next time a run waits a moment to
// try the lanes again.
func (play *stage) onAgain(then func()) {
	play.mu.Lock()
	defer play.mu.Unlock()
	play.again = then
}

// stallAgain makes a run's moment before its second try never end.
func (play *stage) stallAgain() {
	play.mu.Lock()
	defer play.mu.Unlock()
	play.stalledAgain = true
}

// waitsBetween is every wait the stage was asked for between looks at
// the machine.
func (play *stage) waitsBetween() []time.Duration {
	play.mu.Lock()
	defer play.mu.Unlock()
	return append([]time.Duration{}, play.between...)
}

// stall makes the waits between looks at the machine never end.
func (play *stage) stall() {
	play.mu.Lock()
	defer play.mu.Unlock()
	play.stalled = true
}

// waitAsked is the span the stage was last asked to wait.
func (play *stage) waitAsked() time.Duration {
	play.mu.Lock()
	defer play.mu.Unlock()
	return play.asked
}

// Flock is the machine's own.
//
// A lock waited for and had says so on grabbed.
func (play *stage) Flock(fd int, how int) error {
	err := lanes.Machine().Flock(fd, how)
	if how == syscall.LOCK_EX && err == nil {
		select {
		case play.grabbed <- struct{}{}:
		default:
		}
	}
	return err
}

// Rewrite is the machine's own.
func (play *stage) Rewrite(file *os.File, text []byte) error {
	return lanes.Machine().Rewrite(file, text)
}

// queueOn is a mutants queue in a folder of the test's own, on the
// stage, and the folder.
func queueOn(t *testing.T, system lanes.System) (lanes.Queue, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "mutants")
	return lanes.At(dir, system), dir
}

// leaver lets go of a seat when a test ends.
type leaver struct {
	seat *lanes.Seat
}

// leave lets go of the seat.
func (hold leaver) leave() {
	hold.seat.Leave(false)
}

// seated joins the queue as a mutation run of that tree, and leaves it
// when the test ends.
func seated(t *testing.T, queue lanes.Queue, dir string) *lanes.Seat {
	t.Helper()
	seat, err := queue.Join(lanes.Mutating(dir, workers, false))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(leaver{seat: seat}.leave)
	return seat
}

// running joins the queue and takes the lane.
func running(t *testing.T, queue lanes.Queue, dir string) *lanes.Seat {
	t.Helper()
	seat := seated(t, queue, dir)
	if err := seat.Wait(patient(t), refused{t}.tell); err != nil {
		t.Fatal(err)
	}
	return seat
}

// refused is a telling the test must never be given.
type refused struct {
	t *testing.T
}

// tell fails the test.
func (refuse refused) tell(standing lanes.Standing) {
	refuse.t.Errorf("told %q, with nothing to wait for", standing.Lines())
}

// heard keeps every telling, and stops the wait after so many.
type heard struct {
	mu     sync.Mutex
	lines  [][]string
	enough int
	stop   context.CancelFunc
	first  chan struct{}
	once   sync.Once
	each   chan struct{}
}

// patience is the longest a test waits for anything, well inside the
// time a mutant's tests are given, so a wait a mutant breaks fails the
// test rather than running it out of time. defined here.
const patience = 5 * time.Second

// patient is a context that ends when patience runs out, or with the
// test.
func patient(test testing.TB) context.Context {
	ctx, stop := context.WithTimeout(test.Context(), patience)
	test.Cleanup(stop)
	return ctx
}

// within is what the channel gives, failing the test when it gives
// nothing before patience runs out.
func within[Given any](test testing.TB, given <-chan Given) Given {
	test.Helper()
	select {
	case got := <-given:
		return got
	case <-time.After(patience):
		test.Fatalf("nothing came in %s", patience)
	}
	var nothing Given
	return nothing
}

// sendWithin sends on the channel, failing the test when nothing takes it
// before patience runs out.
func sendWithin[Sent any](test testing.TB, to chan<- Sent, sent Sent) {
	test.Helper()
	select {
	case to <- sent:
	case <-time.After(patience):
		test.Fatalf("nothing took what was sent in %s", patience)
	}
}

// listening is a heard that stops the wait after enough tellings, or
// once patience runs out, and the wait's context.
func listening(enough int) (*heard, context.Context) {
	ctx, stop := context.WithTimeout(context.Background(), patience)
	ear := &heard{enough: enough, stop: stop, first: make(chan struct{}),
		each: make(chan struct{}, tellingsKept)}
	return ear, ctx
}

// tellingsKept is how many tellings a heard counts, defined here: more
// than any test waits for.
const tellingsKept = 64

// toldTimes is closed once the run has been told so many times.
func (ear *heard) toldTimes(many int) <-chan struct{} {
	done := make(chan struct{})
	go ear.countTo(many, done)
	return done
}

// countTo closes done after so many tellings.
func (ear *heard) countTo(many int, done chan struct{}) {
	for range many {
		<-ear.each
	}
	close(done)
}

// tell keeps a telling, and stops the wait once there are enough.
func (ear *heard) tell(standing lanes.Standing) {
	ear.mu.Lock()
	ear.lines = append(ear.lines, standing.Lines())
	enough := len(ear.lines) >= ear.enough
	ear.mu.Unlock()
	ear.once.Do(ear.opened)
	select {
	case ear.each <- struct{}{}:
	default:
	}
	if enough {
		ear.stop()
	}
}

// opened says the first telling has come.
func (ear *heard) opened() {
	close(ear.first)
}

// all is every telling kept so far.
func (ear *heard) all() [][]string {
	ear.mu.Lock()
	defer ear.mu.Unlock()
	return append([][]string{}, ear.lines...)
}

// told is the first telling a waiting run hears, as one string.
func told(t *testing.T, seat *lanes.Seat) string {
	t.Helper()
	ear, ctx := listening(count.One)
	if err := seat.Wait(ctx, ear.tell); !errors.Is(err, context.Canceled) {
		t.Fatalf("a waiting run's wait ended with %v", err)
	}
	first := ear.all()[count.First]
	return strings.Join(first, "\n")
}

// board is the queue as anyone is shown it, in one string.
func board(t *testing.T, queue lanes.Queue) string {
	t.Helper()
	standing, err := queue.Look()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(standing.Board(), "\n")
}

// tickets is the tickets in a queue's folder.
func tickets(t *testing.T, dir string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, "*.ticket"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// lockedOut gives a path that mode until the test ends.
func lockedOut(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restorer{path}.restore)
}

// restorer gives a path back a mode its test's folder can be removed in.
type restorer struct {
	path string
}

// restore gives the path back its mode.
func (back restorer) restore() {
	os.Chmod(back.path, writable)
}

// finished runs a tree to its end, taking that long, so its time is
// kept for the next run of it.
func finished(t *testing.T, play *stage, queue lanes.Queue, dir string,
	took time.Duration) {
	t.Helper()
	seat := running(t, queue, dir)
	play.pass(took)
	if err := seat.Leave(true); err != nil {
		t.Fatal(err)
	}
}

func TestFirstRunStartsAtOnceAndIsToldNothing(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	running(t, queue, "/trees/slayer")
	got := board(t, queue)
	if !strings.HasPrefix(got, "mutants: 1 lane, 1 running, 0 waiting") ||
		!strings.Contains(got, "running: /trees/slayer, pid ") ||
		!strings.Contains(got, ", 2 workers, running for under a minute") {
		t.Fatalf("board after one run started:\n%s", got)
	}
}

func TestAntiSecondRunIsNotLetIn(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	running(t, queue, "/trees/slayer")
	got := told(t, seated(t, queue, "/trees/celestial"))
	if !strings.HasPrefix(got,
		"lanes: the mutants lane is taken; 1 run ahead of you\n") ||
		!strings.Contains(got, "  running: /trees/slayer, pid ") {
		t.Fatalf("second run was told:\n%s", got)
	}
}

// waited is a wait's end, sent when the wait ends.
type waited struct {
	seat *lanes.Seat
	ear  *heard
	done chan error
}

// wait waits, and sends how the wait ended.
func (wait waited) wait() {
	ctx, stop := context.WithTimeout(context.Background(), patience)
	defer stop()
	wait.done <- wait.seat.Wait(ctx, wait.ear.tell)
}

func TestWaitingRunWakesWhenTheRunAheadLeaves(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	first := running(t, queue, "/trees/slayer")
	ear, _ := listening(holdingOn)
	second := waited{seat: seated(t, queue, "/trees/celestial"), ear: ear,
		done: make(chan error, count.One)}
	go second.wait()
	within(t, ear.first)
	play.pass(waitFor)
	if err := first.Leave(true); err != nil {
		t.Fatal(err)
	}
	if err := within(t, second.done); err != nil {
		t.Fatal(err)
	}
	heard := ear.all()
	ending := heard[count.Last(len(heard))]
	if got := strings.Join(ending, "\n"); got !=
		"lanes: your mutants lane is open after a wait of 3m" {
		t.Fatalf("told at the end %q", got)
	}
}

// holdingOn is more tellings than a wait that ends gives: a wait heard
// with it is never stopped by its hearing.
const holdingOn = 1 << 20 // defined here: past any count of tellings

func TestAntiRunAheadThatStaysKeepsTheLane(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	running(t, queue, "/trees/slayer")
	told(t, seated(t, queue, "/trees/celestial"))
	if got := board(t, queue); !strings.Contains(got,
		"1 running, 1 waiting") {
		t.Fatalf("a run took the lane while it was held:\n%s", got)
	}
}

// The tests that start a child do not run beside the others. A child
// holds a copy of every file the test binary has open from its fork to
// its exec, a lane's lock with them, and a run the others start then
// finds a lane taken for that moment.
func TestKilledRunsTicketIsCleared(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mutants")
	queue := lanes.At(dir, lanes.Machine())
	child := exec.Command(os.Args[count.First], "-test.run=^$")
	child.Env = append(os.Environ(), holding+"="+dir)
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	started(t, child)
	said := bufio.NewReader(out)
	line, _ := said.ReadString('\n')
	if line != "joined\n" {
		t.Fatalf("the holding run said %q", line)
	}
	before := board(t, queue)
	child.Process.Signal(syscall.SIGKILL)
	child.Wait()
	after := board(t, queue)
	if !strings.Contains(before, "waiting: held, pid ") ||
		!strings.HasPrefix(after, "mutants: 1 lane, 0 running, 0 waiting") {
		t.Fatalf("before the kill:\n%s\nafter it:\n%s", before, after)
	}
	if left := tickets(t, dir); len(left) != count.Nothing {
		t.Fatalf("a dead run's ticket is left: %v", left)
	}
}

func TestAntiLiveRunsTicketIsKept(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	seated(t, queue, "/trees/slayer")
	board(t, queue)
	if left := tickets(t, dir); len(left) != count.One {
		t.Fatalf("a live run's ticket was cleared: %v", left)
	}
}

func TestRunsJoiningInOneNanosecondKeepTheirOrder(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	for _, dir := range []string{"/first", "/second", "/third"} {
		seated(t, queue, dir)
	}
	got := board(t, queue)
	first := strings.Index(got, "waiting: /first,")
	second := strings.Index(got, "waiting: /second,")
	third := strings.Index(got, "waiting: /third,")
	if first < count.Nothing || first > second || second > third {
		t.Fatalf("three runs joined at once stand as:\n%s", got)
	}
}

func TestAntiLaterRunStandsBehind(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	seated(t, queue, "/early")
	play.pass(time.Second)
	seated(t, queue, "/late")
	got := board(t, queue)
	if strings.Index(got, "/late,") < strings.Index(got, "/early,") {
		t.Fatalf("a later run stands ahead:\n%s", got)
	}
}

// halfMade puts a ticket being made in the folder, made that long ago
// by the stage's clock.
func halfMade(t *testing.T, play *stage, dir string,
	age time.Duration) string {
	t.Helper()
	path := filepath.Join(dir, "joining-left")
	if err := os.WriteFile(path, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	made := play.Now().Add(-age)
	if err := os.Chtimes(path, made, made); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHalfMadeTicketIsClearedOnceStale(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	seated(t, queue, "/trees/slayer")
	path := halfMade(t, play, dir, stale)
	board(t, queue)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a stale half-made ticket is left: %v", err)
	}
}

func TestAntiHalfMadeTicketIsKeptWhileFresh(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	seated(t, queue, "/trees/slayer")
	path := halfMade(t, play, dir, time.Duration(count.Nothing))
	board(t, queue)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("a ticket being made was cleared: %v", err)
	}
}

func TestLookReportsAStaleTicketItCannotClear(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	seated(t, queue, "/trees/slayer")
	halfMade(t, play, dir, stale)
	lockedOut(t, dir, readOnly)
	if _, err := queue.Look(); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("looked past a half-made ticket it cannot clear: %v", err)
	}
}

// rows is a table from testdata: each line not a comment, cut at " | ".
func rows(t *testing.T, name string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var table [][]string
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		table = append(table, strings.Split(line, " | "))
	}
	return table
}

// last is the last word of a row or a line.
func last(words []string) string {
	return words[count.Last(len(words))]
}

// span reads a time as Go writes one.
func span(t *testing.T, text string) time.Duration {
	t.Helper()
	read, err := time.ParseDuration(text)
	if err != nil {
		t.Fatal(err)
	}
	return read
}

// number reads a count.
func number(t *testing.T, text string) int {
	t.Helper()
	read, err := strconv.Atoi(text)
	if err != nil {
		t.Fatal(err)
	}
	return read
}

func TestRunningTimesAreSaidAsAPersonWould(t *testing.T) {
	t.Parallel()
	for _, row := range rows(t, "abouts.txt") {
		play := staged(t)
		queue, _ := queueOn(t, play)
		running(t, queue, "/x")
		play.pass(span(t, row[count.First]))
		said := "running for " + last(row) + ","
		if got := board(t, queue); !strings.Contains(got, said) {
			t.Errorf("after %s the board says\n%s", row[count.First], got)
		}
	}
}

func TestAntiAMinuteRunIsNotUnderAMinute(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	running(t, queue, "/x")
	play.pass(time.Minute)
	if got := board(t, queue); strings.Contains(got, "under a minute") {
		t.Fatalf("a minute's run is said as\n%s", got)
	}
}

// said makes a run in its lane that has said what the row says.
func said(t *testing.T, play *stage, queue lanes.Queue,
	words []string) *lanes.Seat {
	t.Helper()
	switch words[count.First] {
	case "mutants":
		seat := running(t, queue, "/x")
		total, bound := number(t, words[count.One]), span(t, last(words))
		seat.Estimated(total, bound)
		for range number(t, words[count.Next(count.One)]) {
			seat.Finished()
		}
		return seat
	case "took":
		finished(t, play, queue, "/x", span(t, words[count.One]))
	}
	return running(t, queue, "/x")
}

func TestTimeLeftIsTheBestThereIs(t *testing.T) {
	t.Parallel()
	for _, row := range rows(t, "lefts.txt") {
		play := staged(t)
		queue, _ := queueOn(t, play)
		said(t, play, queue, strings.Fields(row[count.First]))
		play.pass(span(t, row[count.One]))
		got := board(t, queue)
		if !strings.HasSuffix(got, ", "+last(row)) {
			t.Errorf("%s run %s: the board says\n%s", row[count.First],
				row[count.One], got)
		}
	}
}

func TestAntiARunWithNoMutantsSaysNoCount(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	running(t, queue, "/x")
	if got := board(t, queue); strings.Contains(got, "mutants,") {
		t.Fatalf("a run that has said nothing:\n%s", got)
	}
}

// ahead makes the runs of a row of waits.txt: the one in the lane and
// those waiting, and the run behind them.
func ahead(t *testing.T, row []string) *lanes.Seat {
	t.Helper()
	play := staged(t)
	queue, _ := queueOn(t, play)
	waiting := strings.Fields(row[count.One])
	for at, took := range waiting {
		if took != "?" && took != "-" {
			finished(t, play, queue, "/ahead"+strconv.Itoa(at),
				span(t, took))
		}
	}
	lane := strings.Fields(row[count.First])
	first := running(t, queue, "/lane")
	if lane[count.First] == "bound" {
		first.Estimated(count.One, span(t, lane[count.One]))
	}
	for at, took := range waiting {
		if took != "-" {
			seated(t, queue, "/ahead"+strconv.Itoa(at))
		}
	}
	return seated(t, queue, "/behind")
}

func TestARunIsToldWhenItStarts(t *testing.T) {
	t.Parallel()
	for _, row := range rows(t, "waits.txt") {
		got := told(t, ahead(t, row))
		want := "  " + last(row)
		if !strings.HasSuffix(got, want) {
			t.Errorf("%s then %s: told\n%s", row[count.First],
				row[count.One], got)
		}
	}
}

func TestAntiARunAheadWithATreeTimeIsCounted(t *testing.T) {
	t.Parallel()
	got := told(t, ahead(t, []string{"bound 10m", "5m", ""}))
	if strings.Contains(got, "counting only") ||
		!strings.Contains(got, "waiting: /ahead0, pid ") ||
		!strings.Contains(got, "its last run took 5m") {
		t.Fatalf("a run ahead whose tree has a time:\n%s", got)
	}
}

func TestFinishedRunLeavesItsTimeForTheNext(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	finished(t, play, queue, "/trees/slayer", ranFor)
	running(t, queue, "/trees/celestial")
	seated(t, queue, "/trees/slayer")
	if got := board(t, queue); !strings.Contains(got,
		"its last run took 9m") {
		t.Fatalf("board after slayer's run of 9m:\n%s", got)
	}
}

func TestAntiStoppedRunLeavesNoTime(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	first := running(t, queue, "/trees/slayer")
	play.pass(ranFor)
	if err := first.Leave(false); err != nil {
		t.Fatal(err)
	}
	running(t, queue, "/trees/celestial")
	seated(t, queue, "/trees/slayer")
	if got := board(t, queue); strings.Contains(got, "last run took") {
		t.Fatalf("a stopped run's time was kept:\n%s", got)
	}
}

func TestAntiARunThatNeverStartedLeavesNoTime(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	running(t, queue, "/trees/celestial")
	never := seated(t, queue, "/trees/slayer")
	if err := never.Leave(true); err != nil {
		t.Fatal(err)
	}
	seated(t, queue, "/trees/slayer")
	if got := board(t, queue); strings.Contains(got, "last run took") {
		t.Fatalf("a run that never started kept a time:\n%s", got)
	}
}

func TestAnUnreadableTimeIsNoTime(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	finished(t, play, queue, "/trees/slayer", ranFor)
	kept, err := filepath.Glob(filepath.Join(dir, "took", "*"))
	if err != nil || len(kept) != count.One {
		t.Fatalf("kept times %v, %v", kept, err)
	}
	running(t, queue, "/trees/celestial")
	seated(t, queue, "/trees/slayer")
	for _, text := range []string{"took soon\n", "lasted 9m\n", ""} {
		if err := os.WriteFile(kept[count.First], []byte(text),
			fileMode); err != nil {
			t.Fatal(err)
		}
		if got := board(t, queue); strings.Contains(got, "last run took") {
			t.Errorf("%q reads as a time:\n%s", text, got)
		}
	}
}

func TestLeaveReportsATimeItCannotKeep(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	seat := running(t, queue, "/trees/slayer")
	blocker := filepath.Join(dir, "took")
	if err := os.WriteFile(blocker, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	if err := seat.Leave(true); err == nil {
		t.Fatal("left with its time unkept and nothing said")
	}
}

func TestWaitingRunIsToldAgainWhenItIsTime(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	running(t, queue, "/trees/slayer")
	ear, ctx := listening(twice)
	second := seated(t, queue, "/trees/celestial")
	done := make(chan error, count.One)
	go waitedFor{seat: second, ctx: ctx, ear: ear, done: done}.wait()
	within(t, ear.first)
	sendWithin(t, play.retold, play.Now())
	err := within(t, done)
	tellings := len(ear.all())
	if !errors.Is(err, context.Canceled) || tellings != twice {
		t.Fatalf("told %d times after one retelling: %v", tellings, err)
	}
}

// waitedFor is a wait on a context of the test's own.
type waitedFor struct {
	seat *lanes.Seat
	ctx  context.Context
	ear  *heard
	done chan error
}

// wait waits, and sends how the wait ended.
func (wait waitedFor) wait() {
	wait.done <- wait.seat.Wait(wait.ctx, wait.ear.tell)
}

func TestAWaitingRunIsToldAgainEveryFiveMinutes(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	running(t, queue, "/trees/slayer")
	told(t, seated(t, queue, "/trees/celestial"))
	if asked := play.waitAsked(); asked != fiveMinutes {
		t.Fatalf("a waiting run is told again after %s", asked)
	}
}

func TestABenchKeepsNoEstimateAndLeavesNoTime(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	bench, err := queue.Join(lanes.Mutating("/trees/slayer", workers, true))
	if err != nil {
		t.Fatal(err)
	}
	if err := bench.Wait(patient(t), refused{t}.tell); err != nil {
		t.Fatal(err)
	}
	bench.Estimated(count.One, time.Hour)
	if got := board(t, queue); strings.Contains(got, "mutants,") ||
		!strings.Contains(got, "no estimate yet") {
		t.Fatalf("a bench that was given an estimate:\n%s", got)
	}
	play.pass(ranFor)
	if err := bench.Leave(true); err != nil {
		t.Fatal(err)
	}
	running(t, queue, "/trees/celestial")
	seated(t, queue, "/trees/slayer")
	if got := board(t, queue); strings.Contains(got, "last run took") {
		t.Fatalf("a bench left a time:\n%s", got)
	}
}

func TestTheQueueAndItsTimesCanBeReadByAll(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	finished(t, play, queue, "/trees/slayer", ranFor)
	folder, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := filepath.Glob(filepath.Join(dir, "took", "*"))
	if err != nil || len(kept) != count.One {
		t.Fatalf("kept times %v, %v", kept, err)
	}
	time, err := os.Stat(kept[count.First])
	if err != nil {
		t.Fatal(err)
	}
	if folder.Mode().Perm() != writable || time.Mode().Perm() != fileMode {
		t.Fatalf("the queue is %v and a time %v", folder.Mode().Perm(),
			time.Mode().Perm())
	}
}

func TestAntiWaitingRunIsToldOnceUntilItIsTime(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	running(t, queue, "/trees/slayer")
	second := seated(t, queue, "/trees/celestial")
	ctx, stop := context.WithTimeout(context.Background(), quietly)
	defer stop()
	ear, _ := listening(holdingOn)
	second.Wait(ctx, ear.tell)
	if tellings := len(ear.all()); tellings != count.One {
		t.Fatalf("told %d times with no retelling", tellings)
	}
}

func TestJoinRefusesAFolderItCannotMake(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	queue := lanes.At(filepath.Join(file, "mutants"), staged(t))
	_, err := queue.Join(lanes.Of("/x"))
	if err == nil || !strings.HasPrefix(err.Error(),
		"making the queue's folder: ") {
		t.Fatalf("joined a queue under a file: %v", err)
	}
	if _, err := queue.Look(); err == nil {
		t.Fatal("looked at a queue under a file")
	}
}

func TestAntiLookAtAQueueNeverMadeIsEmpty(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "tests")
	queue := lanes.At(dir, staged(t))
	if got := board(t, queue); got !=
		"tests: 1 lane, 0 running, 0 waiting, at most 3" {
		t.Fatalf("board of a queue never made: %q", got)
	}
}

func TestJoinRefusesAFolderItCannotWriteIn(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	if err := os.MkdirAll(dir, writable); err != nil {
		t.Fatal(err)
	}
	lockedOut(t, dir, readOnly)
	_, err := queue.Join(lanes.Of("/x"))
	if !errors.Is(err, fs.ErrPermission) ||
		!strings.HasPrefix(err.Error(), "making a ticket: ") {
		t.Fatalf("joined a queue whose folder cannot be written: %v", err)
	}
}

func TestLeavingTwiceIsLeavingOnce(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	seat := seated(t, queue, "/trees/slayer")
	if err := errors.Join(seat.Leave(false), seat.Leave(false)); err != nil {
		t.Fatal(err)
	}
}

func TestAntiLeftRunIsGoneAndSaysNoMore(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	seat := seated(t, queue, "/trees/slayer")
	seat.Leave(false)
	seat.Finished()
	seat.Estimated(count.One, time.Minute)
	if left := tickets(t, dir); len(left) != count.Nothing {
		t.Fatalf("a run that left still has a ticket: %v", left)
	}
	if err := seat.Leave(false); err != nil {
		t.Fatalf("a run that left and said more: %v", err)
	}
}

func TestLeaveReportsATicketItCannotRemove(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	seat := seated(t, queue, "/x")
	lockedOut(t, dir, readOnly)
	if err := seat.Leave(false); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("left with the ticket kept: %v", err)
	}
}

func TestWaitReportsAQueueItCannotRead(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	seat := seated(t, queue, "/x")
	lockedOut(t, dir, noAccess)
	if err := seat.Wait(patient(t), refused{t}.tell); !errors.Is(
		err, fs.ErrPermission) {
		t.Fatalf("waited in a folder it cannot read: %v", err)
	}
}

func TestLookReportsATicketItCannotOpen(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	seated(t, queue, "/a")
	lockedOut(t, tickets(t, dir)[count.First], noAccess)
	if _, err := queue.Look(); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("looked past a ticket it cannot open: %v", err)
	}
}

// ticketByHand writes a ticket into the folder as no run of game would,
// and holds its lock, as a live run would, until the test ends. With no
// text it is a folder, which no ticket is.
func ticketByHand(t *testing.T, dir, text string) {
	t.Helper()
	path := filepath.Join(dir, "00000000000000000001-1.ticket")
	if err := os.MkdirAll(dir, writable); err != nil {
		t.Fatal(err)
	}
	var made error
	if text == "" {
		made = os.Mkdir(path, writable)
	} else {
		made = os.WriteFile(path, []byte(text), fileMode)
	}
	if made != nil {
		t.Fatal(made)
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
}

// closer closes a file when a test ends.
type closer struct {
	file *os.File
}

// close closes the file.
func (end closer) close() {
	end.file.Close()
}

func TestLookReportsATicketItCannotRead(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	ticketByHand(t, dir, "")
	if _, err := queue.Look(); err == nil {
		t.Fatal("read a ticket that is a folder")
	}
}

func TestAntiATicketCutShortReadsAsLess(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	ticketByHand(t, dir, "dir /cut\npid twelve\nworkers\nbound soon\n")
	if got := board(t, queue); !strings.Contains(got,
		"waiting: /cut, pid 0, waiting for ") {
		t.Fatalf("a ticket cut short reads as\n%s", got)
	}
}

func TestLookReportsADeadTicketItCannotRemove(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	if err := os.MkdirAll(dir, writable); err != nil {
		t.Fatal(err)
	}
	dead := filepath.Join(dir, "00000000000000000001-1.ticket")
	if err := os.WriteFile(dead, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	lockedOut(t, dir, readOnly)
	if _, err := queue.Look(); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("looked past a dead ticket it cannot remove: %v", err)
	}
}

func TestABenchSaysItIsABench(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	seat, err := queue.Join(lanes.Mutating("/x", workers, true))
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	if got := board(t, queue); !strings.Contains(got,
		"waiting: /x, pid ") || !strings.Contains(got, ", a bench, ") {
		t.Fatalf("a bench stands as\n%s", got)
	}
}

func TestAntiATestRunSaysNoWorkers(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	seat, err := queue.Join(lanes.Of("/x"))
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	if got := board(t, queue); strings.Contains(got, "worker") ||
		strings.Contains(got, "bench") {
		t.Fatalf("a test run stands as\n%s", got)
	}
}

func TestTheMachineRewritesAFileWhole(t *testing.T) {
	t.Parallel()
	file, err := os.CreateTemp(t.TempDir(), "ticket")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	machine := lanes.Machine()
	long, short := []byte("a longer text\n"), []byte("short\n")
	if err := errors.Join(machine.Rewrite(file, long),
		machine.Rewrite(file, short)); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file.Name()); string(got) != "short\n" {
		t.Fatalf("rewritten as %q", got)
	}
}

func TestAntiTheMachineRefusesAClosedFile(t *testing.T) {
	t.Parallel()
	file, err := os.CreateTemp(t.TempDir(), "ticket")
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if err := lanes.Machine().Rewrite(file, []byte("x")); err == nil {
		t.Fatal("rewrote a closed file")
	}
}

func TestTheMachineTellsTheTimeAndWaits(t *testing.T) {
	t.Parallel()
	machine := lanes.Machine()
	before := machine.Now()
	after := <-machine.After(time.Millisecond)
	if !after.After(before) {
		t.Fatalf("the machine's wait ended at %s, before %s", after, before)
	}
}

// joinsProperty is that a run stands behind every run that joined before
// it and is told how many there are, however many there are.
type joinsProperty struct {
	t *testing.T
}

// check joins some runs and one more, and reads what the last is told.
func (prop joinsProperty) check(t *rapid.T) {
	queue := lanes.At(propertyQueue(t, prop.t), staged(prop.t))
	many := rapid.IntRange(count.One, workers*workers).Draw(t, "ahead")
	var seats []*lanes.Seat
	for at := range many {
		tree := "/ahead" + strconv.Itoa(at)
		seat, err := queue.Join(lanes.Of(tree))
		if err != nil {
			t.Fatal(err)
		}
		seats = append(seats, seat)
	}
	defer leaveAll(seats)
	first := seats[count.First]
	if err := first.Wait(patient(prop.t), nil); err != nil {
		t.Fatal(err)
	}
	mine, err := queue.Join(lanes.Of("/mine"))
	if err != nil {
		t.Fatal(err)
	}
	defer mine.Leave(false)
	got := toldOnce(t, mine)
	// a head line, a line a run ahead and one saying when it starts; and
	// with only the run in the lane ahead, the busy machine it measured
	want := "lanes: the mutants lane is taken; 1 run ahead of you"
	lines := count.Next(count.Next(many))
	lines = count.Next(lines)
	if many != count.One {
		want = "lanes: the mutants lane is taken; " + strconv.Itoa(many) +
			" runs ahead of you"
		lines = count.Next(count.Next(many))
	}
	if got[count.First] != want || len(got) != lines {
		t.Fatalf("with %d ahead, told %q", many, got)
	}
}

// propertyQueue is a mutants queue's folder of a property check's own,
// in the test's folder.
func propertyQueue(t *rapid.T, test *testing.T) string {
	made, err := os.MkdirTemp(test.TempDir(), "check")
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(made, "mutants")
}

// leaveAll lets go of every seat.
func leaveAll(seats []*lanes.Seat) {
	for _, seat := range seats {
		seat.Leave(false)
	}
}

// toldOnce is the first telling a waiting run hears.
func toldOnce(t *rapid.T, seat *lanes.Seat) []string {
	ear, ctx := listening(count.One)
	if err := seat.Wait(ctx, ear.tell); !errors.Is(err, context.Canceled) {
		t.Fatalf("a waiting run's wait ended with %v", err)
	}
	return ear.all()[count.First]
}

func TestARunIsToldEveryRunAheadOfIt(t *testing.T) {
	t.Parallel()
	rapid.Check(t, joinsProperty{t}.check)
}

// progressProperty is that the board says how far a run has got, for
// any count of mutants done of any count.
type progressProperty struct {
	t *testing.T
}

// check runs a run that far and reads the board.
func (prop progressProperty) check(t *rapid.T) {
	queue := lanes.At(propertyQueue(t, prop.t), lanes.Machine())
	seat, err := queue.Join(lanes.Mutating("/x", workers, false))
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	if err := seat.Wait(patient(prop.t), nil); err != nil {
		t.Fatal(err)
	}
	total := rapid.IntRange(count.One, holdingOn).Draw(t, "total")
	done := rapid.IntRange(count.Nothing, total).Draw(t, "done")
	seat.Estimated(total, time.Hour)
	for range min(done, workers) {
		seat.Finished()
	}
	shown := min(done, workers)
	standing, err := queue.Look()
	if err != nil {
		t.Fatal(err)
	}
	want := strconv.Itoa(shown) + " of " + strconv.Itoa(total) + " mutants"
	lines := standing.Board()
	if !strings.Contains(last(lines), want) {
		t.Fatalf("%d of %d done; the board says %q", shown, total, lines)
	}
}

func TestTheBoardSaysHowFarARunHasGot(t *testing.T) {
	t.Parallel()
	rapid.Check(t, progressProperty{t}.check)
}
