package main

import (
	"bytes"
	"io"
	"reflect"
	"slices"
	"testing"
	"time"
)

// the limit the docs show, defined here.
const shownTimeout = 30 * time.Minute // defined here: timeout 30m

// askedWith is what go test was asked, a line each, for a project whose
// config has these lines, run through testsFor as check and a release's
// fresh run do.
func askedWith(t *testing.T, fresh bool, lines ...string) []string {
	t.Helper()
	stand := &asked{}
	cfg := dotted(t, lines...)
	err := testsFor(cleaned(t, "root", nil).Dir(), cfg, stand.run,
		io.Discard, testRun{fresh: fresh, heard: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	return stand.said
}

// a timeout line reaches go test, in a check and in the fresh run a
// release makes, ahead of the packages.
func TestTimeoutReachesCheckAndTheReleasesRun(t *testing.T) {
	t.Parallel()
	for fresh, want := range map[bool]string{
		false: "root: go test -timeout=30m0s ./...",
		true:  "root: go test -timeout=30m0s -count=1 ./...",
	} {
		got := askedWith(t, fresh, "timeout 30m")
		if !slices.Equal(got, []string{want}) {
			t.Errorf("fresh %v: asked %q, want %q", fresh, got, want)
		}
	}
}

// the timeout reaches the rapid group too, whose go test is run by env.
func TestTimeoutReachesTheRapidGroup(t *testing.T) {
	t.Parallel()
	stand := &asked{gives: map[string]string{
		"go list": "x/a [pgregory.net/rapid] []\n"}}
	cfg := dotted(t, "timeout 30m", "rapid checks 2")
	err := testsFor(cleaned(t, "root", nil).Dir(), cfg, stand.run,
		io.Discard, testRun{heard: func(string) {}})
	want := "root: env RAPID_CHECKS=2 go test -timeout=30m0s " +
		"-ldflags=-X=game.rapidChecks=2 x/a"
	if err != nil || !slices.Contains(stand.said, want) {
		t.Errorf("%v: asked %q, want it to hold %q", err, stand.said, want)
	}
}

// the timeout reaches the go test of a stack's assembly, run by tests.
func TestTimeoutReachesTests(t *testing.T) {
	t.Parallel()
	stand := &asked{}
	err := tests(cleaned(t, "root", nil).Dir(), dotted(t, "timeout 30m"),
		stand.run, &bytes.Buffer{}, false, false)
	want := []string{"root: go test -timeout=30m0s ./..."}
	if err != nil || !reflect.DeepEqual(stand.said, want) {
		t.Errorf("%v: asked %q, want %q", err, stand.said, want)
	}
}

// the anti-test: with no timeout line the command line is byte for byte
// what it was, with no -timeout in it.
func TestAntiNoTimeoutLineAddsNothing(t *testing.T) {
	t.Parallel()
	for fresh, want := range map[bool]string{
		false: "root: go test ./...",
		true:  "root: go test -count=1 ./...",
	} {
		got := askedWith(t, fresh, "author Ada")
		if !slices.Equal(got, []string{want}) {
			t.Errorf("fresh %v: asked %q, want %q", fresh, got, want)
		}
	}
	args := []string{"-run", "X", "./a"}
	if got := timed(args, 0); !slices.Equal(got, args) {
		t.Errorf("game test with no limit gave %q, want %q", got, args)
	}
}

// game test puts the config's limit ahead of the person's arguments.
func TestTimedGivesTheLimitFirst(t *testing.T) {
	t.Parallel()
	got := timed([]string{"-run", "X", "./a"}, shownTimeout)
	want := []string{"-timeout=30m0s", "-run", "X", "./a"}
	if !slices.Equal(got, want) {
		t.Errorf("gave %q, want %q", got, want)
	}
}

// the anti-test: a -timeout of the person's own, in any form go takes,
// is used alone, and none is added beside it. one after -args is the
// test binary's, not go test's, and does not count.
func TestAntiTimedNeverDoublesThePersonsTimeout(t *testing.T) {
	t.Parallel()
	for _, own := range [][]string{
		{"-timeout=5m", "./a"}, {"-timeout", "5m", "./a"},
		{"--timeout=5m"}, {"-test.timeout=5m"}, {"./a", "-timeout=5m"},
	} {
		if got := timed(own, shownTimeout); !slices.Equal(got, own) {
			t.Errorf("%q became %q", own, got)
		}
	}
	after := []string{"./a", "-args", "-timeout=5m"}
	got := timed(after, shownTimeout)
	if want := append([]string{"-timeout=30m0s"}, after...); !slices.Equal(got, want) {
		t.Errorf("%q gave %q, want %q", after, got, want)
	}
}
