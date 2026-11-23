package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/contain"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// the kinds of run that share the machine's lanes, each with a queue of
// its own: their folders' names in game/lanes.
const (
	mutantsLane = "mutants" // defined here: game mutants and its bench
	testsLane   = "tests"   // defined here: test suites, lint and sweep
	gpuLane     = "gpu"     // defined here: what drives the GPU
)

// laneKinds is every queue, in the order game lanes shows them, which is
// the order a run takes more than one in.
var laneKinds = []string{mutantsLane, testsLane, gpuLane}

// laneMark is the variable a run that holds a lane sets for what it
// starts: each lane it holds, as KIND=LANE, joined as PATH is. A game
// started under it that finds its own kind there, with the lane still
// held, runs in that lane and does not queue behind its own parent.
const laneMark = "GAME_LANES"

// laneFolder is where the queue of that kind of run is: game/lanes in the
// user's cache folder (~/Library/Caches on macOS). Every game the user
// runs shares it, whichever agent or shell starts it. A test gives its
// game a HOME of its own, and so a queue of its own.
func laneFolder(kind string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("where the %s queue is: %w; set HOME",
			kind, err)
	}
	return filepath.Join(cache, "game", "lanes", kind), nil
}

// queueIn is the queue in that folder, on this machine. Reading it clears
// what a dead mutation run left: its own folder, which the contained run
// names as contain does.
func queueIn(dir string) lanes.Queue {
	queue := lanes.At(dir, lanes.Machine())
	return queue.Tidying(contain.Lead)
}

// queueFor is the queue of that kind in that folder. The gpu queue keeps
// to one lane: one job saturates the GPU, so the machine's room for
// another says nothing of it.
func queueFor(kind, dir string) lanes.Queue {
	queue := queueIn(dir)
	if kind == gpuLane {
		queue = queue.AtMost(count.One)
	}
	return queue
}

// lane is a run's place in a queue while game holds it, and where it
// tells what it must. A lane borrowed from the run that started this one
// has no seat of its own.
type lane struct {
	kind string
	seat *lanes.Seat
	errs io.Writer
}

// takeLane joins the queue for that kind of run and holds the run until
// it has a lane. While it waits it says on errs where the run stands. A
// run stopped while it waits leaves the queue and says so.
//
// A run started inside a lane of that kind that is still held takes no
// other: it runs in the lane its parent holds.
func takeLane(ctx context.Context, kind string, run lanes.Run,
	errs io.Writer) (*lane, error) {
	dir, err := laneFolder(kind)
	if err != nil {
		return nil, err
	}
	queue, cleanup, err := queueWithPriority(kind, dir, false)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	if inherited(queue, kind) {
		return &lane{kind: kind, errs: errs}, nil
	}
	if later := heldAfter(kind); later != "" {
		return nil, fmt.Errorf(outOfOrder, later, kind, kind, later)
	}
	seat, err := queue.JoinContext(ctx, run)
	if err != nil {
		return nil, fmt.Errorf("joining the %s queue: %w", kind, err)
	}
	held := &lane{kind: kind, seat: seat, errs: errs}
	if err := seat.Wait(ctx, held.told); err != nil {
		left := seat.Leave(false)
		if ctx.Err() != nil {
			return nil, errors.Join(fmt.Errorf(
				"stopped while waiting for a %s lane", kind), left)
		}
		return nil, errors.Join(
			fmt.Errorf("waiting for a %s lane: %w", kind, err), left)
	}
	mark(kind, seat.Lane())
	return held, nil
}

// waitForLane is takeLane for a run that is not stopped while it waits,
// telling on game's stderr where it stands.
func waitForLane(kind string, run lanes.Run) (*lane, error) {
	return takeLane(context.Background(), kind, run, os.Stderr)
}

// suiteLane is the tests lane taken for the suite of the tree here.
func suiteLane(here repo.Repo) (*lane, error) {
	suite := lanes.Of(here.Dir())
	return waitForLane(testsLane, suite)
}

// outOfOrder is the refusal of a lane taken inside a later one: the
// kind held, the kind asked for, then the two again for what to do.
const outOfOrder = "this game runs inside a %s lane, and the %s lane " +
	"comes before it: lanes are taken mutants, tests, gpu, so no two " +
	"runs wait on each other. take the %s lane outside and the %s lane " +
	"inside it, or use game test, which takes both in order"

// heldAfter is a kind of lane after this one in laneKinds that this game
// was started inside, and that is held now, or empty. Taking this kind
// then would take the lanes out of their order.
func heldAfter(kind string) string {
	at := slices.Index(laneKinds, kind)
	for _, later := range laneKinds[count.Next(at):] {
		dir, err := laneFolder(later)
		if err == nil && inherited(queueFor(later, dir), later) {
			return later
		}
	}
	return ""
}

// inherited is whether the mark names a lane of that kind that is held
// now. A mark left by a run that has ended names a lane no one holds,
// and one that cannot be asked about is not trusted. No mark names no
// lane of the queue, and Held says so.
func inherited(queue lanes.Queue, kind string) bool {
	held, err := queue.Held(markedLane(kind))
	return held && err == nil
}

// startedUnder is the mark this game was started with. Only it says a
// lane is held for this game: what this game marks itself is for the
// processes it starts, and two of its own runs of one kind take turns.
//
//ninja:vow decoy read once at start; a test sets it as a child finds it
var startedUnder = os.Getenv(laneMark)

// markedLane is the lane the mark this game was started with names for
// that kind, or empty.
func markedLane(kind string) string {
	for _, each := range filepath.SplitList(startedUnder) {
		marked, lane, found := strings.Cut(each, "=")
		if found && marked == kind {
			return lane
		}
	}
	return ""
}

// marksApart is what the mark's lanes are joined by, as PATH's are.
const marksApart = string(filepath.ListSeparator)

// mark adds the lane held for that kind to the mark, for what game
// starts from now on.
func mark(kind, lane string) {
	marks := append(markedOthers(kind), kind+"="+lane)
	joined := strings.Join(marks, marksApart)
	// the value is a lane's file name, which the machine gave and which
	// holds no NUL, the one thing Setenv refuses in it
	_ = os.Setenv(laneMark, joined)
}

// unmark takes the lane of that kind out of the mark, once it is let go:
// another run may hold that lane next.
func unmark(kind string) {
	others := markedOthers(kind)
	if count.None(len(others)) {
		os.Unsetenv(laneMark)
		return
	}
	joined := strings.Join(others, marksApart)
	// the lanes came from the environment, which holds no NUL
	_ = os.Setenv(laneMark, joined)
}

// markedOthers is the mark's lanes of every kind but that one.
func markedOthers(kind string) []string {
	var others []string
	for _, each := range filepath.SplitList(os.Getenv(laneMark)) {
		if marked, _, _ := strings.Cut(each, "="); marked != kind {
			others = append(others, each)
		}
	}
	return others
}

// told says where the run stands, a line at a time.
func (held *lane) told(standing lanes.Standing) {
	for _, line := range standing.Lines() {
		fmt.Fprintln(held.errs, line)
	}
}

// counting is record, telling the queue too of each mutant as it
// finishes, so a run waiting can be told how far this one has got.
func (held *lane) counting(record func(string)) func(string) {
	return counted{record: record, seat: held.seat}.line
}

// counted is a run's record of each finished mutant and its seat in the
// queue.
type counted struct {
	record func(string)
	seat   *lanes.Seat
}

// line records one finished mutant and tells the queue of it, when the
// run has a seat of its own to tell.
func (each counted) line(made string) {
	each.record(made)
	if each.seat != nil {
		each.seat.Finished()
	}
}

// estimated tells the queue how many mutants the run has and the longest
// it should take, when the run has a seat of its own to tell.
func (held *lane) estimated(total int, bound time.Duration) {
	if held.seat != nil {
		held.seat.Estimated(total, bound)
	}
}

// leaves tells the queue where the run's own folder is, when the run has
// a seat of its own to tell.
func (held *lane) leaves(dir string) {
	if held.seat != nil {
		held.seat.Leaves(dir)
	}
}

// after lets the next run have the lane, once the run is over with what
// it found. A run that found nothing wrong ran to its end, and leaves how
// long it took. Trouble with the queue is said, and does not change what
// the run found. A lane borrowed is its parent's to let go.
func (held *lane) after(found error) {
	if held.seat == nil {
		return
	}
	unmark(held.kind)
	if err := held.seat.Leave(found == nil); err != nil {
		fmt.Fprintf(held.errs, "lanes: %v\n", err)
	}
}

// inTestsLane is the verb holding the tests lane to its end when it runs
// in a Go module, managed by game or not, and the verb as it is anywhere
// else. lint runs staticcheck, which builds every package.
func inTestsLane(do verb) verb {
	return laned{do: do}.run
}

// laned is a verb that runs in the tests lane.
type laned struct{ do verb }

// run takes the lane, runs the verb and lets the lane go with what the
// verb found.
func (held laned) run(here repo.Repo, cfg config.Config,
	call pzm.Call) error {
	if !hasGoMod(here) {
		return held.do(here, cfg, call)
	}
	taken, err := suiteLane(here)
	if err != nil {
		return err
	}
	err = held.do(here, cfg, call)
	taken.after(err)
	return err
}

// laneBoard is game lanes: each queue, the runs in its lanes and those
// waiting for one.
func laneBoard(_ repo.Repo, cfg config.Config, out io.Writer) error {
	for _, kind := range laneKinds {
		dir, err := laneFolder(kind)
		if err != nil {
			return err
		}
		standing, err := queueFor(kind, dir).Look()
		if err != nil {
			return fmt.Errorf("reading the %s queue: %w", kind, err)
		}
		for _, line := range standing.Board() {
			fmt.Fprintln(out, line)
		}
	}
	if limit := cfg.Gomaxprocs(); count.Positive(limit) {
		fmt.Fprintf(out, "gomaxprocs: %d, from your game config\n",
			limit)
	}
	return nil
}
