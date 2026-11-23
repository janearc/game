package lanes_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
	"go.uber.org/mock/gomock"
)

// firang is a command a run in a lane can be, as it was typed.
const firang = "./bin/firang draws --numbers numbers.yaml"

// commanding joins the queue as a run of a command and takes the lane.
func commanding(t *testing.T, queue lanes.Queue, dir string) *lanes.Seat {
	t.Helper()
	seat, err := queue.Join(lanes.Commanding(dir, firang))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(leaver{seat: seat}.leave)
	if err := seat.Wait(patient(t), nothingToSay); err != nil {
		t.Fatal(err)
	}
	return seat
}

func TestAQueueAtMostOneNeverMeasures(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, _ := queueOn(t, play)
	queue = queue.AtMost(count.One)
	running(t, queue, "/first")
	got := told(t, seated(t, queue, "/second"))
	if play.looked() != count.Nothing || strings.Contains(got, "opened") {
		t.Fatalf("a queue of one lane looked %d times:\n%s",
			play.looked(), got)
	}
}

// the anti-test: the same queue with its own most opens another lane.
func TestAntiAQueueOfItsOwnMostMeasures(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, _ := queueOn(t, play)
	running(t, queue, "/first")
	second := seated(t, queue, "/second")
	if err := second.Wait(patient(t), nothingToSay); err != nil {
		t.Fatal(err)
	}
	if play.looked() == count.Nothing {
		t.Fatal("a queue that may open lanes did not measure")
	}
}

// a most below one is one, and one above the lanes' own is theirs.
func TestAtMostIsHeldBetweenOneAndThree(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, _ := queueOn(t, play)
	none := queue.AtMost(count.Nothing)
	running(t, none, "/first")
	if got := told(t, seated(t, none, "/second")); play.looked() !=
		count.Nothing {
		t.Fatalf("a most of nothing measured:\n%s", got)
	}
	plenty, _ := queueOn(t, play)
	plenty = plenty.AtMost(manyCores)
	running(t, plenty, "/one")
	for _, tree := range []string{"/two", "/three"} {
		seat := seated(t, plenty, tree)
		if err := seat.Wait(patient(t), nothingToSay); err != nil {
			t.Fatal(err)
		}
	}
	looks := play.looked()
	got := told(t, seated(t, plenty, "/four"))
	if play.looked() != looks || !strings.Contains(got,
		"3 runs ahead of you") {
		t.Fatalf("a most of many opened a fourth lane:\n%s", got)
	}
}

func TestACommandsTicketSaysTheCommandAndItsTree(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	commanding(t, queue, "/trees/firang")
	got := board(t, queue)
	if !strings.Contains(got, "running: "+firang+" in /trees/firang, pid ") {
		t.Fatalf("a command's run on the board:\n%s", got)
	}
}

// a command is timed apart from its tree: a run of the tree is not told
// how long the command took, and the command's next run is.
func TestACommandIsTimedApartFromItsTree(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	seat := commanding(t, queue, "/trees/firang")
	play.pass(ranFor)
	if err := seat.Leave(true); err != nil {
		t.Fatal(err)
	}
	running(t, queue, "/trees/other")
	if _, err := queue.Join(lanes.Of("/trees/firang")); err != nil {
		t.Fatal(err)
	}
	again, err := queue.Join(lanes.Commanding("/trees/firang", firang))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(leaver{seat: again}.leave)
	got := board(t, queue)
	if strings.Count(got, "its last run took 9m") != count.One ||
		!strings.Contains(got, firang+" in /trees/firang, pid ") {
		t.Fatalf("the command's time on the board:\n%s", got)
	}
}

// a tree's run keeps its time under the tree alone, as runs before
// commands did, so the times those kept are still read.
func TestATreesTimeIsKeptUnderTheTreeAlone(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	finished(t, play, queue, "/trees/slayer", ranFor)
	kept, err := filepath.Glob(filepath.Join(dir, "took", "*"))
	if err != nil || len(kept) != count.One {
		t.Fatalf("times kept: %v, %v", kept, err)
	}
	text, err := os.ReadFile(kept[count.First])
	if err != nil || string(text) != "took 9m0s\ndir /trees/slayer\n" {
		t.Fatalf("the time kept reads %q, %v", text, err)
	}
}

func TestALaneIsNamedOnlyOnceItIsHeld(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	waiting, err := queue.Join(lanes.Of("/tree"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(leaver{seat: waiting}.leave)
	if waiting.Lane() != "" {
		t.Fatalf("a run with no lane names %q", waiting.Lane())
	}
	if err := waiting.Wait(patient(t), nothingToSay); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "lane-1"); waiting.Lane() != want {
		t.Fatalf("the run's lane is %q, want %q", waiting.Lane(), want)
	}
}

// a lane a run holds is held, and once the run leaves it is not.
func TestALaneIsHeldWhileItsRunIsIn(t *testing.T) {
	t.Parallel()
	queue, _ := queueOn(t, staged(t))
	seat := running(t, queue, "/tree")
	lane := seat.Lane()
	if held, err := queue.Held(lane); !held || err != nil {
		t.Fatalf("a lane in use: held %v, %v", held, err)
	}
	if err := seat.Leave(true); err != nil {
		t.Fatal(err)
	}
	if held, err := queue.Held(lane); held || err != nil {
		t.Fatalf("a lane let go: held %v, %v", held, err)
	}
}

// what is not one of the queue's lanes is never held: another folder's
// lane, a file of the queue's that is no lane, and a lane not there.
func TestWhatIsNoLaneOfTheQueueIsNotHeld(t *testing.T) {
	t.Parallel()
	queue, dir := queueOn(t, staged(t))
	seat := running(t, queue, "/tree")
	other, _ := queueOn(t, staged(t))
	if held, err := other.Held(seat.Lane()); held || err != nil {
		t.Errorf("another queue's lane: held %v, %v", held, err)
	}
	ticket := tickets(t, dir)[count.First]
	for _, name := range []string{filepath.Join(dir, ticket),
		filepath.Join(dir, "lane-9")} {
		if held, err := queue.Held(name); held || err != nil {
			t.Errorf("%s: held %v, %v", name, held, err)
		}
	}
}

// a lock the system refuses for another reason than its being taken is
// the error, and says nothing of whether the lane is held.
func TestALaneThatCannotBeAskedIsTheError(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	running(t, queue, "/tree")
	system, _ := mocked(t)
	system.EXPECT().Flock(gomock.Any(), gomock.Any()).
		Return(syscall.EIO)
	asking := lanes.At(dir, system)
	held, err := asking.Held(filepath.Join(dir, "lane-1"))
	if held || err == nil {
		t.Fatalf("a refused lock: held %v, %v", held, err)
	}
}
