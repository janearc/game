package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"
)

// errNoStart is a command that could not start.
var errNoStart = errors.New("starting x: not found")

// what a run in a lane found is nothing for a command that succeeded,
// errFailed for one that ran and failed, and the error itself for one
// that could not start: only the first leaves a time for its next run.
func TestRanAsIsWhatTheCommandFound(t *testing.T) {
	t.Parallel()
	if got := ranAs(exitOK, nil); got != nil {
		t.Errorf("a command that succeeded found %v", got)
	}
	if got := ranAs(exitThree, nil); !errors.Is(got, errFailed) {
		t.Errorf("a command that failed found %v", got)
	}
	if got := ranAs(exitFailed, errNoStart); !errors.Is(got, errNoStart) {
		t.Errorf("a command that could not start found %v", got)
	}
}

// a word with no dash is no flag, even one named as a flag is: the word
// after it is not taken for its value.
func TestAWordWithNoDashTakesNoValue(t *testing.T) {
	t.Parallel()
	if takesNext("run") || takesNext("count") {
		t.Error("a word with no dash was taken for a flag")
	}
	got := testPackages([]string{"run", "./kept"}, "")
	if !slices.Equal(got, []string{"./kept"}) {
		t.Errorf("packages after a bare word: %q", got)
	}
}

// the mark names a lane by its kind: each kind finds its own, and none
// finds another's or a word with no lane.
func TestTheMarkIsReadByKind(t *testing.T) {
	startedWith(t, "tests=/a"+marksApart+"gpu=/b"+marksApart+"mutants")
	if got := markedLane(testsLane); got != "/a" {
		t.Errorf("the tests lane read as %q", got)
	}
	if got := markedLane(gpuLane); got != "/b" {
		t.Errorf("the gpu lane read as %q", got)
	}
	if got := markedLane(mutantsLane); got != "" {
		t.Errorf("a word with no lane read as %q", got)
	}
}

// a lane with a seat of its own tells the queue its estimate and its
// folder; a borrowed one tells nothing and does not fail.
func TestALaneWithASeatTellsTheQueue(t *testing.T) {
	freshHome(t)
	held := taken(t, mutantsLane)
	folder := t.TempDir()
	held.estimated(exitThree, time.Minute)
	held.leaves(folder)
	if got, _ := board(t); !strings.Contains(got, "0 of 3 mutants") {
		t.Errorf("the estimate is not on the board:\n%s", got)
	}
	mark := filepath.Join(folder, ".lanes-ticket")
	if _, err := os.Stat(mark); err != nil {
		t.Errorf("the run's folder was not marked: %v", err)
	}
	borrowed := &lane{kind: mutantsLane}
	borrowed.estimated(exitThree, time.Minute)
	borrowed.leaves(folder)
}

// the version go recorded is the main module's, and none without build
// info.
func TestRecordedIsTheMainModulesVersion(t *testing.T) {
	t.Parallel()
	info := &debug.BuildInfo{Main: debug.Module{Version: "v0.4.6"}}
	if got := recordedOf(info, true); got != "v0.4.6" {
		t.Errorf("recorded %q from build info", got)
	}
	if got := recordedOf(nil, false); got != "" {
		t.Errorf("recorded %q with no build info", got)
	}
}
