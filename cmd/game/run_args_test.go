package main

import (
	"bytes"
	"errors"
	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/repo"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// argvPrinter is a program that writes each argument it was given as
// <arg> on a line of its own, to standard output.
const argvPrinter = "#!/bin/sh\nfor each in \"$@\"; do printf '<%s>\\n' " +
	"\"$each\"; done\n"

// savedArgs is a program that writes its arguments as argvPrinter does,
// but to a file named for itself with .args added, keeping what was
// there.
const savedArgs = "#!/bin/sh\nfor each in \"$@\"; do printf '<%s>\\n' " +
	"\"$each\" >> \"$0.args\"; done\n"

// gameRan is what game printed, said on standard error, and the code
// it exited with.
type gameRan struct {
	out, errs string
	code      int
}

// ranGame runs this binary as game in dir with the words, as the shell
// would, so that the real command path is the one tested.
func ranGame(t *testing.T, dir string, words ...string) gameRan {
	t.Helper()
	return ranGameAt(t, t.TempDir(), dir, words...)
}

// ranGameAt is ranGame with home as GAME_HOME and HOME, so a test can
// give game a config of its own there.
func ranGameAt(t *testing.T, home, dir string, words ...string) gameRan {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(self, words...)
	child.Dir = dir
	child.Env = append(os.Environ(), asMain+"=1", "GAME_HOME="+home,
		"HOME="+home)
	var out, errs bytes.Buffer
	child.Stdout, child.Stderr = &out, &errs
	err = child.Run()
	code := exitOK
	var exited *exec.ExitError
	if errors.As(err, &exited) {
		code = exited.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return gameRan{out: out.String(), errs: errs.String(), code: code}
}

// recording is a tree whose .game has the lines and whose show-args
// program is the argvPrinter.
func recording(t *testing.T, lines ...string) string {
	t.Helper()
	tree := cleaned(t, "root", nil).Dir()
	write(t, filepath.Join(tree, ".game"), strings.Join(lines, "\n")+"\n")
	stubTool(t, filepath.Join(tree, "show-args"), argvPrinter)
	return tree
}

// arguments after -- reach the program, each as one word: the spaces in
// a value and the spelling of a flag stay as typed, after the fixed ones.
func TestRunPassesWhatFollowsTheDashesOn(t *testing.T) {
	t.Parallel()
	tree := recording(t, "run show . :: ./show-args fixed")
	got := ranGame(t, tree, "run", "show", "--", "-set",
		"two words.yaml", "-n", "2")
	want := "<fixed>\n<-set>\n<two words.yaml>\n<-n>\n<2>\n"
	if got.code != exitOK || got.out != want {
		t.Errorf("exit %d, said %q, want %q (%q)", got.code, got.out,
			want, got.errs)
	}
}

// with nothing after the name the run is what it was: the fixed
// arguments alone.
func TestRunWithNoExtraArgumentsIsUnchanged(t *testing.T) {
	t.Parallel()
	tree := recording(t, "run show . :: ./show-args fixed")
	got := ranGame(t, tree, "run", "show")
	if got.code != exitOK || got.out != "<fixed>\n" {
		t.Errorf("exit %d, said %q (%q)", got.code, got.out, got.errs)
	}
	dashes := ranGame(t, tree, "run", "show", "--")
	if dashes.code != exitOK || dashes.out != "<fixed>\n" {
		t.Errorf("a lone --: exit %d, said %q", dashes.code,
			dashes.out)
	}
}

// a word given before -- is the application's too, since pzm hands over
// the words after the name alike; nothing is dropped.
func TestRunKeepsWordsGivenBeforeTheDashes(t *testing.T) {
	t.Parallel()
	tree := recording(t, "run show . :: ./show-args fixed")
	got := ranGame(t, tree, "run", "show", "early", "--", "late")
	want := "<fixed>\n<early>\n<late>\n"
	if got.code != exitOK || got.out != want {
		t.Errorf("exit %d, said %q, want %q", got.code, got.out, want)
	}
}

// a flag game does not know, given before -- where game's own would go,
// is refused and the program is not run.
func TestRunRefusesAFlagNotAfterTheDashes(t *testing.T) {
	t.Parallel()
	tree := recording(t, "run show . :: ./show-args fixed")
	got := ranGame(t, tree, "run", "show", "-n", "2")
	if got.code == exitOK || got.out != "" ||
		!strings.Contains(got.errs, "-n") {
		t.Errorf("exit %d, out %q, errs %q", got.code, got.out,
			got.errs)
	}
}

// the last step of a run gets the extra arguments, after its own; the
// steps before it run as configured.
func TestRunGivesTheLastStepTheExtraArguments(t *testing.T) {
	t.Parallel()
	tree := cleaned(t, "root", nil).Dir()
	write(t, filepath.Join(tree, ".game"), "run two . :: ./first one\n"+
		"run two . :: ./second two\n")
	stubTool(t, filepath.Join(tree, "first"), savedArgs)
	stubTool(t, filepath.Join(tree, "second"), savedArgs)
	got := ranGame(t, tree, "run", "two", "--", "extra one")
	first, _ := os.ReadFile(filepath.Join(tree, "first.args"))
	second, _ := os.ReadFile(filepath.Join(tree, "second.args"))
	if got.code != exitOK || string(first) != "<one>\n" ||
		string(second) != "<two>\n<extra one>\n" {
		t.Errorf("exit %d (%q): first %q, second %q", got.code,
			got.errs, first, second)
	}
}

// the same run, called twice with different extras, gives each call its
// own: the first call's arguments are not left in the configuration.
func TestRunDoesNotKeepExtrasBetweenCalls(t *testing.T) {
	t.Parallel()
	tree := cleaned(t, "root", nil)
	cfg := gamed(t, "run show . :: ./show-args fixed")
	program := filepath.Join(tree.Dir(), "show-args")
	stubTool(t, program, savedArgs)
	record := program + ".args"
	if err := runNamed(tree, cfg, "show", []string{"first"}); err != nil {
		t.Fatal(err)
	}
	os.Remove(record)
	if err := runNamed(tree, cfg, "show", []string{"second"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(record)
	if string(got) != "<fixed>\n<second>\n" {
		t.Errorf("the second call saw %q", got)
	}
}

// two calls of the real command, with different extras, each print only
// their own.
func TestRunCommandTwiceGivesEachCallItsOwnExtras(t *testing.T) {
	t.Parallel()
	tree := recording(t, "run show . :: ./show-args fixed")
	first := ranGame(t, tree, "run", "show", "--", "one")
	second := ranGame(t, tree, "run", "show", "--", "two")
	if first.out != "<fixed>\n<one>\n" ||
		second.out != "<fixed>\n<two>\n" {
		t.Errorf("first %q, second %q", first.out, second.out)
	}
}

// runNamed runs a named run in your terminal, without tmux's variables.
// extra goes after the configured arguments of the run's last step; the
// steps before it run as configured.
func runNamed(here repo.Repo, cfg config.Config, name string,
	extra []string,
) error {
	return runMeasured(here, cfg, name, extra, "")
}
