package lanes

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// the machine of the priority measure tests, defined here: a load well
// under the cores and most of the memory free.
const (
	roomyLoad  = 1.0             // defined here: a load of one
	roomyCores = 16              // defined here: the cores of the machine the lanes were built on
	roomyFree  = 80              // defined here: a percentage of memory free
	roomyWait  = 5 * time.Second // defined here: as long as a test waits for anything
)

// roomyMachine is the machine's own locks and files, a load with room for
// another lane, a wait between looks that is over at once, and something
// to do at its first look.
type roomyMachine struct {
	System
	mu    sync.Mutex
	looks int
	first func()
}

// Load is a machine with room, after what the test asked at the first
// look.
func (machine *roomyMachine) Load() (float64, int, int, error) {
	machine.mu.Lock()
	machine.looks++
	then := machine.first
	machine.first = nil
	machine.mu.Unlock()
	if then != nil {
		then()
	}
	return roomyLoad, roomyCores, roomyFree, nil
}

// After is a wait between looks that is over at once, and the machine's
// own for any other.
func (machine *roomyMachine) After(span time.Duration) <-chan time.Time {
	if span != sampleEvery {
		return machine.System.After(span)
	}
	over := make(chan time.Time, 1)
	over <- time.Time{}
	return over
}

// looked is how many times the machine was looked at.
func (machine *roomyMachine) looked() int {
	machine.mu.Lock()
	defer machine.mu.Unlock()
	return machine.looks
}

func TestAPriorityWaiterTakesALaneFreedWhileItMeasures(t *testing.T) {
	dir := priorityFixture(t)
	machine := &roomyMachine{System: Machine()}
	folder := filepath.Join(dir, "tests")
	queue := At(folder, machine).Prioritizing(testPriorityPolicy(t, dir))
	running, err := queue.Join(Commanding(dir, "running"))
	if err != nil {
		t.Fatal(err)
	}
	defer running.Leave(false)
	if err := running.Wait(context.Background(), func(Standing) {}); err != nil {
		t.Fatal(err)
	}
	waiting, err := queue.Join(Commanding(dir, "waiting"))
	if err != nil {
		t.Fatal(err)
	}
	defer waiting.Leave(false)
	machine.first = func() { running.Leave(false) }
	ctx, stop := context.WithTimeout(context.Background(), roomyWait)
	defer stop()
	var told []Standing
	err = waiting.Wait(ctx, func(standing Standing) {
		told = append(told, standing)
	})
	_, noSecond := os.Stat(filepath.Join(folder, "lane-2"))
	if err != nil || machine.looked() != 1 || len(told) != 0 ||
		!errors.Is(noSecond, fs.ErrNotExist) {
		t.Fatalf("a lane freed at the first look: %v, %d looks, told %d "+
			"times, second lane: %v", err, machine.looked(), len(told),
			noSecond)
	}
}

func TestAntiAPriorityWaiterOpensALaneWhenNoneComesFree(t *testing.T) {
	dir := priorityFixture(t)
	machine := &roomyMachine{System: Machine()}
	folder := filepath.Join(dir, "tests")
	queue := At(folder, machine).Prioritizing(testPriorityPolicy(t, dir))
	running, err := queue.Join(Commanding(dir, "running"))
	if err != nil {
		t.Fatal(err)
	}
	defer running.Leave(false)
	if err := running.Wait(context.Background(), func(Standing) {}); err != nil {
		t.Fatal(err)
	}
	waiting, err := queue.Join(Commanding(dir, "waiting"))
	if err != nil {
		t.Fatal(err)
	}
	defer waiting.Leave(false)
	ctx, stop := context.WithTimeout(context.Background(), roomyWait)
	defer stop()
	err = waiting.Wait(ctx, func(Standing) {})
	if err != nil || machine.looked() != samples || waiting.lane == nil {
		t.Fatalf("a measure with no lane freed: %v, %d looks", err,
			machine.looked())
	}
}
