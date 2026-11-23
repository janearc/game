package mutants_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
)

// environmentOf is the environment a worker's go test gave its test,
// written by the fixture into the run's home, as lines.
func environmentOf(t *testing.T, held ...string) []string {
	t.Helper()
	note := placed(t)
	callersHome(t)
	root := containedModule(t, envWriterTest)
	seen := look(note.place)
	opts := quick(t).Holding("").Settling(seen.settle)
	for _, procs := range held {
		opts = opts.Holding(procs)
	}
	if _, err := runBefore(t, context.Background(), root, opts); err != nil {
		t.Fatal(err)
	}
	return strings.Split(seen.home["environment"], "\n")
}

// a run held to a `GOMAXPROCS` gives it to the test a worker's go test
// runs: the test itself prints what it was given.
func TestAWorkersTestIsGivenTheGomaxprocsTheRunIsHeldTo(t *testing.T) {
	env := environmentOf(t, "2")
	if !slices.Contains(env, "GOMAXPROCS=2") {
		t.Errorf("the worker's test was given %q", env)
	}
}

// a run held to nothing gives its workers none, whatever the caller has.
func TestAntiAWorkersTestIsGivenNoGomaxprocsWhenNotHeld(t *testing.T) {
	t.Setenv("GOMAXPROCS", "6")
	env := environmentOf(t)
	for _, each := range env {
		if strings.HasPrefix(each, "GOMAXPROCS=") {
			t.Errorf("the worker's test was given %s", each)
		}
	}
}

// a run held to a GOMAXPROCS says so in its first words, where it says
// what its workers can reach.
func TestTheRunSaysTheGomaxprocsItsWorkersAreHeldTo(t *testing.T) {
	placed(t)
	callersHome(t)
	root := containedModule(t, homeWriterTest)
	told := &heard{}
	_, err := runBefore(t, context.Background(), root,
		quick(t).Telling(told.tell).Holding("2"))
	if err != nil {
		t.Fatal(err)
	}
	if len(told.lines) == count.Nothing ||
		!strings.Contains(told.lines[count.First], "GOMAXPROCS is 2") {
		t.Fatalf("the run began with %q", told.lines)
	}
}

// a run held to nothing says nothing of it.
func TestAntiTheRunNotHeldSaysNothingOfGomaxprocs(t *testing.T) {
	placed(t)
	callersHome(t)
	root := containedModule(t, homeWriterTest)
	told := &heard{}
	_, err := runBefore(t, context.Background(), root,
		quick(t).Holding("").Telling(told.tell))
	if err != nil {
		t.Fatal(err)
	}
	if len(told.lines) == count.Nothing ||
		strings.Contains(told.lines[count.First], "GOMAXPROCS") {
		t.Fatalf("the run began with %q", told.lines)
	}
}
