package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// runVerb is game run NAME [-- ARGS...]. pzm takes the lone -- away, so
// the words after the name are the application's, as pzm parsed them.
// game has no second parser for them.
func runVerb(here repo.Repo, cfg config.Config, call pzm.Call) error {
	name, extra, said := verbWord(call.Args())
	if !said {
		fmt.Fprintln(os.Stderr,
			"game: run wants a name: game run NAME [-- ARGS...]")
		os.Exit(exitUsage)
	}
	return runMeasured(here, cfg, name, extra, call.Value("measure"))
}

// withExtra is a step's configured arguments and, for the run's last
// step, the arguments given on the command line after them. It makes a
// new list, so the stored configuration is never added to.
func withExtra(rest, extra []string, last bool) []string {
	if !last {
		return rest
	}
	return slices.Concat(rest, extra)
}

// nicest is the nice level a target's steps run at: the lowest
// priority nice defines, as its own docs give it.
const nicest = "19"

// resolved is where a step runs and what it runs. Relative directories
// are taken from root. Programs written with a slash and not absolute
// are taken from the directory.
func resolved(root string, step config.Step) (string, string, []string) {
	dir := step.Dir()
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	prog, rest, _ := verbWord(step.Args())
	if strings.Contains(prog, "/") && !filepath.IsAbs(prog) {
		prog = filepath.Join(dir, prog)
	}
	return dir, prog, rest
}

// runStep runs one step in its directory, under nice. output is in the log.
// a relative path is joined to the step's directory first.
func runStep(root string, step config.Step, logf io.Writer) error {
	dir, prog, rest := resolved(root, step)
	args := append([]string{"-n", nicest, prog}, rest...)
	cmd := exec.Command("nice", args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = logf, logf
	return cmd.Run()
}

// targetNamed is the target of that name in the config, or an error
// naming the ones described.
func targetNamed(cfg config.Config, name string) (*config.Target, error) {
	found, err := named(cfg.Targets(), name)
	if err != nil {
		return nil, fmt.Errorf("no target called %q; described: %s",
			name, err)
	}
	return found, nil
}

// named is the target of that name among those described, or an error
// naming the ones that are.
func named(targets []config.Target, name string) (*config.Target, error) {
	for i := range targets {
		if targets[i].Name() == name {
			return &targets[i], nil
		}
	}
	names := make([]string, count.Nothing, len(targets))
	for _, other := range targets {
		names = append(names, other.Name())
	}
	return nil, errors.New(strings.Join(names, ", "))
}

// preBuild is the target game runs before every build and check when
// .game describes one: what must hold before anything is built, such as
// a project's research data checked against its sources
const preBuild = "pre-build"

// unattendedEnv marks a build no one is watching, on a machine that cannot
// meet the pre-build, such as a hosted runner without the project's
// sources. game build --unattended sets it, and the steps it runs inherit
// it, so a game build inside a target skips the pre-build too.
const unattendedEnv = "GAME_UNATTENDED"

// beforeBuilding runs the repository's pre-build target, if it has one,
// and a failure stops whatever was to follow. unattended, it says that it
// skipped the pre-build and runs nothing.
func beforeBuilding(here repo.Repo, cfg config.Config,
	out io.Writer,
) error {
	if _, err := targetNamed(cfg, preBuild); err != nil {
		return nil
	}
	if os.Getenv(unattendedEnv) != "" {
		_, err := fmt.Fprintf(out, "%s skipped: %s is set\n",
			preBuild, unattendedEnv)
		return err
	}
	return buildTarget(here, cfg, preBuild, out)
}

// buildTarget is game build NAME. it runs the target's steps in order, each
// in its own directory, keeps the output in bin/NAME.log and shows its
// steps and the log's tail on out.
func buildTarget(here repo.Repo, cfg config.Config, name string,
	out io.Writer,
) error {
	target, err := targetNamed(cfg, name)
	if err != nil {
		return err
	}
	logName := name + ".log"
	if !filepath.IsLocal(logName) {
		return fmt.Errorf("build %s: target log must stay inside bin", name)
	}
	root, err := os.OpenRoot(here.Dir())
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll("bin", binMode); err != nil {
		return fmt.Errorf("build %s: make bin: %w", name, err)
	}
	logPath := here.Path("bin", logName)
	logRel := filepath.Join("bin", logName)
	old, statErr := root.Lstat(logRel)
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("build %s: inspect log: %w", name, statErr)
	}
	if statErr == nil && old.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("build %s: log is a symbolic link", name)
	}
	var token [16]byte
	_, _ = rand.Read(token[:])
	temp := filepath.Join("bin", filepath.Dir(logName),
		".game-log-"+hex.EncodeToString(token[:]))
	logf, err := root.OpenFile(temp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return fmt.Errorf("build %s: create log: %w", name, err)
	}
	defer root.Remove(temp)
	defer logf.Close()
	if statErr == nil && old.Mode().IsRegular() {
		if err := logf.Chmod(old.Mode().Perm()); err != nil {
			return fmt.Errorf("build %s: protect log: %w", name, err)
		}
	}
	if err := root.Rename(temp, logRel); err != nil {
		return fmt.Errorf("build %s: place log: %w", name, err)
	}
	start := time.Now()
	steps := target.Steps()
	for i, step := range steps {
		said := strings.Join(step.Args(), " ")
		at := count.Next(i)
		fmt.Fprintf(out, "build %s: step %d of %d: %s\n", name, at,
			len(steps), said)
		fmt.Fprintf(logf, "== step %d, in %s: %s\n", at, step.Dir(),
			said)
		if err := runStep(here.Dir(), step, logf); err != nil {
			tailFile(out, logf, onFailure)
			return fmt.Errorf(
				"build %s: step %d failed after %s; "+
					"the log is %s",
				name,
				at,
				time.Since(start).Round(time.Second),
				logPath,
			)
		}
	}
	tailFile(out, logf, onSuccess)
	fmt.Fprintf(
		out,
		"build %s: done in %s; the log is %s\n",
		name,
		time.Since(start).Round(time.Second),
		logPath,
	)
	return nil
}

// tail writes the last n lines of a file to out, after a build.
func tail(out io.Writer, path string, last int) {
	if last <= 0 {
		return
	}
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	tailFile(out, file, last)
}

// tailFile reads from the already opened log, even if its path changes.
func tailFile(out io.Writer, file *os.File, last int) {
	if last <= 0 {
		return
	}
	start, end, err := tailRange(file, last)
	if err != nil {
		return
	}
	// The trimmed text has at least one line, even when it is empty.
	fmt.Fprint(out, "  ")
	reader := io.NewSectionReader(file, start, end-start)
	buffer := make([]byte, tailBlock)
	for {
		n, err := reader.Read(buffer)
		part := buffer[:n]
		for {
			at := bytes.IndexByte(part, '\n')
			if at < 0 {
				break
			}
			_, _ = out.Write(part[:at+1])
			fmt.Fprint(out, "  ")
			part = part[at+1:]
		}
		_, _ = out.Write(part)
		if err != nil {
			break
		}
	}
	fmt.Fprintln(out)
}

// tailRange finds the last lines without reading the whole log into memory.
// end leaves off every trailing newline, just as strings.TrimRight did.
func tailRange(file *os.File, last int) (start, end int64, err error) {
	info, err := file.Stat()
	if err != nil {
		return 0, 0, err
	}
	buffer := make([]byte, tailBlock)
	remaining := last
	started := false
	for pos := info.Size(); pos > 0; {
		size := min(int64(len(buffer)), pos)
		pos -= size
		part := buffer[:int(size)]
		if _, err := file.ReadAt(part, pos); err != nil {
			return 0, 0, err
		}
		for at := len(part) - 1; at >= 0; at-- {
			if !started {
				if part[at] == '\n' {
					continue
				}
				started = true
				end = pos + int64(at) + 1
			}
			if part[at] == '\n' {
				remaining--
				if remaining == 0 {
					return pos + int64(at) + 1, end, nil
				}
			}
		}
	}
	return 0, end, nil
}

const tailBlock = 32 * 1024 // bytes read at once, even for very long lines

// how much of a target's log is shown: twelve lines after a failure
// and four after a success, as picked here.
const (
	onFailure = 12 // defined here: enough to see why
	onSuccess = 4  // defined here: enough to see it ended
)

// runNamed runs a named run in your terminal, without tmux's variables.
// extra goes after the configured arguments of the run's last step; the
// steps before it run as configured.
func runNamed(here repo.Repo, cfg config.Config, name string,
	extra []string,
) error {
	return runMeasured(here, cfg, name, extra, "")
}

// runMeasured optionally files a record of each direct child and its time.
func runMeasured(here repo.Repo, cfg config.Config, name string,
	extra []string, directory string,
) error {
	run, err := named(cfg.Runs(), name)
	if err != nil {
		return fmt.Errorf("no run called %q; described: %s", name, err)
	}
	var measure *runMeasure
	if directory != "" {
		measure, err = measureRun(directory, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "run measurement: %s\n", measure.file.Name())
	}
	outcome := "failed"
	defer func() { measure.close(outcome) }()
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "TMUX=") ||
			strings.HasPrefix(kv, "TMUX_PANE=") {
			continue
		}
		env = append(env, kv)
	}
	steps := run.Steps()
	for at, step := range steps {
		dir, prog, rest := resolved(here.Dir(), step)
		last := at == count.Last(len(steps))
		cmd := exec.Command(prog, withExtra(rest, extra, last)...)
		cmd.Dir, cmd.Env = dir, env
		cmd.Stdin, cmd.Stdout = os.Stdin, os.Stdout
		cmd.Stderr = os.Stderr
		stepNumber := count.Next(at)
		measure.note(runRecord{Event: "step_begin", Step: stepNumber})
		start := time.Now()
		err := cmd.Run()
		measure.stepResult(stepNumber, start, cmd, err)
		if err != nil {
			said := strings.Join(step.Args(), " ")
			return fmt.Errorf("run %s: %s: %w", name, said, err)
		}
	}
	outcome = "succeeded"
	return nil
}
