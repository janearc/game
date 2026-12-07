package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
)

// defaultedConfig is the dotfile for the project x with these roads and
// dists, and the one of each that is marked default; none is empty.
func defaultedConfig(
	t *testing.T, roads, dists []string, roadDefault, distDefault string,
) config.Config {
	t.Helper()
	lines := []string{"author ada", "project x"}
	for _, road := range roads {
		mark := ""
		if road == roadDefault {
			mark = "default "
		}
		lines = append(lines, "\troad "+mark+road)
	}
	for _, dist := range dists {
		mark := ""
		if dist == distDefault {
			mark = "default "
		}
		lines = append(lines, "\tdist "+mark+dist)
	}
	return loadedAs(t, "x", lines, nil)
}

// with no variable and no terminal, a verb uses the block's default road
// and dist and says that it did, and never sends to the other.
func TestTheDefaultIsUsedWithNoChoice(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := defaultedConfig(t, roads, dists, roads[atSecond], dists[atSecond])
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", "")
	driven, said := consoleFor(false, "")
	if err := pushRoad(one, cfg, driven); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refsOf(t, roads[atSecond]), "refs/heads/work") {
		t.Errorf("the default road did not get the branch")
	}
	if strings.Contains(refsOf(t, roads[atFirst]), "work") {
		t.Errorf("the other road got the branch")
	}
	want := "road: the default, " + roads[atSecond] + "\ndist: the default, " +
		dists[atSecond] + "\n"
	if said.String() != want {
		t.Errorf("said %q, want %q", said.String(), want)
	}
}

// stick uses the default road and dist and asks nothing: the claim
// reaches the default road only, and the guard goes on the default dist.
func TestStickUsesTheDefault(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := defaultedConfig(t, roads, dists, roads[atSecond], dists[atSecond])
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", "")
	driven, _ := consoleFor(false, "")
	other := refsOf(t, roads[atFirst])
	if err := stick(one, cfg, driven); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refsOf(t, roads[atSecond]), "refs/heads/work") {
		t.Errorf("the claim did not reach the default road")
	}
	if refsOf(t, roads[atFirst]) != other {
		t.Errorf("the other road changed: %s", refsOf(t, roads[atFirst]))
	}
	hooks := gitAt(t, one.Dir(), "config", "core.hooksPath")
	guard, err := os.ReadFile(filepath.Join(hooks, "pre-push"))
	if err != nil || !strings.Contains(string(guard), dists[atSecond]) ||
		strings.Contains(string(guard), dists[atFirst]) {
		t.Errorf("the guard is not on the default dist alone: %v", err)
	}
}

// a default beats the terminal: nothing is asked, nothing is read.
func TestTheDefaultBeatsTheTerminal(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := defaultedConfig(t, roads, dists, roads[atSecond], dists[atSecond])
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", "")
	driven, said := consoleFor(true, "1\n1\n")
	if err := pushRoad(one, cfg, driven); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(said.String(), "which one?") ||
		strings.Contains(said.String(), "number:") {
		t.Errorf("the terminal was asked:\n%s", said.String())
	}
	typed := "1\n1\n"
	if left := driven.con.in.(*strings.Reader).Len(); left != len(typed) {
		t.Errorf("the terminal's input was read: %d left of %d", left,
			len(typed))
	}
	if !strings.Contains(refsOf(t, roads[atSecond]), "refs/heads/work") {
		t.Errorf("the default road did not get the branch")
	}
}

// a single road marked default still has to match GAME_ROAD.
func TestAMismatchIsRefusedForADefaultOnlyRoad(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := defaultedConfig(t, onlyFirst(roads), onlyFirst(dists),
		roads[atFirst], "")
	t.Setenv("GAME_ROAD", roads[atSecond])
	driven, _ := consoleFor(false, "")
	err := pushRoad(one, cfg, driven)
	if err == nil || !strings.Contains(err.Error(), "matches none") {
		t.Errorf("a GAME_ROAD that is not the only road was taken: %v", err)
	}
}

// trees with GAME_DIST naming the other dist guards that one, and still
// marks the default in its list.
func TestTreesGuardsTheNamedDistNotTheDefault(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := defaultedConfig(t, onlyFirst(roads), dists, "", dists[atSecond])
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", "1")
	var out bytes.Buffer
	if err := trees(one, cfg, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "dist 2: "+dists[atSecond]+
		" (default)\n") {
		t.Errorf("trees did not mark the default:\n%s", out.String())
	}
	hooks := gitAt(t, one.Dir(), "config", "core.hooksPath")
	guard, err := os.ReadFile(filepath.Join(hooks, "pre-push"))
	if err != nil || !strings.Contains(string(guard), dists[atFirst]) ||
		strings.Contains(string(guard), dists[atSecond]) {
		t.Errorf("the guard is not on the named dist alone: %v", err)
	}
}

// release push goes to the default dist, and only to it.
func TestReleasePushUsesTheDefaultDist(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := defaultedConfig(t, onlyFirst(roads), dists, "", dists[atSecond])
	t.Setenv("GAME_DIST", "")
	driven, _ := consoleFor(false, "")
	err := releasePrepare(one, cfg, "v1", releaseCheckAsk{}, driven, testCommit,
		testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	err = releasePush(one, cfg, "v1", pushWays{}, driven, testCommit,
		testBuilt)
	if err != nil {
		t.Fatal(err)
	}
	if refsOn(t, dists[atFirst]) != "" ||
		!strings.Contains(refsOn(t, dists[atSecond]), "refs/tags/v1") {
		t.Errorf("dist 1 has %q, dist 2 has %q", refsOn(t, dists[atFirst]),
			refsOn(t, dists[atSecond]))
	}
}

// GAME_ROAD and GAME_DIST come before the default.
func TestTheVariableOverridesTheDefault(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := defaultedConfig(t, roads, dists, roads[atSecond], dists[atSecond])
	t.Setenv("GAME_ROAD", "1")
	t.Setenv("GAME_DIST", "1")
	driven, said := consoleFor(false, "")
	if err := pushRoad(one, cfg, driven); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refsOf(t, roads[atFirst]), "refs/heads/work") ||
		strings.Contains(refsOf(t, roads[atSecond]), "work") {
		t.Errorf("GAME_ROAD did not override the default")
	}
	want := "road: GAME_ROAD chose 1, " + roads[atFirst] +
		"\ndist: GAME_DIST chose 1, " + dists[atFirst] + "\n"
	if said.String() != want {
		t.Errorf("said %q, want %q", said.String(), want)
	}
}

// a GAME_ROAD that matches none is still refused when there is a default.
func TestABadVariableIsRefusedEvenWithADefault(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := defaultedConfig(t, roads, dists, roads[atSecond], dists[atSecond])
	t.Setenv("GAME_ROAD", "nope")
	driven, _ := consoleFor(false, "")
	err := pushRoad(one, cfg, driven)
	if err == nil || !strings.Contains(err.Error(), "matches none") {
		t.Errorf("a bad GAME_ROAD was taken: %v", err)
	}
}

// a stack member never uses a default: the stack does not depend on the
// user's own choice.
func TestAStackMemberWithADefaultIsStillRefused(t *testing.T) {
	dotfile := []string{"project m", "\tdist default /d/one.git",
		"\tdist /d/two.git"}
	cfg := loadedAs(t, "x", dotfile, []string{"stack m main"})
	_, err := remotesFrom(cfg, "dist")
	want := "stack member m has several dists in " + cfg.Dotfile() +
		": 1 /d/one.git, 2 /d/two.git; a member has one place to come " +
		"from, so nothing here picks one for it, a default included"
	if err == nil || err.Error() != want {
		t.Errorf("remotes from dist: %v, want %s", err, want)
	}
}

// trees marks the default in its lists, and the guard goes on the default
// dist when GAME_DIST is not set.
func TestTreesMarksTheDefault(t *testing.T) {
	one, roads, dists := manyFixture(t)
	cfg := defaultedConfig(t, roads, dists, roads[atSecond], dists[atSecond])
	t.Setenv("GAME_ROAD", "")
	t.Setenv("GAME_DIST", "")
	var out bytes.Buffer
	if err := trees(one, cfg, &out); err != nil {
		t.Fatal(err)
	}
	want := "road 1: " + roads[atFirst] + "\nroad 2: " + roads[atSecond] +
		" (default)\ndist 1: " + dists[atFirst] + "\ndist 2: " +
		dists[atSecond] + " (default)\n"
	if !strings.HasPrefix(out.String(), want) {
		t.Errorf("trees said\n%s\nwant it to start\n%s", out.String(), want)
	}
	hooks := gitAt(t, one.Dir(), "config", "core.hooksPath")
	guard, err := os.ReadFile(filepath.Join(hooks, "pre-push"))
	if err != nil || !strings.Contains(string(guard), dists[atSecond]) {
		t.Errorf("the guard is not on the default dist: %v", err)
	}
}
