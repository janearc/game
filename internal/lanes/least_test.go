package lanes_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/game/internal/count"
)

// betweenPolls is how often a run first in line looks at the lanes after
// the first, defined by the lanes.
const betweenPolls = time.Second

// the lane a queue keeps open second, and what a queue says of a least
// file it passes over, defined by the lanes.
const (
	secondLane = "lane-2"
	notACount  = "the mutants queue's least file says %q, which is not " +
		"1, 2 or 3, so one lane is kept open"
	aboveMost = "the mutants queue's least of 3 is above its most of 2, " +
		"so it keeps 2 lanes open"
)

// leastOf writes the fewest lanes a queue keeps open into its folder.
func leastOf(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.MkdirAll(dir, writable); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "least"), []byte(text),
		fileMode); err != nil {
		t.Fatal(err)
	}
}

func TestALeastOfTwoTakesTwoLanesWithoutMeasuring(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	leastOf(t, dir, "2\n")
	running(t, queue, "/first")
	running(t, queue, "/second")
	if play.looked() != count.Nothing {
		t.Fatalf("a queue that keeps two lanes measured %d times",
			play.looked())
	}
	got := board(t, queue)
	if !strings.Contains(got, "mutants: 2 lanes, 2 running, 0 waiting, "+
		"at least 2, at most 3") || !lockedNow(t, filepath.Join(dir,
		secondLane)) {
		t.Fatalf("two runs in a queue that keeps two lanes:\n%s", got)
	}
}

func TestALeastOfThreeTakesThreeLanesWithoutMeasuring(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	leastOf(t, dir, "3")
	for _, tree := range []string{"/first", "/second", "/third"} {
		running(t, queue, tree)
	}
	got := board(t, queue)
	if play.looked() != count.Nothing || !strings.Contains(got,
		"3 lanes, 3 running, 0 waiting, at least 3, at most 3") {
		t.Fatalf("three runs in a queue that keeps three lanes, %d looks:\n%s",
			play.looked(), got)
	}
}

func TestAntiALeastOfOneKeepsOneLaneAndMeasures(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"1", ""} {
		play := staged(t)
		queue, dir := queueOn(t, play)
		if text != "" {
			leastOf(t, dir, text)
		}
		running(t, queue, "/first")
		got := told(t, seated(t, queue, "/second"))
		shown := board(t, queue)
		if !strings.Contains(got, "no other mutants lane") ||
			play.looked() != count.One || strings.Contains(shown,
			"at least") || strings.Contains(shown, "least file") {
			t.Errorf("a least of %q: told %q, %d looks:\n%s", text, got,
				play.looked(), shown)
		}
	}
}

func TestALeastAboveMostIsMostAndIsSaid(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	mostOf(t, dir, "2")
	leastOf(t, dir, "3")
	running(t, queue, "/first")
	running(t, queue, "/second")
	got := told(t, seated(t, queue, "/third"))
	shown := board(t, queue)
	if play.looked() != count.Nothing || !strings.Contains(got, aboveMost) ||
		!strings.Contains(got, "2 runs ahead") || !strings.Contains(shown,
		"mutants: 2 lanes, 2 running, 1 waiting, at least 2, at most 2") ||
		!strings.Contains(shown, aboveMost) {
		t.Fatalf("a least of three above a most of two, %d looks:\n%s\n%s",
			play.looked(), got, shown)
	}
}

func TestAGarbageLeastIsPassedOverAndSaid(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"lots", "0", "-2", "4", "", "2.5"} {
		play := staged(t)
		queue, dir := queueOn(t, play)
		leastOf(t, dir, text)
		running(t, queue, "/first")
		got := told(t, seated(t, queue, "/second"))
		if !strings.Contains(got, fmt.Sprintf(notACount, text)) {
			t.Errorf("a least of %q was not said to be passed over:\n%s",
				text, got)
		}
		if shown := board(t, queue); !strings.Contains(shown,
			"mutants: 1 lane, 1 running, 1 waiting, at most 3") {
			t.Errorf("a least of %q opened a lane:\n%s", text, shown)
		}
	}
}

func TestALeastThatCannotBeReadIsPassedOverAndSaid(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	// a folder where the file should be reads as an error, not as absent
	if err := os.MkdirAll(filepath.Join(dir, "least"), writable); err != nil {
		t.Fatal(err)
	}
	running(t, queue, "/first")
	got := told(t, seated(t, queue, "/second"))
	if !strings.Contains(got, "the mutants queue's least file could not "+
		"be read, so one lane is kept open: ") {
		t.Fatalf("a least that cannot be read:\n%s", got)
	}
}

func TestAnAbsentLeastSaysNothing(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	running(t, queue, "/first")
	if got := told(t, seated(t, queue, "/second")); strings.Contains(got,
		"least") {
		t.Fatalf("a queue with no least file said:\n%s", got)
	}
}

func TestAntiAGoodLeastSaysNothingOfItself(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	leastOf(t, dir, "2")
	running(t, queue, "/first")
	running(t, queue, "/second")
	got := told(t, seated(t, queue, "/third"))
	if strings.Contains(got, "least") {
		t.Fatalf("a least that is well said something:\n%s", got)
	}
}

func TestANoteOnTheLeastFileIsSaidOnce(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	leastOf(t, dir, "lots")
	running(t, queue, "/first")
	ear, ctx := listening(twice)
	done := make(chan error, count.One)
	go waitedFor{seat: seated(t, queue, "/second"), ctx: ctx, ear: ear,
		done: done}.wait()
	within(t, ear.first)
	sendWithin(t, play.retold, play.Now())
	within(t, done)
	said := ear.all()
	if len(said) != twice || !strings.Contains(strings.Join(said[count.First],
		"\n"), "least file says") || strings.Contains(strings.Join(
		said[count.One], "\n"), "least") {
		t.Fatalf("told twice of a least file that is garbage: %q", said)
	}
}

func TestMeasuringStillOpensALaneAboveTheLeast(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	leastOf(t, dir, "2")
	running(t, queue, "/first")
	running(t, queue, "/second")
	third := seated(t, queue, "/third")
	if err := third.Wait(patient(t), nothingToSay); err != nil {
		t.Fatal(err)
	}
	got := board(t, queue)
	if play.looked() != looksAMinute || !strings.Contains(got,
		"3 running") {
		t.Fatalf("a third lane in a queue that keeps two, %d looks:\n%s",
			play.looked(), got)
	}
}

func TestAntiAMeasureAboveTheLeastIsNotSkippedWhenBusy(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	leastOf(t, dir, "2")
	running(t, queue, "/first")
	running(t, queue, "/second")
	got := told(t, seated(t, queue, "/third"))
	if play.looked() != count.One || !strings.Contains(got, "no other "+
		"mutants lane: the machine is busy") {
		t.Fatalf("a busy machine above the least, %d looks:\n%s",
			play.looked(), got)
	}
}

func TestARunFirstInLineTakesAnotherLaneKeptOpenWhenItPolls(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	leastOf(t, dir, "2")
	running(t, queue, "/first")
	second := running(t, queue, "/second")
	ear, ctx := listening(holdingOn)
	done := make(chan error, count.One)
	go waitedFor{seat: seated(t, queue, "/third"), ctx: ctx, ear: ear,
		done: done}.wait()
	within(t, ear.first)
	// the first lane stays held; the second is the one that comes free
	if err := second.Leave(false); err != nil {
		t.Fatal(err)
	}
	sendWithin(t, play.polled, play.Now())
	if err := within(t, done); err != nil {
		t.Fatalf("the run first in line when a second lane came free: %v", err)
	}
	if play.rechecked() == count.Nothing || !lockedNow(t, filepath.Join(dir,
		secondLane)) {
		t.Fatalf("the run took no second lane after %d looks at the lanes",
			play.rechecked())
	}
}

func TestAntiARunFirstInLineInAOneLaneQueueNeverPolls(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, _ := queueOn(t, play)
	running(t, queue, "/first")
	ear, ctx := listening(twice)
	done := make(chan error, count.One)
	go waitedFor{seat: seated(t, queue, "/second"), ctx: ctx, ear: ear,
		done: done}.wait()
	within(t, ear.first)
	sendWithin(t, play.retold, play.Now())
	within(t, done)
	if play.rechecked() != count.Nothing {
		t.Fatalf("a queue of one lane looked at its lanes %d times",
			play.rechecked())
	}
}

func TestAntiARunBehindTheHeadNeverPolls(t *testing.T) {
	t.Parallel()
	play := staged(t)
	queue, dir := queueOn(t, play)
	leastOf(t, dir, "2")
	running(t, queue, "/first")
	running(t, queue, "/second")
	seated(t, queue, "/third")
	ear, ctx := listening(twice)
	done := make(chan error, count.One)
	go waitedFor{seat: seated(t, queue, "/fourth"), ctx: ctx, ear: ear,
		done: done}.wait()
	within(t, ear.first)
	sendWithin(t, play.retold, play.Now())
	within(t, done)
	if play.rechecked() != count.Nothing {
		t.Fatalf("a run behind the head looked at the lanes %d times",
			play.rechecked())
	}
}

// a lane that comes free while a run measures is taken at the next look,
// not after all twelve.
func TestALaneFreedMidMeasureIsTakenAtTheNextLook(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, dir := queueOn(t, play)
	first := running(t, queue, "/first")
	play.onLook(laterLook, leaving{first}.leave)
	ear, _ := listening(holdingOn)
	second := seated(t, queue, "/second")
	if err := second.Wait(patient(t), ear.tell); err != nil {
		t.Fatal(err)
	}
	if play.looked() != laterLook || len(play.waitsBetween()) != laterLook {
		t.Fatalf("a lane freed at look %d was taken after %d looks and %d "+
			"waits", laterLook, play.looked(), len(play.waitsBetween()))
	}
	_, err := os.Stat(filepath.Join(dir, secondLane))
	if heard := ear.all(); len(heard) != count.Nothing || !errors.Is(err,
		fs.ErrNotExist) {
		t.Fatalf("a run that took the first lane was told %q, and opened "+
			"a second: %v", heard, err)
	}
}

func TestAntiAMeasureWithEveryLaneStillTakenRunsItsMinute(t *testing.T) {
	t.Parallel()
	play := staged(t)
	play.loading(roomy)
	queue, _ := queueOn(t, play)
	running(t, queue, "/first")
	second := seated(t, queue, "/second")
	if err := second.Wait(patient(t), nothingToSay); err != nil {
		t.Fatal(err)
	}
	if play.looked() != looksAMinute || len(play.waitsBetween()) !=
		looksAMinute-count.One {
		t.Fatalf("a measure that found no lane free looked %d times and "+
			"waited %d", play.looked(), len(play.waitsBetween()))
	}
}

// laterLook is the look of a measure at which a lane comes free in a
// test, defined here: after a few looks and well before the last.
const laterLook = 4
