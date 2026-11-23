package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/lanes"
)

// taken is a lane of that kind taken for the test, let go when it ends.
func taken(t *testing.T, kind string) *lane {
	t.Helper()
	var errs bytes.Buffer
	held, err := takeLane(context.Background(), kind, lanes.Of("/x"),
		&errs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(afterward{held: held}.after)
	return held
}

// afterward is a lane to let go when a test ends.
type afterward struct{ held *lane }

// after lets the lane go.
func (done afterward) after() { done.held.after(nil) }

// a run started inside a held lane of its kind runs in it: it does not
// queue behind the run that started it.
func TestARunInsideAHeldLaneTakesNoOther(t *testing.T) {
	freshHome(t)
	taken(t, testsLane)
	startedWith(t, os.Getenv(laneMark))
	var errs bytes.Buffer
	inner, err := takeLane(shortly(t), testsLane, lanes.Of("/y"), &errs)
	if err != nil || inner.seat != nil {
		t.Fatalf("a run inside a held lane: %v, seat %v", err, inner)
	}
	inner.after(nil)
	if got, _ := board(t); !strings.Contains(got,
		"tests: 1 lane, 1 running, 0 waiting") {
		t.Fatalf("the borrowed lane let go of its parent's:\n%s", got)
	}
}

// the anti-test: a second run of the same kind in this game, which was
// not started under the mark, waits behind the first, so the test above
// can fail. A game's own runs take turns: its mark is for what it starts.
func TestAntiARunWithNoMarkWaitsForTheLane(t *testing.T) {
	freshHome(t)
	taken(t, testsLane)
	var errs bytes.Buffer
	_, err := takeLane(shortly(t), testsLane, lanes.Of("/y"), &errs)
	if err == nil || !strings.Contains(err.Error(), "stopped while waiting") {
		t.Fatalf("a run with no mark: %v", err)
	}
}

// a mark left by a run that has ended names a lane no one holds, and a
// run that finds it queues and takes the lane itself.
func TestAMarkOfALaneNoOneHoldsIsPassedOver(t *testing.T) {
	home := freshHome(t)
	lane := filepath.Join(lanesUnder(t, home), testsLane, "lane-1")
	startedWith(t, testsLane+"="+lane)
	held := taken(t, testsLane)
	if held.seat == nil {
		t.Fatal("a stale mark was trusted")
	}
}

// a lane of another kind held is no lane of this one: the run takes its
// own, after the one it is inside.
func TestAMarkOfAnotherKindTakesItsOwnLane(t *testing.T) {
	freshHome(t)
	taken(t, testsLane)
	gpu := taken(t, gpuLane)
	if gpu.seat == nil {
		t.Fatal("a gpu run took the tests lane for its own")
	}
	if !strings.Contains(os.Getenv(laneMark), testsLane+"=") ||
		!strings.Contains(os.Getenv(laneMark), gpuLane+"=") {
		t.Fatalf("the mark of two lanes: %q", os.Getenv(laneMark))
	}
}

// a lane let go is out of the mark: another run may hold it next, and
// what this game starts after must not take that run's lane for its own.
func TestALaneLetGoLeavesTheMark(t *testing.T) {
	freshHome(t)
	tests := taken(t, testsLane)
	gpu := taken(t, gpuLane)
	gpu.after(nil)
	if marked := os.Getenv(laneMark); strings.Contains(marked, gpuLane+"=") ||
		!strings.Contains(marked, testsLane+"=") {
		t.Fatalf("after the gpu lane is let go: %q", marked)
	}
	tests.after(nil)
	if marked, set := os.LookupEnv(laneMark); set {
		t.Fatalf("after every lane is let go: %q", marked)
	}
}

// a game started inside a gpu lane refuses the tests lane, which comes
// before it: taking it would hold the two in the order a check does not,
// and two runs could each wait on the other.
func TestALaneBeforeTheOneHeldIsRefused(t *testing.T) {
	freshHome(t)
	taken(t, gpuLane)
	startedWith(t, os.Getenv(laneMark))
	var errs bytes.Buffer
	_, err := takeLane(shortly(t), testsLane, lanes.Of("/y"), &errs)
	if err == nil || !strings.Contains(err.Error(),
		"inside a gpu lane, and the tests lane comes before it") {
		t.Fatalf("the tests lane inside a gpu lane: %v", err)
	}
}

// the anti-test: a gpu mark whose lane no one holds refuses nothing, and
// the tests lane is taken as any run takes it.
func TestAntiAGPUMarkNoOneHoldsRefusesNothing(t *testing.T) {
	home := freshHome(t)
	gpu := filepath.Join(lanesUnder(t, home), gpuLane, "lane-1")
	startedWith(t, gpuLane+"="+gpu)
	if held := taken(t, testsLane); held.seat == nil {
		t.Fatal("the tests lane was not taken")
	}
}

// a borrowed lane counts its mutants without a seat to tell.
func TestABorrowedLaneCountsWithNoSeat(t *testing.T) {
	var seen []string
	borrowed := &lane{kind: testsLane}
	borrowed.counting(kept{seen: &seen}.record)("one")
	if len(seen) != len([]string{"one"}) {
		t.Fatalf("a borrowed lane recorded %v", seen)
	}
}

// kept keeps what it is given.
type kept struct{ seen *[]string }

// record keeps one more.
func (keep kept) record(made string) {
	*keep.seen = append(*keep.seen, made)
}
