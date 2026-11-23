package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
)

// the limit and the caller values the tests use, defined here.
const (
	procsLimit = 2 // defined here: the limit the docs show
	procsBelow = 1 // defined here: a caller value under the limit
	procsHigh  = 8 // defined here: what the runtime is set to before a call
)

// heldRun is what holdProcs left of one call: the GOMAXPROCS in the
// environment afterward, whether it was set, the runtime's, and what it
// said.
type heldRun struct {
	env     string
	set     bool
	runtime int
	said    string
}

// holdingWith is holdProcs called with a dotfile of these lines, in a
// process whose GOMAXPROCS is caller (not set when caller is empty). The
// process's own environment, runtime setting and held value come back
// when the test ends.
func holdingWith(t *testing.T, caller string, lines ...string) heldRun {
	t.Helper()
	t.Setenv("GOMAXPROCS", caller)
	if caller == "" {
		os.Unsetenv("GOMAXPROCS")
	}
	was := runtime.GOMAXPROCS(count.Nothing)
	t.Cleanup(procsBack{runtime: was, held: procsInForce}.restore)
	procsInForce = ""
	runtime.GOMAXPROCS(procsHigh)
	var said bytes.Buffer
	if err := holdProcs(dotted(t, lines...), &said); err != nil {
		t.Fatal(err)
	}
	env, set := os.LookupEnv("GOMAXPROCS")
	return heldRun{env: env, set: set, runtime: runtime.GOMAXPROCS(count.Nothing),
		said: said.String()}
}

// procsBack is what a test found, to put back.
type procsBack struct {
	runtime int
	held    string
}

// restore puts the runtime's setting and the held value back.
func (was procsBack) restore() {
	runtime.GOMAXPROCS(was.runtime)
	procsInForce = was.held
}

// a caller's GOMAXPROCS above the limit is lowered to it, said once, and
// the runtime of game itself is held to it too.
func TestHoldProcsLowersACallerAboveTheLimit(t *testing.T) {
	got := holdingWith(t, "8", "gomaxprocs 2")
	want := "gomaxprocs: GOMAXPROCS was 8; your game config holds it to 2\n"
	if got.env != "2" || got.said != want || got.runtime != procsLimit ||
		procsInForce != "2" {
		t.Errorf("env %q, said %q, runtime %d, held %q; want 2, %q",
			got.env, got.said, got.runtime, procsInForce, want)
	}
}

// a caller's value below the limit, or at it, is kept as it is.
func TestHoldProcsKeepsACallerAtOrBelowTheLimit(t *testing.T) {
	below := holdingWith(t, "1", "gomaxprocs 2")
	if below.env != "1" || below.said != "" ||
		below.runtime != procsBelow || procsInForce != "1" {
		t.Errorf("below: env %q, said %q, runtime %d, held %q",
			below.env, below.said, below.runtime, procsInForce)
	}
	level := holdingWith(t, "2", "gomaxprocs 2")
	if level.env != "2" || level.said != "" || procsInForce != "2" {
		t.Errorf("level: env %q, said %q, held %q", level.env,
			level.said, procsInForce)
	}
}

// a caller's value that is no whole number of at least one is replaced
// by the limit, said once.
func TestHoldProcsReplacesAnUnparseableCaller(t *testing.T) {
	for _, bad := range []string{"lots", "0", "-3", "2.5"} {
		got := holdingWith(t, bad, "gomaxprocs 2")
		want := "gomaxprocs: GOMAXPROCS was " + bad +
			"; your game config holds it to 2\n"
		if got.env != "2" || got.said != want {
			t.Errorf("%q: env %q, said %q, want 2, %q", bad, got.env,
				got.said, want)
		}
	}
}

// a caller with no GOMAXPROCS is given the limit, and nothing is said.
func TestHoldProcsGivesTheLimitToACallerWithNone(t *testing.T) {
	got := holdingWith(t, "", "gomaxprocs 2")
	if got.env != "2" || got.said != "" || got.runtime != procsLimit ||
		procsInForce != "2" {
		t.Errorf("env %q, said %q, runtime %d, held %q", got.env,
			got.said, got.runtime, procsInForce)
	}
}

// with no limit said, game leaves the caller's GOMAXPROCS alone, says
// nothing and holds nothing.
func TestAntiHoldProcsWithNoLimitChangesNothing(t *testing.T) {
	got := holdingWith(t, "8", "author Ada")
	if got.env != "8" || got.said != "" || procsInForce != "" ||
		got.runtime != procsHigh {
		t.Errorf("env %q, said %q, held %q, runtime %d", got.env,
			got.said, procsInForce, got.runtime)
	}
	none := holdingWith(t, "", "author Ada")
	if none.set || none.said != "" {
		t.Errorf("an unset caller was given %q, said %q", none.env,
			none.said)
	}
}

// homeHolding is a home whose dotfile says these lines.
func homeHolding(t *testing.T, lines ...string) string {
	t.Helper()
	home := t.TempDir()
	at := filepath.Join(home, ".config", "game")
	if err := os.MkdirAll(at, laneFolder0); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(lines, "\n") + "\n"
	err := os.WriteFile(filepath.Join(at, "config"), []byte(text), fileMode)
	if err != nil {
		t.Fatal(err)
	}
	return home
}

// gameWithProcs is game lane running printenv for GOMAXPROCS, started
// with that caller value and a dotfile of these lines: what the command
// printed and what game said.
func gameWithProcs(t *testing.T, caller string, lines ...string) gameRan {
	t.Helper()
	var out, errs bytes.Buffer
	child := gameIn(t, t.TempDir(), homeHolding(t, lines...), &out, &errs,
		"lane", "tests", "--", "sh", "-c", `printf %s "$GOMAXPROCS"`)
	child.Env = append(child.Env, "GOMAXPROCS="+caller)
	code := endedWith(t, child.Run())
	return gameRan{out: out.String(), errs: errs.String(), code: code}
}

// a process game starts, through the real start path, sees the limit
// where the caller had more, and game says so once.
func TestAProcessGameStartsSeesTheLimit(t *testing.T) {
	t.Parallel()
	got := gameWithProcs(t, "8", "gomaxprocs 2")
	want := "gomaxprocs: GOMAXPROCS was 8; your game config holds it to 2\n"
	if got.code != exitOK || got.out != "2" ||
		strings.Count(got.errs, want) != procsBelow {
		t.Fatalf("exit %d, printed %q, said %q", got.code, got.out,
			got.errs)
	}
}

// with no limit in the dotfile, the process sees what the caller had and
// game says nothing of it.
func TestAntiAProcessGameStartsSeesTheCallersWithNoLimit(t *testing.T) {
	t.Parallel()
	got := gameWithProcs(t, "8", "author Ada")
	if got.code != exitOK || got.out != "8" ||
		strings.Contains(got.errs, "gomaxprocs") {
		t.Fatalf("exit %d, printed %q, said %q", got.code, got.out,
			got.errs)
	}
}

// the board ends with the limit in force and where it came from.
func TestLaneBoardEndsWithTheLimitInForce(t *testing.T) {
	freshHome(t)
	var out bytes.Buffer
	here := repoAt(t.TempDir())
	err := laneBoard(here, dotted(t, "gomaxprocs 2"), &out)
	want := "gomaxprocs: 2, from your game config\n"
	if err != nil || !strings.HasSuffix(out.String(), want) {
		t.Fatalf("the board: %v\n%s", err, out.String())
	}
}

// with no limit the board says nothing of it.
func TestAntiLaneBoardWithNoLimitSaysNothingOfIt(t *testing.T) {
	freshHome(t)
	got, err := board(t)
	if err != nil || strings.Contains(got, "gomaxprocs") {
		t.Fatalf("the board: %v\n%s", err, got)
	}
}

// settledProcs is the GOMAXPROCS in the environment after settle read a
// config of these dotfile and .game lines, with the caller's unset.
func settledProcs(t *testing.T, dotfile, game []string) string {
	t.Helper()
	t.Setenv("GOMAXPROCS", "")
	os.Unsetenv("GOMAXPROCS")
	was := runtime.GOMAXPROCS(count.Nothing)
	t.Cleanup(procsBack{runtime: was, held: procsInForce}.restore)
	var said bytes.Buffer
	cfg := configOf(t, dotfile, game)
	if err := settle(cfg, "lint", &said); err != nil {
		t.Fatal(err)
	}
	return os.Getenv("GOMAXPROCS")
}

// a set line for GOMAXPROCS that a repository needs does not undo the
// limit: the limit is held after the settings are copied.
func TestASetLineDoesNotUndoTheLimit(t *testing.T) {
	got := settledProcs(t,
		[]string{"set GOMAXPROCS 64", "gomaxprocs 2"},
		[]string{"needs GOMAXPROCS a test"})
	if got != "2" {
		t.Errorf("GOMAXPROCS is %q after settle, want 2", got)
	}
}

// with no limit, the set line is what it was: it reaches the environment.
func TestAntiASetLineWithNoLimitStillReachesTheEnvironment(t *testing.T) {
	got := settledProcs(t, []string{"set GOMAXPROCS 64"},
		[]string{"needs GOMAXPROCS a test"})
	if got != "64" {
		t.Errorf("GOMAXPROCS is %q after settle, want 64", got)
	}
}

// lastProcs is the last GOMAXPROCS in a hook's environment, which is the
// one the shell reads.
func lastProcs(env []string) string {
	last := ""
	for _, each := range env {
		if value, found := strings.CutPrefix(each, "GOMAXPROCS="); found {
			last = value
		}
	}
	return last
}

// a hook's environment ends with the held value, over a var of the same
// name.
func TestAHooksEnvironmentCarriesTheHeldLimitLast(t *testing.T) {
	was := procsInForce
	t.Cleanup(procsBack{runtime: runtime.GOMAXPROCS(count.Nothing),
		held: was}.restore)
	procsInForce = "2"
	cfg := dotted(t, "var GOMAXPROCS 64", "gomaxprocs 2")
	env := hooked{cfg: cfg, verb: "lint"}.environment()
	if got := lastProcs(env); got != "2" {
		t.Errorf("a hook's GOMAXPROCS is %q, want 2", got)
	}
}

// with no limit held, a hook's var is its own.
func TestAntiAHooksVarIsItsOwnWithNoLimit(t *testing.T) {
	t.Cleanup(procsBack{runtime: runtime.GOMAXPROCS(count.Nothing),
		held: procsInForce}.restore)
	procsInForce = ""
	cfg := dotted(t, "var GOMAXPROCS 64")
	env := hooked{cfg: cfg, verb: "lint"}.environment()
	if got := lastProcs(env); got != "64" {
		t.Errorf("a hook's GOMAXPROCS is %q, want 64", got)
	}
}

// game mutants started with a limit says, in its first words, that its
// workers are held to it: the mutants options carry the held value.
func TestMutantsStartedWithALimitHoldsItsWorkersToIt(t *testing.T) {
	var out, errs bytes.Buffer
	home := homeHolding(t, "gomaxprocs 2")
	child := gameIn(t, tinyTree(t), home, &out, &errs, "mutants",
		"--bench")
	child.Env = append(child.Env, "GOMAXPROCS=8")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if !strings.Contains(errs.String(), "GOMAXPROCS is 2") {
		t.Errorf("the run did not say it holds its workers to 2:\n%s",
			errs.String())
	}
}

// without a configured limit the workers keep the caller's GOMAXPROCS.
func TestMutantsStartedWithNoLimitKeepsTheCallersGomaxprocs(t *testing.T) {
	var out, errs bytes.Buffer
	home := homeHolding(t, "author Ada")
	child := gameIn(t, tinyTree(t), home, &out, &errs, "mutants",
		"--bench")
	child.Env = append(child.Env, "GOMAXPROCS=8")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if !strings.Contains(errs.String(), "GOMAXPROCS is 8") {
		t.Errorf("the run did not preserve the caller's GOMAXPROCS:\n%s", errs.String())
	}
}

// With neither a configured limit nor a caller's setting, no cap is set.
func TestMutantsWithoutAnyGomaxprocsDoesNotSetOne(t *testing.T) {
	t.Setenv("GOMAXPROCS", "")
	var out, errs bytes.Buffer
	home := homeHolding(t, "author Ada")
	child := gameIn(t, tinyTree(t), home, &out, &errs, "mutants", "--bench")
	if code := endedWith(t, child.Run()); code != exitOK {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if strings.Contains(errs.String(), "GOMAXPROCS is") {
		t.Errorf("the run set a GOMAXPROCS cap:\n%s", errs.String())
	}
}
