package lanes

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/janearc/game/internal/count"
)

// A lane is a lock file in the queue's folder, lane-1 and on. A run in a
// lane holds its lock, so the system and not a ticket's text decides that
// no two runs ever share one; the system lets go of it however the run
// ends.
//
// Tickets say who is in line and how far along; the locks say who runs.
const laneLead = "lane-" // defined here: a lane's lock file begins so

// lanePath is the lock file of the lane at that place, counted from one.
func (queue Queue) lanePath(at int) string {
	return filepath.Join(queue.dir, laneLead+strconv.Itoa(at))
}

// waking is a wait for a lock, made once and waited on until it gives:
// the lock on a lane, which the run keeps, or on the ticket ahead, which
// is only the waking.
type waking struct {
	path   string
	result chan grabbed
}

// grabbed is a lock had, on its file, or why it was not.
type grabbed struct {
	file *os.File
	err  error
}

// Wait holds the run until it has a lane. While it waits, tell is told
// where it stands: when it starts waiting, each time a run ahead of it
// ends, now and then between, and once more when its lane opens.
//
// A run that never waits is told nothing, unless the machine was measured
// for another lane for it. A run stopped while it waits takes no lane.
func (seat *Seat) Wait(ctx context.Context, tell func(Standing)) error {
	err := seat.wait(ctx, tell)
	if err != nil {
		seat.abandon()
		err = errors.Join(err, seat.release())
	}
	return err
}

// release lets go of the run's lane, if it has one.
func (seat *Seat) release() error {
	if seat.lane == nil {
		return nil
	}
	lane := seat.lane
	seat.lane = nil
	return lane.Close()
}

// wait is Wait until it ends, either way.
func (seat *Seat) wait(ctx context.Context, tell func(Standing)) error {
	if seat.queue.priority != nil {
		return seat.waitPriority(ctx, tell)
	}
	began := seat.queue.now()
	for told := false; ; told = true {
		standing, err := seat.queue.stand(seat.ticket.name)
		if err != nil {
			return err
		}
		seat.hush(&standing)
		if seat.lane == nil {
			if err := seat.claim(ctx, &standing); err != nil {
				return err
			}
		}
		if seat.lane != nil {
			// a wait it made for the first lane is given up, so
			// it holds one lane and no other
			seat.abandon()
			return seat.start(standing, began, told, tell)
		}
		tell(standing)
		if err := seat.await(ctx, standing); err != nil {
			return err
		}
	}
}

// hush takes the note off a standing that carries the one the run last
// told, so that a note on the queue's files is said once and said again
// only when it changes.
func (seat *Seat) hush(standing *Standing) {
	if standing.note == seat.noted {
		standing.note = ""
		return
	}
	seat.noted = standing.note
}

// claim takes a lane for the run when one is its to take: it waits behind
// nobody and a lane the queue keeps open is free; or every lane kept open
// is taken, the queue has opened fewer than it may, and the machine is
// measured to have room for another.
func (seat *Seat) claim(ctx context.Context, standing *Standing) error {
	if !standing.first() {
		return nil
	}
	at, err := seat.take(standing.lanes)
	if err != nil || at != noLane || !standing.mayOpen() {
		return err
	}
	if done, err := seat.tryAgain(ctx, standing); done || err != nil {
		return err
	}
	return seat.open(ctx, standing)
}

// tryAgain is the run's second try at the lanes kept open, a moment on.
// A wait another run gave up holds the first lane for an instant when it
// is let go, and the second try takes it, where a measure would spend a
// minute first. It says whether the run is done: stopped, or in a lane.
func (seat *Seat) tryAgain(ctx context.Context, standing *Standing) (bool,
	error) {
	select {
	case <-ctx.Done():
		return true, nil
	case <-seat.queue.system.After(tryAgainAfter):
	}
	at, err := seat.take(standing.lanes)
	return at != noLane, err
}

// open measures the machine for another lane for the run and takes it
// when there is room. A lane kept open that comes free while it measures
// is taken at once and the measure is given up, for a lane free is
// never left idle for a minute's looks.
func (seat *Seat) open(ctx context.Context, standing *Standing) error {
	free := func() (bool, error) {
		at, err := seat.take(standing.lanes)
		return at != noLane, err
	}
	if _, err := seat.queue.measure(ctx, standing, free); err != nil ||
		!standing.opened {
		return err
	}
	// a lane open from the first may have come free while it measured;
	// that one is taken before another is opened
	at, err := seat.take(standing.most)
	switch {
	case err != nil:
		return err
	case at == noLane:
		standing.opened = false
		standing.measured = fmt.Sprintf("the machine has room, but "+
			"all %d %s lanes are taken", standing.most,
			standing.kind)
	case at <= standing.lanes:
		standing.opened, standing.measured = false, ""
	}
	return nil
}

// noLane is the place of no lane: lanes are counted from one, so it is
// a count of nothing.
const noLane = count.Nothing

// tryAgainAfter is how long a run waits before its second try at the
// lanes, defined here: far longer than a lock is held to let it go, and
// nothing beside a minute's measure.
const tryAgainAfter = 100 * time.Millisecond

// take takes the first free lane of those up to the one given, and says
// which it had, or noLane.
func (seat *Seat) take(upTo int) (int, error) {
	for at := count.One; at <= upTo; at++ {
		file, err := seat.lockLane(at)
		if err != nil {
			return noLane, err
		}
		if file != nil {
			seat.lane = file
			return at, nil
		}
	}
	return noLane, nil
}

// free is whether a lane among the first upTo is free now. It takes none:
// it locks the lane to see and lets go at once.
func (seat *Seat) free(upTo int) (bool, error) {
	for at := count.One; at <= upTo; at++ {
		file, err := seat.lockLane(at)
		if err != nil || file != nil {
			return file != nil, errors.Join(err, closed(file))
		}
	}
	return false, nil
}

// closed is the closing of a file that may be none, which lets go of its
// lock.
func closed(file *os.File) error {
	if file == nil {
		return nil
	}
	return file.Close()
}

// lockLane locks the lane at that place without waiting, and gives its
// file, or none when another run holds it.
func (seat *Seat) lockLane(at int) (*os.File, error) {
	file, err := os.OpenFile(seat.queue.lanePath(at),
		os.O_RDWR|os.O_CREATE, fileMode)
	if err != nil {
		return nil, err
	}
	err = seat.queue.lock(file, syscall.LOCK_NB)
	if err == nil {
		return file, nil
	}
	closeErr := file.Close()
	if !errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, errors.Join(err, closeErr)
	}
	return nil, closeErr
}

// start is the run in its lane: it says when it started, and is told so
// when it waited or was opened a lane.
func (seat *Seat) start(standing Standing, began time.Time, told bool,
	tell func(Standing)) error {
	seat.waited = seat.queue.now().Sub(began)
	seat.ticket.started = seat.queue.now()
	if told || standing.opened {
		standing.taken, standing.waited = true, seat.waited
		tell(standing)
	}
	return seat.say()
}

// await blocks until the run may look again: the run at the head of the
// line until the first lane is free, which it then holds, and any other
// until the ticket ahead lets go of its lock. It ends too when the run is
// stopped, or it is time to tell again; the wait goes on next time.
//
// A run at the head of a queue that keeps more lanes than one open looks
// at the others every laneRecheck as well, and ends when it has taken one.
func (seat *Seat) await(ctx context.Context, standing Standing) error {
	path, keeps := seat.queue.lanePath(count.One), true
	if !standing.first() {
		path, keeps = seat.queue.path(standing.front().name), false
	}
	waking, err := seat.wakingOn(path)
	if err != nil || waking == nil {
		return err
	}
	retell := seat.queue.system.After(retellEvery)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case got := <-waking.result:
			return seat.woken(got, keeps)
		case <-retell:
			return nil
		case <-seat.rechecking(standing):
			at, err := seat.take(standing.lanes)
			if err != nil || at != noLane {
				return err
			}
		}
	}
}

// woken is the end of a wait on a lock that was given: the lane, when it
// is one the run keeps, and nothing but the trouble otherwise.
func (seat *Seat) woken(got grabbed, keeps bool) error {
	seat.waking = nil
	if keeps && got.err == nil {
		seat.lane = got.file
	} else if got.err == nil {
		return got.file.Close()
	}
	return got.err
}

// laneRecheck is how often a run first in line looks at the lanes after
// the first, when the queue keeps more than one open. It is defined here:
// a lane freed is taken within about a second, and a look at a few lock
// files each second costs nothing.
const laneRecheck = time.Second

// rechecking is the time of the run's next look at the lanes after the
// first, or never, for a run that is not first in line or a queue that
// keeps one lane, which the run is woken on.
func (seat *Seat) rechecking(standing Standing) <-chan time.Time {
	if !standing.first() || standing.lanes <= oneLane {
		return nil
	}
	return seat.queue.system.After(laneRecheck)
}

// wakingOn is the run's wait for the lock at that path: the one it has,
// when it is the same, or one made now. A ticket ahead that is gone needs
// no wait.
func (seat *Seat) wakingOn(path string) (*waking, error) {
	if seat.waking != nil && seat.waking.path == path {
		return seat.waking, nil
	}
	seat.abandon()
	// a lane's file is made by take before any run waits on it, and a
	// ticket's by its run; one gone is looked at again
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	seat.waking = &waking{path: path, result: make(chan grabbed, count.One)}
	go seat.queue.grab(file, seat.waking.result)
	return seat.waking, nil
}

// grab waits for the file's lock and gives it on result.
func (queue Queue) grab(file *os.File, result chan<- grabbed) {
	err := queue.lock(file, count.Nothing)
	if err != nil {
		err = errors.Join(err, file.Close())
	}
	result <- grabbed{file: file, err: err}
}

// abandon lets go of a wait the run no longer has: whatever it is given,
// it gives up at once, so a lane it comes to is free again.
func (seat *Seat) abandon() {
	if seat.waking == nil {
		return
	}
	go drop(seat.waking.result)
	seat.waking = nil
}

// drop gives up the lock a wait was given.
func drop(result <-chan grabbed) {
	got := <-result
	if got.err == nil {
		// the run that asked has gone, so there is no one to tell
		_ = got.file.Close()
	}
}

// measure looks at the machine samples times, sampleEvery apart, and
// opens another lane for the run when every look finds room: a load
// average under the machine's cores, and at least freeAtLeast of its
// memory free.
//
// One look without room is enough to say no. Either way the standing is
// given what was found, to be told.
//
// Between looks it asks free whether a lane kept open has come free, and
// when one has it gives up the measure and says so: freed. A lane free is
// not left idle for the rest of a minute's looks.
//
// A run stopped while it measures opens nothing; its wait ends as it
// next waits.
func (queue Queue) measure(ctx context.Context, standing *Standing,
	free func() (bool, error)) (bool, error) {
	highest, lowest := math.Inf(belowNothing), math.MaxInt
	for at := range samples {
		average, spare, room := queue.glance(standing)
		if !room {
			return false, nil
		}
		highest, lowest = max(highest, average), min(lowest, spare)
		if at == count.Last(samples) {
			break
		}
		if over, freed, err := queue.pause(ctx, free); over {
			return freed, err
		}
	}
	standing.opened = true
	standing.measured = fmt.Sprintf("another %s lane opened: for %s "+
		"the load stayed under the cores, at most %.1f, and at least "+
		"%d%% of memory was free", standing.kind, about(measureFor),
		highest, lowest)
	return false, nil
}

// glance is one look at the machine: the load, the memory free in
// percent, and whether there is room. A look that finds none, or cannot
// be made, is said in the standing.
func (queue Queue) glance(standing *Standing) (float64, int, bool) {
	average, cores, spare, err := queue.system.Load()
	switch {
	case err != nil:
		standing.measured = unmeasured + err.Error()
		return average, spare, false
	case average >= float64(cores) || spare < freeAtLeast:
		standing.measured = fmt.Sprintf(busyMachine, standing.kind,
			average, cores, spare)
		return average, spare, false
	}
	return average, spare, true
}

// pause is the wait between two looks. It says whether the measure is
// over, because the run was stopped or a lane came free, and which of
// the two: freed, or trouble finding out.
func (queue Queue) pause(ctx context.Context, free func() (bool, error)) (
	over, freed bool, err error) {
	select {
	case <-ctx.Done():
		return true, false, nil
	case <-queue.system.After(sampleEvery):
	}
	freed, err = free()
	return freed || err != nil, freed, err
}

// belowNothing is the sign math.Inf is given for minus infinity, defined
// by math.Inf: the most load seen starts below any load.
const belowNothing = -1

// what a run is told when its measure finds no room: the machine could
// not be read, or it is busy.
const (
	unmeasured  = "could not measure the machine for another lane: "
	busyMachine = "no other %s lane: the machine is busy, at a load of " +
		"%.1f on %d cores, with %d%% of its memory free"
)

// the measure of a machine with room for another lane, defined here:
// twelve looks five seconds apart, the first at once and the last 55
// seconds on, each with the load under the cores and half the memory
// free; and at most three lanes in all.
const (
	measureFor  = time.Minute     // defined here: long enough to see a load
	sampleEvery = 5 * time.Second // defined here: twelve looks a minute
	samples     = int(measureFor / sampleEvery)
	freeAtLeast = 50 // defined here: half the memory free, in percent
	mostLanes   = 3  // defined here: one lane and two more at most
)
