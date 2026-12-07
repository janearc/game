package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// laneVerb is `game lane QUEUE -- COMMAND [ARGS...]`: the command, run
// in the folder game was started in, holding a lane of that queue to its
// end. While it waits it is told where it stands, as a check is. Its
// output is the command's, and so is its exit code.
//
// The queues are those the config knows: game's own and those its lane
// lines add.
func laneVerb(_ repo.Repo, cfg config.Config, call pzm.Call) error {
	kind, command, said := verbWord(call.Args())
	known := lanesOf(cfg)
	names := strings.Join(known.names(), ", ")
	if !said || count.None(len(command)) {
		return fmt.Errorf("lane wants a queue and a command: game "+
			"lane QUEUE -- COMMAND [ARGS...]; the queues are %s", names)
	}
	if !slices.Contains(known.names(), kind) {
		return fmt.Errorf("%q is no queue; the queues are %s", kind,
			names)
	}
	here := cwd()
	if call.On("priority") {
		return inPriorityLane(here, known, kind, command)
	}
	run := lanes.Commanding(here, strings.Join(command, " "))
	return inLanes(here, known, []string{kind}, run, command)
}

// testVerb is game test [-- ARGS...]: go test with go test's own
// arguments, in the folder game was started in, holding the tests lane
// to its end, and the gpu lane after it when the packages reach the GPU.
// Its output is go test's, and so is its exit code.
func testVerb(_ repo.Repo, cfg config.Config, call pzm.Call) error {
	here := cwd()
	kinds := testLanes(here, cfg, call.Args())
	command := append([]string{"go", "test"},
		timed(call.Args(), cfg.Timeout())...)
	return inLanes(here, lanesOf(cfg), kinds, lanes.Of(here), command)
}

// argsEnd is go test's word after which the rest goes to the test binary,
// whose flags are not go test's.
const argsEnd = "-args"

// timed is go test's arguments with the config's -timeout put first. the
// person's own -timeout, in any form go takes, is theirs to give, and so
// is used alone; so is no limit in the config.
func timed(args []string, limit time.Duration) []string {
	if !count.Positive(int(limit)) {
		return args
	}
	for _, word := range args {
		if word == argsEnd {
			break
		}
		name, _, _ := strings.Cut(strings.TrimLeft(word, "-"), "=")
		name = strings.TrimPrefix(name, "test.")
		if strings.HasPrefix(word, "-") && name == "timeout" {
			return args
		}
	}
	given := timeoutFlag + "=" + limit.String()
	return append([]string{given}, args...)
}

// inLanes runs the command in dir holding a lane of each kind, taken in
// the order given and let go after it ends. A command that fails exits
// game with its own code, once the lanes are let go; one that could not
// start is the error. The lanes known give each queue its most.
func inLanes(dir string, known laneSet, kinds []string, run lanes.Run,
	command []string) error {
	held, err := takeLanes(known, kinds, run)
	if err != nil {
		return err
	}
	return runInHeld(dir, held, command)
}

// runInHeld runs a command after its lanes are acquired and lets them go.
func runInHeld(dir string, held []*lane, command []string) error {
	code, err := commandIn(dir, command)
	letGo(held, ranAs(code, err))
	if err != nil {
		return err
	}
	if code != exitOK {
		os.Exit(code)
	}
	return nil
}

// letGo lets each lane go, the last taken first, with what the run
// found.
func letGo(held []*lane, found error) {
	for _, each := range slices.Backward(held) {
		each.after(found)
	}
}

// errFailed is a command that ran and did not succeed, which leaves no
// time for the next run of it.
var errFailed = errors.New("the command failed")

// ranAs is what a run found: nothing for a command that succeeded, and
// otherwise why not.
func ranAs(code int, err error) error {
	if err != nil {
		return err
	}
	if code != exitOK {
		return errFailed
	}
	return nil
}

// commandIn runs the command in dir in game's own terminal, with game's
// environment, which marks the lanes it holds. It is the command's exit
// code, or why it could not start.
func commandIn(dir string, command []string) (int, error) {
	cmd := exec.Command(command[firstWord], command[afterFirst:]...)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	var exited *exec.ExitError
	if errors.As(err, &exited) {
		return max(exitFailed, exited.ExitCode()), nil
	}
	if err != nil {
		return exitFailed, fmt.Errorf("starting %s: %w",
			command[firstWord], err)
	}
	return exitOK, nil
}

// the words of a command, defined by exec: the program, then its
// arguments.
const (
	firstWord  = 0 // defined by exec: the program
	afterFirst = 1 // defined by exec: its arguments follow it
)
