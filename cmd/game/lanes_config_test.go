package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
)

// the most the lane line in these tests gives, defined here: the one the
// docs show.
const operatorMost = 2

// with no lane lines, the queues are game's own five, in their order,
// with the gpu and training queues held to one lane and the others to
// the queue's own most.
func TestNoLaneLinesKeepTheFive(t *testing.T) {
	got := lanesOf(blankConfig())
	want := laneSet{
		{name: mutantsLane},
		{name: testsLane},
		{name: renderLane},
		{name: trainingLane, most: count.One},
		{name: gpuLane, most: count.One},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("with no lane lines the queues are %+v, want %+v", got,
			want)
	}
}

// a lane line adds a queue, taken before game's own, with its most; a
// line naming one of game's own gives it the most it says, and one that
// says no most leaves it as it was.
func TestALaneLineAddsALaneWithItsMost(t *testing.T) {
	got := lanesOf(dotted(t, "lane operator 2", "lane gpu 2", "lane render"))
	want := laneSet{
		{name: "operator", most: operatorMost},
		{name: mutantsLane},
		{name: testsLane},
		{name: renderLane},
		{name: trainingLane, most: count.One},
		{name: gpuLane, most: operatorMost},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("with lane lines the queues are %+v, want %+v", got,
			want)
	}
}

// takeLane is takeLaneIn with game's own lanes, as the lane tests that
// were written before lane lines take them.
func takeLane(ctx context.Context, kind string, run lanes.Run,
	errs io.Writer,
) (*lane, error) {
	return takeLaneIn(ctx, builtIn, kind, run, errs)
}

// the lanes a config knows hold a queue its line names to the line's
// most, as game lanes shows.
func TestALaneSetHoldsTheQueueToItsMost(t *testing.T) {
	freshHome(t)
	known := lanesOf(dotted(t, "lane operator 2"))
	dir, err := laneFolder("operator")
	if err != nil {
		t.Fatal(err)
	}
	standing, err := known.queueFor("operator", dir).Look()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(standing.Board(), "\n")
	if !strings.Contains(got, "operator: 1 lane, 0 running, 0 waiting, "+
		"at most 2") {
		t.Fatalf("the operator queue known: %s", got)
	}
}

// dotfileIn writes a game config of the lines under that home.
func dotfileIn(t *testing.T, home string, lines []string) {
	t.Helper()
	at := filepath.Join(home, ".config", "game")
	if err := os.MkdirAll(at, laneFolder0); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(lines, "\n") + "\n"
	err := os.WriteFile(filepath.Join(at, "config"), []byte(text), fileMode)
	if err != nil {
		t.Fatal(err)
	}
}

// heldOpen takes a lane of that kind under the test's HOME, with no most
// file, and holds it until the test ends.
func heldOpen(t *testing.T, kind string) {
	t.Helper()
	dir, err := laneFolder(kind)
	if err != nil {
		t.Fatal(err)
	}
	seat, err := lanes.At(dir, lanes.Machine()).Join(lanes.Of("/held"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(leaver{seat: seat}.leave)
	if err := seat.Wait(context.Background(), refuseTelling{t}.tell); err != nil {
		t.Fatal(err)
	}
}

// game lane takes its lane in the lanes the config knows: with the gpu
// lane held and a least of two, `lane gpu 2` lets a second run start at
// once, where game's own most of one would keep it waiting to its end.
func TestALaneLinesMostHoldsGameLane(t *testing.T) {
	home := freshHome(t)
	leastIn(t, gpuLane, "2")
	heldOpen(t, gpuLane)
	dotfileIn(t, home, []string{"lane gpu 2"})
	var out, errs bytes.Buffer
	child := gameIn(t, t.TempDir(), home, &out, &errs, "lane", gpuLane,
		"--", "true")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("a second gpu run under lane gpu 2: exit %d (%q)", code,
			errs.String())
	}
}

// game lanes only reads a queue the config does not name: the ticket of
// a run that has ended is left there.
func TestAntiLanesLeavesACacheOnlyQueueAsItWas(t *testing.T) {
	home := freshHome(t)
	other := filepath.Join(lanesUnder(t, home), "someone")
	if err := os.MkdirAll(other, laneFolder0); err != nil {
		t.Fatal(err)
	}
	dead := filepath.Join(other, "lane-1.ticket")
	if err := os.WriteFile(dead, []byte("ended"), fileMode); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := laneBoard(repoAt(t.TempDir()), blankConfig(), &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dead); err != nil {
		t.Fatalf("game lanes cleared a queue it does not know: %v\n%s",
			err, out.String())
	}
}

// laneInConfig is game lane run to its end with a dotfile of the lines.
func laneInConfig(t *testing.T, dir string, lines []string,
	words ...string,
) gameRan {
	t.Helper()
	home := t.TempDir()
	dotfileIn(t, home, lines)
	var out, errs bytes.Buffer
	child := gameIn(t, dir, home, &out, &errs, words...)
	code := endedWith(t, child.Run())
	return gameRan{out: out.String(), errs: errs.String(), code: code}
}

// game lane refuses a queue no config line or game names, with the list
// of those it knows, a lane line's first; and runs in one a line names.
func TestAntiLaneRefusesAnUnknownLaneWithTheList(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	made := filepath.Join(dir, "made")
	lines := []string{"lane operator 2"}
	none := laneInConfig(t, dir, lines, "lane", "nowhere", "--",
		"touch", made)
	_, err := os.Stat(made)
	if none.code != exitFailed || !strings.Contains(none.errs,
		`"nowhere" is no queue; the queues are operator, mutants, tests, `+
			`render, training, gpu`) || err == nil {
		t.Fatalf("an unknown queue: exit %d, %q, made: %v", none.code,
			none.errs, err)
	}
	ran := laneInConfig(t, dir, lines, "lane", "operator", "--", "true")
	if ran.code != exitOK {
		t.Fatalf("a configured queue: exit %d (%q)", ran.code, ran.errs)
	}
}

// game lanes shows a queue whose folder is in the cache though the
// config does not name it, marked as known only from there, and shows a
// queue a line names with the line's most.
func TestLanesListsALaneKnownOnlyFromTheCache(t *testing.T) {
	home := freshHome(t)
	other := filepath.Join(lanesUnder(t, home), "someone")
	if err := os.MkdirAll(other, laneFolder0); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cfg := dotted(t, "lane operator 2")
	if err := laneBoard(repoAt(t.TempDir()), cfg, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "operator: 1 lane, 0 running, 0 waiting, "+
		"at most 2\n") || !strings.Contains(got, "someone: known only "+
		"from the cache, not your game config\nsomeone: 1 lane, "+
		"0 running, 0 waiting, at most 3\n") {
		t.Fatalf("game lanes with a queue only in the cache:\n%s", got)
	}
}

// a queue the config names is not said to be known only from the cache
// once its folder is there.
func TestAntiLanesDoesNotMarkAConfiguredLane(t *testing.T) {
	home := freshHome(t)
	mine := filepath.Join(lanesUnder(t, home), "operator")
	if err := os.MkdirAll(mine, laneFolder0); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cfg := dotted(t, "lane operator 2")
	if err := laneBoard(repoAt(t.TempDir()), cfg, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); strings.Contains(got, "known only") {
		t.Fatalf("game lanes marked a configured queue:\n%s", got)
	}
}
