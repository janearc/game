// Package lanes shares the machine among the runs that load it most:
// mutation runs and test suites. Each kind of run has a queue, a folder
// every game on the machine reads. A run joins the queue, waits for a
// lane, holds it while it runs, and leaves. A lane is one run at a time.
//
// There is no daemon. Each run holds a lock on its own ticket in the
// folder for as long as it is in the queue. The system lets go of the
// lock when the run ends, however it ends, so a run killed outright
// leaves a ticket the next one sees is dead and clears.
//
// A lane is a lock file the run in it holds. A run first in line blocks
// on the first lane's lock and is woken when it is let go; any other
// blocks on the lock of the run ahead. Nothing polls but a run first in
// line, when a least file keeps more than one lane open.
//
// A lane after the first few the least file keeps open is opened only
// when the run first in line measures the machine and finds room. A run
// that is measuring takes any lane kept open the moment it sees it free.
package lanes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// the names and modes in a queue's folder.
const (
	ticketEnd   = ".ticket"  // defined here: a ticket's file ends so
	joiningLead = "joining-" // defined here: a ticket being made begins so
	tookFolder  = "took"     // defined here: the folder of runs' last times
	folderMode  = 0o755      // defined by stat.h: owner writes, all read
	fileMode    = 0o644      // defined by stat.h: owner writes, all read
)

// staleJoining is how old a ticket being made may be before it is taken
// as left by a run that died making it. Making one takes microseconds.
// It's defined here: long past any making, short beside any wait.
const staleJoining = time.Minute

// retellEvery is how often a waiting run is told again where it stands
// when nothing ahead of it has ended. It's defined here: often enough
// that the estimate stays fresh, seldom enough not to fill a screen.
const retellEvery = 5 * time.Minute

// oneLane is how many runs a queue lets run at once unless it is told
// more. It's defined here: one run at a time is the machine's share.
const oneLane = 1

// Queue is one kind of run's queue: its folder, the lanes it keeps open
// and the most it opens when the machine has room, what it asks of the
// machine, the pid its runs are known by, and how the folders its runs
// leave behind are named, when they leave any.
type Queue struct {
	dir       string
	lanes     int
	most      int
	system    System
	pid       int
	leftovers string
	priority  *PriorityPolicy
	// reading is a queue only looked at: what dead runs left is left
	reading bool
}

// MostLanes is the most lanes any queue opens. AtMost holds a queue to
// no more, and a config may ask for no more.
const MostLanes = mostLanes

// ReadOnly is the queue looked at and never changed: a look leaves the
// tickets of dead runs, and what they left, where they are. It is for a
// queue whose folder game found but was not told of.
func (queue Queue) ReadOnly() Queue {
	queue.reading = true
	return queue
}

// Tidying is the queue clearing what a dead run left behind: the folder
// its ticket names, when that folder's name begins with lead.
func (queue Queue) Tidying(lead string) Queue {
	queue.leftovers = lead
	return queue
}

// At is the queue in that folder, asking the system for the time, its
// locks and its writes. Its runs are known by this process's pid. The
// folder's name is the kind of run it queues.
func At(dir string, system System) Queue {
	return Queue{dir: dir, lanes: oneLane, most: mostLanes, system: system,
		pid: os.Getpid()}
}

// AtMost is the queue opening no more than that many lanes, one at
// least: a queue held to one never measures the machine for another. The
// most file in its folder can lower it further and never raise it.
func (queue Queue) AtMost(most int) Queue {
	queue.most = max(oneLane, min(most, mostLanes))
	return queue
}

// now is the queue's time.
func (queue Queue) now() time.Time {
	return queue.system.Now()
}

// kind is the kind of run the queue is for: its folder's name.
func (queue Queue) kind() string {
	return filepath.Base(queue.dir)
}

// Run is what a run says of itself in the queue: the tree it is of, the
// command it is when it is one, how many workers it has, and whether it
// is a bench rather than a run.
type Run struct {
	dir     string
	command string
	argv    []string
	workers int
	bench   bool
}

// Of is a run of the tree with no workers of its own: a test suite.
func Of(dir string) Run {
	return Run{dir: dir}
}

// Commanding is a run of a command in the tree, said as it was typed.
// game knows nothing of how far a command has got, so its ticket says
// only what it is and when it started.
func Commanding(dir, command string) Run {
	return Run{dir: dir, command: command}
}

// PriorityCommanding preserves argument boundaries for an approval; the
// caller must execute these exact words after it takes the lane.
func PriorityCommanding(dir string, argv []string) Run {
	return Run{
		dir:     dir,
		command: strings.Join(argv, " "),
		argv:    slices.Clone(argv),
	}
}

// Mutating is a mutation run of the tree with that many workers, or its
// bench.
func Mutating(dir string, workers int, bench bool) Run {
	return Run{dir: dir, workers: workers, bench: bench}
}

// Seat is a run's place in the queue, from joining it until leaving. It
// holds the run's ticket open and locked, and its lane once it has one,
// and the wait it is making for one.
type Seat struct {
	queue   Queue
	file    *os.File
	lane    *os.File
	waking  *waking
	ticket  ticket
	waited  time.Duration
	trouble error
	// noted is the note of the standing last told, so that a note about
	// a queue's files is said once and not at every telling.
	noted string
}

// Join puts the run at the back of the queue. The ticket is locked
// before it has its name in the folder, so no other run sees it unlocked
// and takes it for dead.
func (queue Queue) Join(run Run) (*Seat, error) {
	return queue.JoinContext(context.Background(), run)
}

// JoinContext lets a run cancel while waiting to publish its ticket.
func (queue Queue) JoinContext(ctx context.Context, run Run) (*Seat, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if queue.priority != nil && queue.priority.live() != nil {
		// Ordinary work remains available, but must not advertise support
		// for a priority policy it can no longer honor.
		queue.priority = nil
	}
	if queue.priority != nil {
		var seat *Seat
		var err error
		lockErr := queue.withAdmission(ctx, func() error {
			seat, err = queue.join(run)
			if err == nil && ctx.Err() != nil {
				err = errors.Join(ctx.Err(), seat.Leave(false))
				seat = nil
			}
			return err
		})
		return seat, lockErr
	}
	return queue.join(run)
}

// join writes the run's ticket, locks it and gives it its name, which fixes
// its place in the line. Under a priority policy the caller holds the
// admission lock.
func (queue Queue) join(run Run) (*Seat, error) {
	if err := os.MkdirAll(queue.dir, folderMode); err != nil {
		return nil, fmt.Errorf("making the queue's folder: %w", err)
	}
	seat := &Seat{queue: queue, ticket: ticket{dir: run.dir,
		command: run.command, pid: queue.pid, workers: run.workers,
		bench: run.bench}}
	if queue.priority != nil {
		seat.ticket.protocol = priorityProtocol
	}
	joining, err := os.CreateTemp(queue.dir, joiningLead+"*")
	if err != nil {
		return nil, fmt.Errorf("making a ticket: %w", err)
	}
	defer os.Remove(joining.Name())
	seat.file = joining
	locked := queue.lock(joining, syscall.LOCK_NB)
	// the time is read as late as it can be, so the names keep the order
	// runs joined in as nearly as a clock can
	seat.ticket.joined = queue.now()
	err = errors.Join(locked, seat.say())
	if err == nil {
		seat.ticket.name, err = queue.name(joining.Name(),
			seat.ticket.joined)
	}
	if err != nil {
		return nil, errors.Join(err, joining.Close())
	}
	return seat, nil
}

// name gives the locked file its ticket's name: the time the run joined,
// in nanoseconds, and its pid. Two runs joining in the same nanosecond
// take the next one free, so the names keep the order runs joined in.
func (queue Queue) name(joining string, joined time.Time) (string, error) {
	at := joined.UnixNano()
	for {
		name := fmt.Sprintf("%020d-%d", at, queue.pid)
		err := os.Link(joining, queue.path(name))
		if !errors.Is(err, fs.ErrExist) {
			return name, err
		}
		at++
	}
}

// path is where a ticket of that name is.
func (queue Queue) path(name string) string {
	return filepath.Join(queue.dir, name+ticketEnd)
}

// lock takes the file's lock, waiting for it unless told not to. A
// signal that interrupts the wait does not end it.
func (queue Queue) lock(file *os.File, how int) error {
	fd := int(file.Fd())
	for {
		err := queue.system.Flock(fd, syscall.LOCK_EX|how)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// say writes the ticket into its file, the whole of it in place of what
// was there.
func (seat *Seat) say() error {
	text := []byte(seat.ticket.text())
	return seat.queue.system.Rewrite(seat.file, text)
}

// keep writes the ticket, keeping the first trouble for Leave to report.
// a ticket that could not be written leaves the run running. A run that
// has left has no ticket to write.
func (seat *Seat) keep() {
	if seat.file == nil {
		return
	}
	seat.troubled(seat.say())
}

// troubled keeps the first trouble the run had for Leave to report: the
// trouble it had, or else this one, which may be none.
func (seat *Seat) troubled(err error) {
	seat.trouble = cmp.Or(seat.trouble, err)
}

// Estimated is the run saying how many mutants it has and the longest it
// should take, once its suites are timed. A bench runs no mutants, and
// the estimate is of a run it is not, so a bench's is not kept.
func (seat *Seat) Estimated(total int, bound time.Duration) {
	if seat.ticket.bench {
		return
	}
	seat.ticket.total, seat.ticket.bound = total, bound
	seat.keep()
}

// Leaves is the run saying where its own folder is. A run that dies
// without leaving the queue leaves it behind, and the next run that
// finds the run dead clears it.
//
// The folder is marked with the run's ticket, and only a folder so marked
// is cleared: a ticket names a folder, and the mark says the folder is
// that run's.
func (seat *Seat) Leaves(dir string) {
	mark := filepath.Join(dir, runMark)
	name := []byte(seat.ticket.name)
	seat.troubled(os.WriteFile(mark, name, fileMode))
	seat.ticket.leaves = dir
	seat.keep()
}

// runMark is the file in a run's own folder that names its ticket.
const runMark = ".lanes-ticket" // defined here

// Lane is the lock file of the lane the run holds, or empty before it
// has one. A run hands it to what it starts, so they know the lane is
// held for them.
func (seat *Seat) Lane() string {
	if seat.lane == nil {
		return ""
	}
	return seat.lane.Name()
}

// Held is whether a lane of this queue is held now by some run: the lock
// file named is one of the queue's lanes and its lock is taken. A lane
// not held, or a name that is no lane of the queue, is not held.
func (queue Queue) Held(lane string) (bool, error) {
	base := filepath.Base(lane)
	if filepath.Dir(lane) != queue.dir || !strings.HasPrefix(base,
		laneLead) {
		return false, nil
	}
	file, err := os.Open(lane)
	if err != nil {
		return false, ignoreGone(err)
	}
	defer file.Close()
	err = queue.lock(file, syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}

// Finished is the run saying one more of its mutants is done.
func (seat *Seat) Finished() {
	seat.ticket.done++
	seat.keep()
}

// Leave takes the run out of the queue and lets the next one have the
// lane. Leaving twice is leaving once. It reports any trouble the run had
// writing its ticket.
//
// A run that ran to its end leaves how long it took, which is what the
// next run of its tree is expected to take. A bench is not such a run.
func (seat *Seat) Leave(completed bool) error {
	if seat.file == nil {
		return seat.trouble
	}
	var took error
	timed := completed && !seat.ticket.bench
	if timed && !seat.ticket.started.IsZero() {
		took = seat.queue.keepTook(seat.ticket.timedAs(),
			seat.queue.now().Sub(seat.ticket.started))
	}
	seat.abandon()
	removed := os.Remove(seat.queue.path(seat.ticket.name))
	closed := seat.file.Close()
	seat.file = nil
	// the lane goes last, so the next run's look no longer finds the
	// ticket of a run that has let go of its lane
	laneClosed := seat.release()
	return errors.Join(seat.trouble, took, removed, closed, laneClosed)
}

// stand reads the queue as the run with that ticket sees it. Tickets of
// runs that have ended are cleared as they are found. With no name it is
// the queue as anyone sees it.
func (queue Queue) stand(mine string) (Standing, error) {
	entries, err := os.ReadDir(queue.dir)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	most := queue.mostOpen()
	least, note := queue.leastOpen(most)
	standing := Standing{kind: queue.kind(), lanes: max(queue.lanes, least),
		most: most, note: note, now: queue.now()}
	for _, entry := range entries {
		live, err := queue.look(entry, &standing)
		if err != nil {
			return standing, err
		}
		if live != nil {
			standing.place(*live, mine)
		}
	}
	return standing, err
}

// look reads one entry of the folder: a ticket, if it is the ticket of a
// run still in the queue, and nothing otherwise. A dead ticket is
// removed, and so is a ticket left half made.
func (queue Queue) look(entry fs.DirEntry, standing *Standing) (*ticket,
	error) {
	name := entry.Name()
	if strings.HasPrefix(name, joiningLead) {
		return nil, queue.clearJoining(entry)
	}
	ticketName, isTicket := strings.CutSuffix(name, ticketEnd)
	if !isTicket {
		return nil, nil
	}
	file, err := os.Open(queue.path(ticketName))
	if err != nil {
		return nil, ignoreGone(err)
	}
	defer file.Close()
	if err := queue.lock(file, syscall.LOCK_NB); err == nil {
		return nil, queue.clearDead(file, ticketName, standing)
	} else if !errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, err
	}
	text, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	live := readTicket(ticketName, string(text))
	live.took = queue.took(live.timedAs())
	return &live, nil
}

// clearDead removes the ticket of a run that ended without leaving, and
// what the run left behind it, saying so in the standing. A ticket that
// cannot be read leaves nothing to clear but itself. A queue only read
// clears nothing.
func (queue Queue) clearDead(file *os.File, name string,
	standing *Standing) error {
	if queue.reading {
		return nil
	}
	text, _ := io.ReadAll(file)
	dead := readTicket(name, string(text))
	if said := queue.tidy(dead); said != "" {
		standing.cleared = append(standing.cleared, said)
	}
	removed := os.Remove(file.Name())
	return ignoreGone(removed)
}

// tidy removes the folder a dead run left behind and says what it did.
// It removes only what has the shape of a run's own folder: a path from
// the root, of a folder and not a link, whose name begins as the queue
// was told its runs' folders do.
//
// Anything else is left and said to be. A run that left nothing, or a
// queue told of no folders, is passed over.
func (queue Queue) tidy(dead ticket) string {
	if dead.leaves == "" || queue.leftovers == "" {
		return ""
	}
	// the shape of the name is judged before the disk is asked, so a
	// path from no root is never read against this process's folder
	base := filepath.Base(dead.leaves)
	alone := fmt.Sprintf("left %s alone: pid %d's ticket named it, and "+
		"it is not that run's folder", dead.leaves, dead.pid)
	if !filepath.IsAbs(dead.leaves) ||
		filepath.Clean(dead.leaves) != dead.leaves ||
		!strings.HasPrefix(base, queue.leftovers) {
		return alone
	}
	info, err := os.Lstat(dead.leaves)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ""
	case err != nil || !info.IsDir() || !marked(dead):
		return alone
	}
	if err := os.RemoveAll(dead.leaves); err != nil {
		return fmt.Sprintf("could not clear %s, left by pid %d: %v",
			dead.leaves, dead.pid, err)
	}
	return fmt.Sprintf("cleared %s, left by pid %d", dead.leaves,
		dead.pid)
}

// marked is whether the dead run's folder holds the mark of its ticket.
func marked(dead ticket) bool {
	mark, err := os.ReadFile(filepath.Join(dead.leaves, runMark))
	return err == nil && string(mark) == dead.name
}

// clearJoining removes a ticket left half made by a run that died making
// it: one older than any making takes, and whose lock nobody holds. A run
// stopped while it made one, a laptop asleep, still holds it. A queue
// only read clears nothing.
func (queue Queue) clearJoining(entry fs.DirEntry) error {
	if queue.reading {
		return nil
	}
	info, err := entry.Info()
	if err != nil {
		return ignoreGone(err)
	}
	if queue.now().Sub(info.ModTime()) < staleJoining {
		return nil
	}
	path := filepath.Join(queue.dir, entry.Name())
	file, err := os.Open(path)
	if err != nil {
		return ignoreGone(err)
	}
	defer file.Close()
	if err := queue.lock(file, syscall.LOCK_NB); err != nil {
		return nil
	}
	return ignoreGone(os.Remove(path))
}

// mostOpen is the most lanes the queue opens: what the file named most in
// its folder says, a count of one up to the queue's own most, or with no
// such file, or one that does not say a count, the queue's own most.
//
// Whoever looks after the machine writes it to lower the most; one keeps
// the queue to a single lane. A count above the queue's own is its own.
func (queue Queue) mostOpen() int {
	// a file that cannot be read says nothing, and nothing is no count
	text, _ := os.ReadFile(filepath.Join(queue.dir, mostFile))
	said := strings.TrimSpace(string(text))
	most, unread := strconv.Atoi(said)
	if unread != nil || most < oneLane {
		return queue.most
	}
	// it lowers the most and never raises it
	return min(most, queue.most)
}

// mostFile is the file in a queue's folder that says the most lanes it
// opens.
const mostFile = "most" // defined here

// leastOpen is the fewest lanes the queue keeps open, which a run first
// in line takes at once without measuring: what the file named least in
// its folder says, a count of one to three, held to the most. With no
// such file it is one lane.
//
// A file that cannot be read, or does not say a count of one to three,
// is passed over, and the second thing returned says so. So does a count
// above the most, which is held to it.
func (queue Queue) leastOpen(most int) (int, string) {
	text, err := os.ReadFile(filepath.Join(queue.dir, leastFile))
	if errors.Is(err, fs.ErrNotExist) {
		return oneLane, ""
	}
	if err != nil {
		return oneLane, fmt.Sprintf(leastUnread, queue.kind(), err)
	}
	said := strings.TrimSpace(string(text))
	least, unread := strconv.Atoi(said)
	if unread != nil || least < oneLane || least > mostLanes {
		return oneLane, fmt.Sprintf(leastNotACount, queue.kind(), said)
	}
	if least > most {
		return most, fmt.Sprintf(leastAboveMost, queue.kind(), least, most,
			plural(most, "lane"))
	}
	return least, ""
}

// leastFile is the file in a queue's folder that says the fewest lanes it
// keeps open.
const leastFile = "least" // defined here

// what a queue says of a least file it passes over or holds to the most.
const (
	leastUnread = "the %s queue's least file could not be read, so one " +
		"lane is kept open: %v"
	leastNotACount = "the %s queue's least file says %q, which is not " +
		"1, 2 or 3, so one lane is kept open"
	leastAboveMost = "the %s queue's least of %d is above its most of " +
		"%d, so it keeps %s open"
)

// ignoreGone is the error of reaching a file, nothing when another run
// removed it first.
func ignoreGone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Look is the queue as anyone sees it: who is running and who waits.
func (queue Queue) Look() (Standing, error) {
	return queue.stand("")
}
