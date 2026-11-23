package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
)

// asVersion, set in a child's environment, is the version the child
// takes itself to be, as game build would have stamped it.
const asVersion = "GAME_TEST_VERSION"

// installLine is where the refusal sends a person for a newer game.
const installLine = "go install github.com/janearc/game/cmd/game@latest"

// a game older than the .game asks for refuses, and says what was asked
// for, what this game is, and where a newer one is.
func TestNeedGameRefusesAnOlderGame(t *testing.T) {
	t.Parallel()
	cfg := gamed(t, "game 0.5.0")
	var said bytes.Buffer
	err := needGame(cfg, "0.4.6", &said)
	if err == nil {
		t.Fatal("game 0.4.6 ran a .game that asks for 0.5.0")
	}
	for _, want := range []string{"0.5.0", "0.4.6", installLine} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q lacks %q", err, want)
		}
	}
	if said.Len() != count.Nothing {
		t.Errorf("a refusal also said %q", said.String())
	}
}

// a game as new as the .game asks for, or newer, runs, and is silent.
func TestNeedGameLetsANewEnoughGameRun(t *testing.T) {
	t.Parallel()
	for _, running := range []string{"0.5.0", "v0.5.0", "0.5.1", "0.6.0",
		"1.0.0"} {
		cfg := gamed(t, "game 0.5.0")
		var said bytes.Buffer
		if err := needGame(cfg, running, &said); err != nil {
			t.Errorf("game %s refused game 0.5.0: %v", running, err)
		}
		if said.Len() != count.Nothing {
			t.Errorf("game %s said %q", running, said.String())
		}
	}
}

// a game older in its minor, or only in its patch, still refuses.
func TestNeedGameRefusesEachOlderPart(t *testing.T) {
	t.Parallel()
	for _, running := range []string{"0.4.9", "0.5.0", "0.4.6"} {
		cfg := gamed(t, "game 0.5.1")
		var said bytes.Buffer
		err := needGame(cfg, running, &said)
		if err == nil {
			t.Errorf("game %s ran a .game that asks for 0.5.1", running)
		}
	}
	cfg := gamed(t, "game 0.4.6")
	var said bytes.Buffer
	if err := needGame(cfg, "0.5.0", &said); err != nil {
		t.Errorf("a newer minor was refused: %v", err)
	}
}

// a .game with no game line works as it did, whatever game runs it.
func TestNeedGameAsksNothingOfAGameThatWasNotAsked(t *testing.T) {
	t.Parallel()
	for _, running := range []string{"0.0.1", "", "dev"} {
		cfg := gamed(t, "name x")
		var said bytes.Buffer
		if err := needGame(cfg, running, &said); err != nil ||
			said.Len() != count.Nothing {
			t.Errorf("game %q: refused %v or said %q", running, err,
				said.String())
		}
	}
}

// a game built from the road has no release by design, as one built by go
// cannot say one: it runs, and says nothing.
func TestNeedGameLetsARoadBuildRunQuietly(t *testing.T) {
	t.Parallel()
	cfg := gamed(t, "game 0.5.0")
	for _, running := range []string{"", "(devel)",
		"v0.5.1-0.20261107172420-d4fac338aaaa"} {
		var said bytes.Buffer
		if err := needGame(cfg, running, &said); err != nil ||
			said.Len() != count.Nothing {
			t.Errorf("road build %q: refused %v or said %q", running, err,
				said.String())
		}
	}
}

// a build is at the release tag HEAD is at, and at none when HEAD is at
// no release: not at a tag that is no release, and not at one behind it.
func TestReleaseAtIsTheReleaseTagOfHead(t *testing.T) {
	t.Parallel()
	work := freshTree(t, "x", map[string]string{"a": "a\n"})
	if got := releaseAt(work); got != "" {
		t.Errorf("no tag, and the release was %q", got)
	}
	gitAt(t, work.Dir(), "tag", "nightly")
	if got := releaseAt(work); got != "" {
		t.Errorf("a tag that is no release gave %q", got)
	}
	gitAt(t, work.Dir(), "tag", "v0.4.6")
	if got := releaseAt(work); got != "v0.4.6" {
		t.Errorf("HEAD at v0.4.6 was at %q", got)
	}
	changed := filepath.Join(work.Dir(), "a")
	write(t, changed, "changed\n")
	if got := releaseAt(work); got != "" {
		t.Errorf("a dirty tree at v0.4.6 was at %q", got)
	}
	gitAt(t, work.Dir(), "checkout", "--", "a")
	commitFiles(t, work.Dir(), map[string]string{"b": "b\n"})
	if got := releaseAt(work); got != "" {
		t.Errorf("a commit after v0.4.6 was at %q", got)
	}
}

// the version game takes itself to be is the one stamped, then the one
// go recorded, and none when it is neither a release.
func TestGameVersionIsTheStampedOne(t *testing.T) {
	t.Parallel()
	if got := versionOf("v0.4.6", "v9.9.9"); got != "v0.4.6" {
		t.Errorf("stamped and recorded gave %q", got)
	}
	if got := versionOf("", "v0.5.0"); got != "v0.5.0" {
		t.Errorf("recorded alone gave %q", got)
	}
	for _, recorded := range []string{"(devel)", "",
		"v0.5.1-0.20260101000000-abcdef123456", "v0.5.0+dirty"} {
		if got := versionOf("", recorded); got != "" {
			t.Errorf("%q gave %q, not none", recorded, got)
		}
	}
}

// gameAs runs game as a child in dir, taking itself to be version, and
// says what it printed, what it printed on stderr, and its exit code.
// Its home and its game home are the test's own, never a real config.
func gameAs(t *testing.T, dir, version string, args ...string) (
	out, errs string, code int) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(self, args...)
	child.Dir = dir
	home := t.TempDir()
	child.Env = append(os.Environ(), asMain+"=1", asVersion+"="+version,
		"HOME="+home, "GAME_HOME="+home)
	var stdout, stderr bytes.Buffer
	child.Stdout, child.Stderr = &stdout, &stderr
	code = exitOK
	err = child.Run()
	if exited, ok := err.(*exec.ExitError); ok {
		code = exited.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return stdout.String(), stderr.String(), code
}

// through the real command, a too new .game refuses a verb that reads it
// before the verb does anything, and an old enough one runs.
func TestGameRefusesATooNewDotGameThroughTheCommand(t *testing.T) {
	t.Parallel()
	// a lint rule of its own, so lint has rules without a config to read
	work := freshTree(t, "x", map[string]string{
		".game": "game 0.5.0\nlint width 80\n"})
	out, errs, code := gameAs(t, work.Dir(), "0.4.6", "lint")
	if code == exitOK {
		t.Errorf("game 0.4.6 ran lint under game 0.5.0: %q", out)
	}
	for _, want := range []string{"0.5.0", "0.4.6", installLine} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr %q lacks %q", errs, want)
		}
	}
	for _, running := range []string{"0.5.0", "0.5.3", "0.9.0"} {
		out, errs, code = gameAs(t, work.Dir(), running, "lint")
		if code != exitOK || errs != "" {
			t.Errorf("game %s: exit %d, stderr %q, out %q", running,
				code, errs, out)
		}
	}
}

// through the real command, a road build with no release runs and says
// nothing about its version.
func TestGameWithoutAVersionRunsQuietlyThroughTheCommand(t *testing.T) {
	t.Parallel()
	work := freshTree(t, "x", map[string]string{".game": "game 0.5.0\n"})
	_, errs, code := gameAs(t, work.Dir(), "", "lint")
	if code != exitOK {
		t.Errorf("an unstamped game exited %d: %q", code, errs)
	}
	if strings.Contains(errs, "cannot tell") ||
		strings.Contains(errs, "0.5.0") {
		t.Errorf("a road build spoke of its version: %q", errs)
	}
}

// help, age and who still answer under a floor above this game.
func TestHelpStillAnswersUnderATooNewDotGame(t *testing.T) {
	t.Parallel()
	work := freshTree(t, "x", map[string]string{".game": "game 9.0.0\n"})
	for _, args := range [][]string{{"--help"}, {"lint", "--help"},
		{"--age"}, {"--who"}} {
		out, errs, code := gameAs(t, work.Dir(), "0.4.6", args...)
		if code != exitOK || strings.Contains(errs, installLine) {
			t.Errorf("game %v: exit %d, stderr %q, out %q", args, code,
				errs, out)
		}
	}
}
