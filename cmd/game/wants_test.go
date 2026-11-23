package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// probeName is the variable the wants tests pass, named so that no shell
// a test runs in has it.
const probeName = "GAME_WANTS_PROBE"

// probed runs `game run show` in a tree named probe whose .game says the
// line, with a config that says the dotfile lines in a probe block. the
// run writes its environment to the file probe. it gives what game did
// and the environment the run saw, empty when it never ran.
func probed(t *testing.T, line string, dotfile ...string) (gameRan, string) {
	t.Helper()
	home := t.TempDir()
	block := "project probe\n"
	for _, said := range dotfile {
		block += "\t" + said + "\n"
	}
	write(t, filepath.Join(home, ".config", "game", "config"), block)
	tree := cleaned(t, "probe", nil).Dir()
	game := "name probe\n" + line + "\nrun show . :: sh -c printenv>probe\n"
	write(t, filepath.Join(tree, ".game"), game)
	ran := ranGameAt(t, home, tree, "run", "show")
	seen, err := os.ReadFile(filepath.Join(tree, "probe"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return ran, string(seen)
}

// holds is whether an environment, a line to a variable, has the
// variable at the value.
func holds(env, name, value string) bool {
	return strings.Contains("\n"+env, "\n"+name+"="+value+"\n")
}

// carries is whether an environment has the variable at all.
func carries(env, name string) bool {
	return strings.Contains("\n"+env, "\n"+name+"=")
}

// a wanted variable the config sets reaches the run's child.
func TestWantedAndSetReachesTheRun(t *testing.T) {
	t.Parallel()
	ran, env := probed(t, "wants "+probeName+" where the shelf is",
		"set "+probeName+" here")
	if ran.code != exitOK || !holds(env, probeName, "here") {
		t.Errorf("exit %d, errs %q, env has it: %v", ran.code, ran.errs,
			holds(env, probeName, "here"))
	}
}

// a wanted variable the config does not set is not passed, and the run
// is not refused.
func TestWantedAndUnsetIsAbsentAndRuns(t *testing.T) {
	t.Parallel()
	ran, env := probed(t, "wants "+probeName+" where the shelf is")
	if ran.code != exitOK || env == "" || carries(env, probeName) {
		t.Errorf("exit %d, errs %q, ran %v, env has it: %v", ran.code,
			ran.errs, env != "", carries(env, probeName))
	}
}

// the anti-test: a variable the config sets and the repository does not
// declare does not reach the run, as before wants.
func TestAntiUndeclaredSetDoesNotReachTheRun(t *testing.T) {
	t.Parallel()
	ran, env := probed(t, "# nothing declared", "set "+probeName+" here")
	if ran.code != exitOK || env == "" || carries(env, probeName) {
		t.Errorf("exit %d, errs %q, env has it: %v", ran.code, ran.errs,
			carries(env, probeName))
	}
}

// the anti-test: needs is unchanged. a need unset refuses the run before
// it starts, naming it; a need set reaches it.
func TestAntiNeedsStillRefuse(t *testing.T) {
	t.Parallel()
	ran, env := probed(t, "needs "+probeName+" where the shelf is")
	if ran.code == exitOK || env != "" ||
		!strings.Contains(ran.errs, probeName+" is needed") {
		t.Errorf("exit %d, errs %q, ran %v", ran.code, ran.errs,
			env != "")
	}
	ran, env = probed(t, "needs "+probeName+" where the shelf is",
		"set "+probeName+" here")
	if ran.code != exitOK || !holds(env, probeName, "here") {
		t.Errorf("exit %d, errs %q", ran.code, ran.errs)
	}
}
