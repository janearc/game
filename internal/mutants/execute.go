package mutants

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/janearc/game/internal/contain"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/procgroup"
)

// sound runs each package's suite unchanged in a copy, with no limit at
// all, timing it, and keeps the mutants of the packages whose suites
// pass.
//
// broken lists the packages whose suites do not. a cancelled ctx returns the
// mutants not yet judged.
func sound(
	ctx context.Context,
	tree string,
	all []work,
	opts Options,
) (kept []work, broken []string, rest []work, suites []Suite) {
	judging := &judging{ctx: ctx, tree: tree, opts: opts,
		passed: map[string]bool{}, waiting: map[string]int{}}
	for i, job := range all {
		if _, tried := judging.passed[job.in.dir]; !tried {
			if cancelled := judging.suite(job.in); cancelled {
				return judging.kept, judging.broken, all[i:],
					judging.counted()
			}
		}
		if judging.passed[job.in.dir] {
			judging.kept = append(judging.kept, job)
			judging.waiting[job.in.dir]++
		}
	}
	return judging.kept, judging.broken, nil, judging.counted()
}

// judging is the unchanged suites being run: which packages passed,
// how many mutants wait on each, and what is kept and broken so far.
type judging struct {
	ctx     context.Context
	tree    string
	opts    Options
	passed  map[string]bool
	waiting map[string]int
	kept    []work
	broken  []string
	suites  []Suite
}

// suite runs one package's unchanged tests and says whether the run
// was cancelled under it.
func (judge *judging) suite(in pkg) bool {
	world := judge.opts.world
	if err := warm(judge.ctx, judge.tree, in, noDuration, world); err != nil &&
		judge.ctx.Err() == nil {
		judge.opts.say("unchanged: %s cache warm failed: %v; "+
			"suite timing may include compilation", in.dir, err)
	}
	began := judge.opts.now()
	output, err, _ := test(judge.ctx, judge.tree, in, noDuration, world)
	if judge.ctx.Err() != nil {
		return true
	}
	judge.passed[in.dir] = err == nil
	if err != nil {
		said := unchangedFailure(output, err)
		judge.broken = append(judge.broken, in.dir+": "+said)
		judge.opts.say("unchanged: %s fails: %s", in.dir, said)
		judge.opts.unrun(in.dir, said)
		return false
	}
	took := judge.opts.now().Sub(began)
	judge.suites = append(judge.suites, NewSuite(in.dir, took, 0))
	judge.opts.say("unchanged: %s passes, %s", in.dir, About(took))
	return false
}

// counted gives each suite the number of mutants waiting on it.
func (judge *judging) counted() []Suite {
	for i := range judge.suites {
		judge.suites[i].mutants = judge.waiting[judge.suites[i].dir]
	}
	return judge.suites
}

// ownerWrites is the mode a mutated file is written with: the owner
// writes and everyone reads, defined as 0644 in sys/stat.h's bits.
const ownerWrites = 0o644

// Files is the file mutation a mutant run needs.
type Files interface {
	Chmod(string, fs.FileMode) error
	WriteFile(string, []byte, fs.FileMode) error
}

type localFiles struct{}

// Disk is the files of this machine, which a run changes for real.
func Disk() Files { return localFiles{} }

// Chmod changes one file's mode.
func (localFiles) Chmod(path string, mode fs.FileMode) error {
	return os.Chmod(path, mode)
}

// WriteFile writes one file with its mode.
func (localFiles) WriteFile(path string, body []byte, mode fs.FileMode) error {
	return os.WriteFile(path, body, mode)
}

// runOne writes one mutant into a worker's copy of the tree, runs its
// package's tests there, puts the original back, and says what became of it.
func runOne(
	ctx context.Context,
	tree string,
	job work,
	timeout time.Duration,
	files Files,
	world *contain.World,
) (out Outcome, damaged bool) {
	out = NewOutcome(job.mutant, "broken", "")
	if ctx.Err() != nil {
		out.state = "stopped"
		return out, false
	}
	path := filepath.Join(tree, job.mutant.file)
	original, err := os.ReadFile(path)
	if err != nil {
		out.failing = err.Error()
		return out, false
	}
	// the copy keeps the file's mode. a read-only source is still
	// editable here.
	if err := files.Chmod(path, ownerWrites); err != nil {
		out.failing = err.Error()
		return out, false
	}
	defer func() {
		if err := files.WriteFile(path, original, ownerWrites); err != nil {
			damaged = true
			out.state = "broken"
			restore := fmt.Sprintf("restore %s: %v",
				job.mutant.file, err)
			if out.failing != "" {
				restore = out.failing + "; " + restore
			}
			out.failing = restore
		}
	}()
	err = files.WriteFile(path, job.mutant.source, ownerWrites)
	if err != nil {
		out.failing = err.Error()
		return out, false
	}
	output, err, timedOut := test(ctx, tree, job.in, timeout, world)
	if ctx.Err() != nil {
		out.state = "stopped"
		return out, false
	}
	out.state, out.failing = classify(output, err, timedOut)
	return out, false
}

// test runs one package's tests in a copy of the tree, under nice and in
// the run's world, so the copy stands alone and reaches nothing of the
// caller's. it says what go test printed and whether it ran out of time.
func test(
	ctx context.Context,
	tree string,
	in pkg,
	timeout time.Duration,
	world *contain.World,
) ([]byte, error, bool) {
	// the build is not the tests' to time, so it has as long again. with
	// no timeout, go test is given none either: -timeout 0.
	bound, cancel := limited(ctx, timeout)
	defer cancel()
	// the package is in its module, so there is a way from one to the other
	inModule, _ := filepath.Rel(in.module, in.dir)
	// the first test failure stops the run. the source is checked where
	// it is written, not here.
	words := []string{"nice", "go", "test", "-count=1", "-failfast",
		"-vet=off"}
	words = append(words, "-timeout", goTimeout(timeout))
	words = append(words, "./"+filepath.ToSlash(inModule))
	cmd := exec.CommandContext(bound, words[count.First], words[count.One:]...)
	cmd.Dir = filepath.Join(tree, in.module)
	// each go test has a temp folder of its own, inside the worker's, and
	// it goes as soon as go test returns. a test binary killed at its
	// first failure or its timeout never cleans up after itself, and a
	// run of hours left every one of those behind until it ended.
	scratch, err := os.MkdirTemp(scratchOf(tree), "go-test-")
	if err != nil {
		return nil, err, false
	}
	defer os.RemoveAll(scratch)
	cmd.Env = world.Env(scratch)
	cmd.WaitDelay = waitDelay
	// go leads a group of its own, and stopping the run stops the group
	procgroup.Leading(cmd)
	output, err := cmd.CombinedOutput()
	return output, err, bound.Err() != nil
}

// warm builds what a package's tests need into the run's build cache,
// without running them. The run's cache starts empty, and the first
// suite would otherwise be timed with the standard library's build in
// it. No mutant's tests take that time.
//
// The timeout is held against the suite's time.
//
// A failure is told before the suite runs: its timing may include a build.
func warm(
	ctx context.Context,
	tree string,
	in pkg,
	timeout time.Duration,
	world *contain.World,
) error {
	bound, cancel := limited(ctx, timeout)
	defer cancel()
	inModule, _ := filepath.Rel(in.module, in.dir)
	cmd := exec.CommandContext(
		bound,
		"nice", "go", "list", "-deps", "-test", "-export",
		"./"+filepath.ToSlash(inModule),
	)
	cmd.Dir = filepath.Join(tree, in.module)
	cmd.Env = world.Env(world.Tmp())
	cmd.WaitDelay = waitDelay
	procgroup.Leading(cmd)
	return cmd.Run()
}

// lateOnes is the timed-out count as the progress line carries it, and
// nothing when there are none.
func lateOnes(late int) string {
	if count.None(late) {
		return ""
	}
	return fmt.Sprintf(", timed out %d", late)
}

// failedTest finds the tests go test reports as failed.
var failedTest = regexp.MustCompile(`(?m)^\s*--- FAIL: (?P<test>\S+)`)

// every is the count regexp has defined as all the matches there are.
const every = -1

// classify reads what go test said of a mutant: survived when the tests
// passed, unbuildable when the change does not compile, killed when a
// test failed, timed out when the tests ran past the bound with none
// failing, and broken when go could not run the tests at all.
func classify(output []byte, err error, timedOut bool) (string, string) {
	if err == nil {
		return "survived", ""
	}
	if bytes.Contains(output, []byte("[build failed]")) ||
		bytes.Contains(output, []byte("[setup failed]")) {
		return "unbuildable", ""
	}
	var tests []string
	named := failedTest.SubexpIndex("test")
	for _, match := range failedTest.FindAllSubmatch(output, every) {
		tests = append(tests, string(match[named]))
	}
	late := timedOut ||
		bytes.Contains(output, []byte("panic: test timed out"))
	switch {
	case late && count.None(len(tests)):
		return "timed out", ""
	case late:
		tests = append(tests, "(timed out)")
	case bytes.Contains(output, []byte("panic:")):
		tests = append(tests, "(panicked)")
	}
	if count.None(len(tests)) && !bytes.Contains(output, []byte("FAIL")) {
		return "broken", firstLine(output, err)
	}
	return "killed", strings.Join(tests, ",")
}

// linkerWarning is the start of a warning the linker prints, which says
// nothing of why a run failed.
const linkerWarning = "ld: warning:"

// firstLine is the first line go printed that says something, skipping "#"
// headings and the linker's warnings. with none, it is the error.
func firstLine(output []byte, err error) string {
	text := strings.TrimSpace(string(output))
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") &&
			!strings.HasPrefix(line, linkerWarning) {
			return line
		}
	}
	return err.Error()
}
