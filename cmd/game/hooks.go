package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/repo"
)

// hooked is a verb that has succeeded and the hooks to run after it: the
// repository's folder, the config that says them, the verb, and what only
// that verb adds to the environment, as `NAME=VALUE`.
type hooked struct {
	here  repo.Repo
	cfg   config.Config
	verb  string
	extra []string
}

// runHooks runs the dotfile's hooks for a verb that has succeeded, in the
// order they were written. a hook that fails, or cannot start, is said on
// stderr and does not undo the verb: its work has landed. a hook's output
// is game's: stdout is out, stderr is the console's.
func runHooks(after hooked, out io.Writer) {
	errs := consoleOf(out).errs
	for _, hook := range after.cfg.Hooks() {
		if hook.Verb() != after.verb {
			continue
		}
		cmd := exec.Command("/bin/sh", "-c", hook.Command())
		cmd.Dir = after.here.Dir()
		cmd.Env = after.environment()
		cmd.Stdout, cmd.Stderr = out, errs
		if err := cmd.Run(); err != nil {
			warned := hookWarning(hook, err)
			told := warned + "; the " + after.verb
			fmt.Fprintln(errs, told+" itself succeeded")
		}
	}
}

// hookWarning is what went wrong with a hook: its exit code, or that it
// could not start.
func hookWarning(hook config.Hook, err error) string {
	head := "hook " + hook.Verb() + " (" + hook.Where() + "): "
	var exited *exec.ExitError
	if errors.As(err, &exited) {
		return head + "exit code " + strconv.Itoa(exited.ExitCode())
	}
	return head + "could not start: " + err.Error()
}

// environment is what a hook's shell is given: the environment game has,
// every var of the dotfile, and author, name and verb, with the verb's own
// besides. the shell reads them; game reads none of the command.
func (after hooked) environment() []string {
	return slices.Concat(os.Environ(), after.added())
}

// added is what game gives a hook besides the environment it has: every
// var, author, name and verb, and the verb's own. a dry run lists it.
func (after hooked) added() []string {
	env := slices.Clone(after.cfg.VarEnv())
	env = append(env, "author="+after.cfg.Author(),
		"name="+after.cfg.Named(), "verb="+after.verb)
	env = slices.Concat(env, after.extra)
	if procsInForce != "" {
		// last, so no var or extra of the same name undoes the limit
		env = append(env, procsName+"="+procsInForce)
	}
	return env
}

// hooksKnown refuses a hook for a word that is no game verb, by line. a
// hook for a verb that does not exist would never run, and the dotfile
// would never say so.
func hooksKnown(cfg config.Config) error {
	var known []string
	for _, described := range pzmVerbs() {
		known = append(known, described.name)
	}
	var refused []error
	for _, hook := range cfg.Hooks() {
		if slices.Contains(known, hook.Verb()) {
			continue
		}
		verbs := strings.Join(known, ", ")
		why := hook.Verb() + " is no game verb; the verbs are " + verbs
		line := fmt.Errorf("%s: hook: %s", hook.Where(), why)
		refused = append(refused, line)
	}
	return errors.Join(refused...)
}
