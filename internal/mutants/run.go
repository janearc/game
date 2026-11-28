package mutants

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/janearc/game/internal/contain"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/procgroup"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sample"
	"github.com/janearc/game/internal/toolchain"
)

// Options says how a run goes. Ask makes them with what every run has;
// the rest is said by a method each.
type Options struct {
	// only, when set, mutates only where file:function matches it.
	only *regexp.Regexp
	// again, when set, runs only the mutants named in it. ParseAgain reads
	// them from an earlier report.
	again map[string]bool
	// workers is how many mutants run at once, each in a copy of the
	// tree of its own.
	workers int
	// timeout, when more than nothing, is how long every mutant's tests
	// may run before it is taken as killed, whatever the package.
	//
	// with none, each package's mutants have suiteMargin times the time
	// its own unchanged suite took, and not less than timeoutFloor.
	timeout time.Duration
	// packages, when set, are the directories from the module root the
	// run is limited to, as the run's own lines name them. only narrows
	// the mutants within them.
	packages []string
	// limits is each package's mutant timeout, by its directory, once
	// the suites are measured. it is used when timeout is nothing.
	limits map[string]time.Duration
	// bench runs each suite unchanged, times it, and stops. the report then
	// holds the suites and no outcomes, and Estimate reads them.
	bench bool
	// tell, when set, is told what the run is doing, in sentences for a
	// person.
	tell func(string)
	// quietFor is how long the run may go without a word.
	quietFor time.Duration
	// now is the clock the run reads: the caller owns it.
	now func() time.Time
	// files writes a mutant into a tree and puts the original back: the
	// caller owns the disk.
	files Files
	// settled is handed the report if it is set. This is once every mutant
	// has an outcome and before the copies of the tree are removed.
	settled func(Report)
	// decided gets each survivor's report line if it is set.
	decided func(string)
	// recorded gets every mutant's report line as it finishes, whatever
	// its state, if it is set.
	recorded func(string)
	// filed gets every mutant's outcome as it finishes, but those of a
	// mutant that was stopped, if it is set.
	filed func(Outcome)
	// gaveUp gets each package whose unchanged suite could not be run
	// and why, if it is set.
	gaveUp func(dir, why string)
	// outside gets the digest of what lies beside the tree, once it is
	// copied, and afterCopy is called then, if they are set.
	outside   func(string, error)
	afterCopy func()
	// reused gets how many of the kept mutants have a known outcome that
	// stands, if it is set.
	reused func(int)
	// known gives the outcome a mutant already has, if it is set and has
	// one. a known outcome of a state that decides something stands for
	// a run of the mutant.
	known func(Mutant) (Outcome, bool)
	// estimated gets how many mutants will run and the longest the run
	// should take, once the suites are timed, if it is set.
	estimated func(int, time.Duration)
	// housed gets the run's own folder once it is made, if it is set.
	housed func(string)
	// place is the folder the copies of the tree are made in if it is set.
	// The caller chooses it. Where the copies are can decide whether the
	// tests pass in them.
	place string
	// world is what every go command of the run is given as its
	// environment. Run makes it and sets it on its own copy of the
	// options.
	world *contain.World
	// procs is the `GOMAXPROCS` every worker is given, empty for none.
	procs string
	// sampled, when set, runs a sample drawn from seed, each package
	// stopping as budget says, not every mutant.
	sampled bool
	seed    uint64
	budget  sample.Budget
	// whole, with sampled, draws the whole run as one population and
	// stops it on the run's interval, not each package's.
	whole bool
	// git, when set, is how the run asks git whether a reason beside its
	// code is stale.
	git repo.Runner
	// letBy is the reasons .mutants gives, by name. Run reads them and
	// sets them on its own copy, so a sample counts them outside.
	letBy map[string]string
}

// Ask is a run of that many workers, each mutant's tests given that
// long.
func Ask(workers int, timeout time.Duration) Options {
	return Options{workers: workers, timeout: timeout}
}

// Holding is the options giving every worker this `GOMAXPROCS`.
func (asked Options) Holding(procs string) Options {
	asked.procs = procs
	return asked
}

// OnlyWhere is the options mutating only where file:function matches.
func (asked Options) OnlyWhere(only *regexp.Regexp) Options {
	asked.only = only
	return asked
}

// Sampling is the options running a sample drawn from seed, each
// package stopping once its interval is within that many points either
// way. doc/game5-mutants.md says how.
func (asked Options) Sampling(seed uint64, within float64) Options {
	asked.sampled, asked.seed = true, seed
	asked.budget.HalfWidth = within
	return asked
}

// Whole is the options drawing a sample's mutants from every package in
// one draw, and stopping the run when its own interval is within what
// Sampling asked. Without Sampling it changes nothing.
func (asked Options) Whole() Options {
	asked.whole = true
	return asked
}

// Blaming is the options asking git, through runner, whether each
// reason beside its code is stale. Without it no reason is checked.
func (asked Options) Blaming(git repo.Runner) Options {
	asked.git = git
	return asked
}

// Spending is the options stopping a sample once that much of mutant
// runs is spent. The sample reads a budget of nothing as no limit, so
// nothing is given as the least time there is: it stops at the first
// check.
func (asked Options) Spending(budget time.Duration) Options {
	least := math.SmallestNonzeroFloat64
	asked.budget.Seconds = max(budget.Seconds(), least)
	return asked
}

// OnlyAgain is the options running only the mutants named, as
// ParseAgain read them from an earlier report.
func (asked Options) OnlyAgain(again map[string]bool) Options {
	asked.again = again
	return asked
}

// Benchmarking is the options running each suite unchanged, timing
// it, and stopping there.
func (asked Options) Benchmarking() Options {
	asked.bench = true
	return asked
}

// QuietAfter is the options saying something after that long quiet.
func (asked Options) QuietAfter(quietFor time.Duration) Options {
	asked.quietFor = quietFor
	return asked
}

// Nowed is the options reading the clock given.
func (asked Options) Nowed(now func() time.Time) Options {
	asked.now = now
	return asked
}

// Writing is the options changing files with the files given.
func (asked Options) Writing(files Files) Options {
	asked.files = files
	return asked
}

// Settling is the options handing the finished report to settled. It is
// handed over once every mutant has an outcome. This is before the copies
// of the tree are removed. Whoever must write the report down does so
// there. Then a slow removal cannot cost the report.
func (asked Options) Settling(settled func(Report)) Options {
	asked.settled = settled
	return asked
}

// Placing is the options making the copies of the tree in that folder,
// which the run makes if it is not there. Each run's copies are in a folder
// of their own in it, and the run removes that when it ends.
func (asked Options) Placing(place string) Options {
	asked.place = place
	return asked
}

// Deciding is the options giving decided the line Lines has for each
// survivor and timeout. ParseAgain reads it back. Killed mutants are
// not given.
func (asked Options) Deciding(decided func(string)) Options {
	asked.decided = decided
	return asked
}

// Recording is the options giving recorded the line Lines has for every
// mutant as it finishes, killed ones too. A caller writes them down as
// they come, so a run killed outright has left every line it finished.
func (asked Options) Recording(recorded func(string)) Options {
	asked.recorded = recorded
	return asked
}

// Estimating is the options giving estimated how many mutants will run
// and the longest the run should take. It is given them once, when the
// unchanged suites are timed, and not at all when no mutant will run.
func (asked Options) Estimating(estimated func(int, time.Duration)) Options {
	asked.estimated = estimated
	return asked
}

// Housing is the options giving housed the run's own folder, the one
// that holds its copies of the tree, its home and its cache, as soon as
// it is made. A run that dies outright leaves it, and whoever was told
// where it is can clear it.
func (asked Options) Housing(housed func(string)) Options {
	asked.housed = housed
	return asked
}

// house gives whoever asked the run's own folder, if anyone did.
func (asked Options) house(dir string) {
	if asked.housed != nil {
		asked.housed(dir)
	}
}

// estimate gives whoever asked the run's mutants and its bound, if
// anyone did.
func (asked Options) estimate(total int, bound time.Duration) {
	if asked.estimated != nil {
		asked.estimated(total, bound)
	}
}

// settle hands the report to whoever asked to see it settled, if anyone
// did.
func (asked Options) settle(found Report) {
	if asked.settled != nil {
		asked.settled(found)
	}
}

// Telling is the options telling someone what the run is doing, in
// sentences for a person.
func (asked Options) Telling(tell func(string)) Options {
	asked.tell = tell
	return asked
}

// String is the options as the run says them when it starts: the
// workers, the time a mutant has, and what narrows or shortens it.
func (asked Options) String() string {
	allowed := "a measured time for each package"
	if asked.timeout > noDuration {
		allowed = asked.timeout.String() + " a mutant"
	}
	said := fmt.Sprintf("%d workers, %s", asked.workers, allowed)
	if count.Positive(len(asked.packages)) {
		said += ", packages " + strings.Join(asked.packages, ", ")
	}
	if asked.only != nil {
		said += ", only " + asked.only.String()
	}
	if asked.again != nil {
		said += fmt.Sprintf(", %d again", len(asked.again))
	}
	if asked.place != "" {
		said += ", copies in " + asked.place
	}
	if asked.bench {
		said += ", a bench"
	}
	if asked.sampled {
		said += fmt.Sprintf(", a sample from seed %d", asked.seed)
	}
	if asked.sampled && asked.whole {
		said += ", the whole run as one draw"
	}
	return said
}

// say tells the person, when anyone is listening.
func (asked Options) say(format string, args ...any) {
	if asked.tell != nil {
		asked.tell(fmt.Sprintf(format, args...))
	}
}

// Outcome is what became of one mutant.
type Outcome struct {
	mutant Mutant
	// state is killed, survived, timed out, equivalent, unbuildable,
	// broken or stopped.
	//
	// timed out means the tests ran past the bound with none failing, so
	// nothing is known of it. broken means the tests could not be run on
	// it, and failing says why. stopped means the run was cancelled
	// before it.
	state string
	// failing is the tests that failed on it first, comma separated.
	failing string
}

// NewOutcome is what became of this mutant: its state, and the tests
// that failed on it or why they could not run.
func NewOutcome(mutant Mutant, state, failing string) Outcome {
	return Outcome{mutant: mutant, state: state, failing: failing}
}

// Mutant is the mutant the outcome is of.
func (made Outcome) Mutant() Mutant { return made.mutant }

// State is what became of the mutant: killed, survived, timed out,
// equivalent, unbuildable, broken or stopped.
func (made Outcome) State() string { return made.state }

// Failing is the tests that failed on it first, comma separated, or
// why the tests could not run when it is broken.
func (made Outcome) Failing() string { return made.failing }

// Suite is one package's tests run unchanged. it holds how long they took
// and how many mutants wait on them.
type Suite struct {
	dir     string
	took    time.Duration
	mutants int
}

// NewSuite is the unchanged suite of the package in dir, which took that
// long and has that many mutants waiting on it.
func NewSuite(dir string, took time.Duration, mutants int) Suite {
	return Suite{dir: dir, took: took, mutants: mutants}
}

// Dir is the package's directory from the root.
func (suite Suite) Dir() string { return suite.dir }

// Took is how long the unchanged suite ran.
func (suite Suite) Took() time.Duration { return suite.took }

// Mutants is how many mutants wait on the suite.
func (suite Suite) Mutants() int { return suite.mutants }

// Alone is how long the suite's mutants would take one after another.
func (suite Suite) Alone() time.Duration {
	return suite.took * time.Duration(suite.mutants)
}

// Report is what a run found.
type Report struct {
	outcomes []Outcome
	// untested is packages with source but no tests. nothing was run there.
	untested []string
	// broken is the packages whose tests fail, or do not build, before any
	// change, and the modules go could not list, with what go said. their
	// mutants were not run.
	broken []string
	// stale is the names in .mutants the source no longer has.
	stale []string
	// staleIn is the file each stale name was read from. a name it
	// does not have is from .mutants.
	staleIn map[string]string
	// suites is each sound package's unchanged suite, timed, with the
	// count of its mutants.
	suites []Suite
	// sample is a sampled run's estimate lines: one per package, then
	// the whole run. a census has none.
	sample []string
	// scores is each package's score: every package of a sample, and
	// each of a census.
	scores []Score
	// warnings is what reading the reasons had to say: a reason given
	// twice, a file whose source is gone, a stale reason. none fails.
	warnings []string
}

// NewReport is a report of these outcomes, the packages with source and
// no tests, the packages whose tests could not be run, the stale lines of
// .mutants and the suites.
func NewReport(outcomes []Outcome, untested, broken, stale []string,
	suites []Suite) Report {
	return Report{outcomes: outcomes, untested: untested, broken: broken,
		stale: stale, suites: suites}
}

// Outcomes is what became of each mutant, in the run's order.
func (found Report) Outcomes() []Outcome { return found.outcomes }

// Untested is the packages with source but no tests.
func (found Report) Untested() []string { return found.untested }

// Broken is the packages whose tests fail before any change, and the
// modules go could not list, with what go said.
func (found Report) Broken() []string { return found.broken }

// Stale is the names in .mutants the source no longer has.
func (found Report) Stale() []string { return found.stale }

// StaleIn is the file a stale name was read from: .mutants, or the
// file beside the code it is about.
func (found Report) StaleIn(name string) string {
	if file := found.staleIn[name]; file != "" {
		return file
	}
	return rootFile
}

// Suites is each sound package's unchanged suite, timed.
func (found Report) Suites() []Suite { return found.suites }

// Warnings is what reading the reasons had to say, none of which fails
// the run: a reason given twice, a file whose source is gone, a stale
// reason.
func (found Report) Warnings() []string { return found.warnings }

// Sample is a sampled run's estimate lines, each beginning "sample:":
// one per package, then one for the whole run. A census has none.
func (found Report) Sample() []string { return found.sample }

// Estimate is the longest the run should take with that many workers. it
// counts every mutant as running its package's whole unchanged suite. a
// bound, not a promise.
func (found Report) Estimate(workers int) time.Duration {
	var total time.Duration
	for _, suite := range found.suites {
		total += suite.Alone()
	}
	return total / time.Duration(max(count.One, workers))
}

// tenth is how finely About rounds, defined as a tenth of a second.
const tenth = 100 * time.Millisecond

// minuteOfHour is how many minutes an hour holds, defined as sixty.
const minuteOfHour = 60

// About formats a duration in hours, minutes, or seconds.
func About(took time.Duration) string {
	took = took.Round(tenth)
	switch {
	case took >= time.Hour:
		hours := int(took.Hours())
		minutes := int(took.Minutes()) % minuteOfHour
		return fmt.Sprintf("%dh%02dm", hours, minutes)
	case took >= time.Minute:
		minutes := int(took.Minutes())
		seconds := int(took.Seconds()) % minuteOfHour
		return fmt.Sprintf("%dm%02ds", minutes, seconds)
	}
	return fmt.Sprintf("%.1fs", took.Seconds())
}

// Lines is the report as written to a file, one mutant a line: its
// state, where it is, its name, and the tests that failed on it.
// ParseAgain reads it back.
func (found Report) Lines() []string {
	var out []string
	for _, made := range found.outcomes {
		out = append(out, made.line())
	}
	return out
}

// line is an outcome as the report file carries it.
func (made Outcome) line() string {
	return fmt.Sprintf(
		"%-10s %s:%d %s\t%s",
		made.state,
		made.mutant.file,
		made.mutant.line,
		made.mutant.Name(),
		made.failing,
	)
}

// ParseAgain reads an earlier report and returns the names of the
// mutants that survived, for Options.Again. one that timed out was
// counted killed, and is not run again.
func ParseAgain(text string) map[string]bool {
	again := map[string]bool{}
	for line := range strings.SplitSeq(text, "\n") {
		rest, found := strings.CutPrefix(line, "survived")
		if !found {
			continue
		}
		// the name runs to the tab, whitespace and all
		rest, _, _ = strings.Cut(strings.TrimLeft(rest, " "), "\t")
		// file:line comes before the name; the name starts after it
		_, name, _ := strings.Cut(rest, " ")
		again[name] = true
	}
	return again
}

// pkg is one package go would build. it has its directory from the root,
// its module, the files go compiles here, and whether it has tests.
type pkg struct {
	dir     string
	module  string
	sources []string
	tested  bool
}

// work is one mutant and the package it is in.
type work struct {
	mutant Mutant
	in     pkg
}

// gather is every mutant the options want, over every tested package.
// packages with source but no tests are untested.
func gather(root string, pkgs []pkg, opts Options) ([]work, []string, error) {
	var all []work
	var untested []string
	for _, in := range pkgs {
		if !opts.inPackages(in.dir) {
			continue
		}
		if !in.tested {
			untested = append(untested, in.dir)
			opts.say(
				"untested: %s has source and no tests; "+
					"nothing will run there",
				in.dir,
			)
			continue
		}
		for _, source := range in.sources {
			found, err := of(root, source)
			if err != nil {
				built := runtime.Version()
				explained := toolchain.Explain(root, built, err)
				return nil, nil, explained
			}
			for _, mutant := range found {
				if opts.wants(mutant) {
					all = append(all, work{mutant, in})
				}
			}
		}
	}
	return all, untested, nil
}

// tellPlanned says how many mutants there are and in how many packages.
func tellPlanned(opts Options, all []work) {
	selected := map[string]bool{}
	for _, job := range all {
		selected[job.in.dir] = true
	}
	noun := "packages"
	if len(selected) == count.One {
		noun = "package"
	}
	opts.say(
		"mutants: %d in %d %s at %s; each suite runs unchanged first",
		len(all),
		len(selected),
		noun,
		opts,
	)
}

// noDuration is no time at all.
var noDuration time.Duration

// Run is the mutation run over the tree at root. each mutant the options
// want runs against its package's tests. survivors that .mutants or a
// file beside their code names are marked equivalent, and names they
// have that the source does not are stale.
func Run(ctx context.Context, root string, opts Options) (*Report, error) {
	if opts.now == nil || opts.files == nil || opts.quietFor <= noDuration {
		return nil, errors.New("a run needs Nowed, QuietAfter " +
			"and Writing: the caller owns the clock and the disk")
	}
	// the root is made absolute so that what lies beside it is measured
	// from one place
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	read, err := readReasons(root, opts.git)
	if err != nil {
		return nil, err
	}
	equivalents, warnings := read.letBy, read.warnings
	opts, err = openWorld(opts)
	if err != nil {
		unmade := NewReport(nil, nil, []string{err.Error()}, nil, nil)
		return &unmade, nil
	}
	// the run's folder goes when Run returns, after the report has been
	// handed over, and with it the home, the cache and the copies
	defer opts.world.Remove()
	pkgs, broken, err := packages(root, opts.world)
	if err != nil {
		return nil, err
	}
	if err := opts.checkPackages(pkgs); err != nil {
		return nil, err
	}
	all, untested, err := gather(root, pkgs, opts)
	if err != nil {
		return nil, err
	}
	opts.letBy = equivalents
	report := NewReport(nil, untested, broken, nil, nil)
	report.warnings = warnings
	tellPlanned(opts, all)
	done := runAll(ctx, root, all, opts)
	report.outcomes, report.suites = done.outcomes, done.suites
	report.sample, report.scores = done.sample, done.scores
	report.broken = append(report.broken, done.broken...)
	if done.refused != nil {
		return &report, done.refused
	}
	markEquivalent(report.outcomes, equivalents)
	if opts.only == nil && opts.again == nil {
		report.stale = stale(equivalents, all)
		report.staleIn = read.from
	}
	if !opts.bench {
		opts.settle(report)
	}
	return &report, ctx.Err()
}

// markEquivalent marks the survivors that .mutants names.
func markEquivalent(outcomes []Outcome, equivalents map[string]string) {
	for at := range outcomes {
		made := &outcomes[at]
		if made.state == "survived" &&
			equivalents[made.mutant.Name()] != "" {
			made.state = "equivalent"
		}
	}
}

// stale finds names in equivalents not used by any mutant.
func stale(equivalents map[string]string, all []work) []string {
	seen := map[string]bool{}
	for _, job := range all {
		seen[job.mutant.Name()] = true
	}
	var out []string
	for name := range equivalents {
		if !seen[name] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// wants says whether the options include a mutant.
func (asked Options) wants(mutant Mutant) bool {
	if asked.only != nil && !asked.only.MatchString(mutant.where()) {
		return false
	}
	return asked.again == nil || asked.again[mutant.Name()]
}

// skipped is whether the search for modules passes over a directory, as go
// does, and over vendored trees and bin at the root.
func skipped(root, path, name string) bool {
	switch name {
	case ".git", "testdata", "vendor", "node_modules":
		return true
	case "bin":
		return filepath.Dir(path) == root
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// modules is the directories under root holding a go.mod, from the root.
func modules(root string) ([]string, error) {
	finding := &finding{root: root}
	return finding.out, filepath.WalkDir(root, finding.visit)
}

// finding is a walk of a tree for its modules, and the ones found so
// far, from the root.
type finding struct {
	root string
	out  []string
}

// visit reads one entry: a directory go would skip is skipped, and a
// go.mod names its directory a module.
func (found *finding) visit(path string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if entry.IsDir() {
		skip := path != found.root &&
			skipped(found.root, path, entry.Name())
		if skip {
			return filepath.SkipDir
		}
		return nil
	}
	if entry.Name() == "go.mod" {
		// the path is under the root the walk began at, so Rel can
		rel, _ := filepath.Rel(found.root, filepath.Dir(path))
		found.out = append(found.out, rel)
	}
	return nil
}

// packages finds every module under root and asks go for the packages in
// each. whatever go cannot list is returned as broken, with what go said.
func packages(root string, world *contain.World) ([]pkg, []string, error) {
	env := world.Env(world.Tmp())
	found, err := modules(root)
	if err != nil {
		return nil, nil, err
	}
	var pkgs []pkg
	var broken []string
	for _, module := range found {
		listed, said := list(root, module, env)
		pkgs = append(pkgs, listed...)
		broken = append(broken, said...)
	}
	return pkgs, broken, nil
}

// listFormat is the format for go list output. it shows dir, go files,
// test count, and error if any, tab apart, in the order the listed
// fields name.
const listFormat = "{{.Dir}}\t{{join .GoFiles \" \"}}\t" +
	"{{len .TestGoFiles}}\t{{len .XTestGoFiles}}\t" +
	"{{if .Error}}{{printf \"%q\" .Error.Err}}{{end}}"

// the fields of one go list line, as listFormat defines them.
const (
	dirField     = 0    // defined by listFormat: .Dir
	sourcesField = 1    // defined by listFormat: the go files
	testsField   = 2    // defined by listFormat: how many test files
	xtestsField  = 3    // defined by listFormat: how many external
	errorField   = 4    // defined by listFormat: the error, quoted
	listedFields = 5    // defined by listFormat: five, tab apart
	noTestFiles  = "00" // defined here: no test files of either kind
)

// listed is one package as go list printed it, read by its fields.
type listed struct {
	fields []string
}

// field is one of the line's fields by its place.
func (line listed) field(at int) string { return line.fields[at] }

// list finds packages in a module, without the workspace, in the run's
// world. broken lines are modules go cannot list or packages with errors.
func list(root, module string, env []string) (pkgs []pkg, broken []string) {
	cmd := exec.Command("go", "list", "-e", "-f", listFormat, "./...")
	cmd.Dir = filepath.Join(root, module)
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		said := err.Error()
		if errors.As(err, &exit) {
			said = firstLine(exit.Stderr, err)
		}
		return nil, []string{module + ": go list: " + said}
	}
	for text := range strings.SplitSeq(string(out), "\n") {
		line := listed{fields: strings.Split(text, "\t")}
		if len(line.fields) != listedFields {
			// the lines between packages, and the empty last one
			continue
		}
		dir, err := relative(root, line.field(dirField))
		if err != nil {
			said := line.field(dirField) + ": " + err.Error()
			broken = append(broken, said)
			continue
		}
		if quoted := line.field(errorField); quoted != "" {
			// quoted, so a message with a line break or a tab in it
			// is still one field
			said, err := strconv.Unquote(quoted)
			if err != nil {
				said = quoted
			}
			broken = append(broken, dir+": "+said)
			continue
		}
		if line.field(sourcesField) == "" {
			// nothing go compiles here, so nothing to change
			continue
		}
		testFiles := line.field(testsField) + line.field(xtestsField)
		found := pkg{dir: dir, module: module,
			tested: testFiles != noTestFiles}
		for _, name := range strings.Fields(line.field(sourcesField)) {
			source := filepath.Join(dir, name)
			found.sources = append(found.sources, source)
		}
		pkgs = append(pkgs, found)
	}
	return pkgs, broken
}

// relative is dir from root, with symlinks resolved.
func relative(root, dir string) (string, error) {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	return filepath.Rel(root, dir)
}

// copyTree copies the repository into dir, leaving out .git and bin at the
// root and keeping each file's permissions. symbolic links are not copied.
// The copy stops at the next entry once ctx is cancelled.
func copyTree(ctx context.Context, root, dir string) error {
	copying := copying{ctx: ctx, root: root, dir: dir}
	return filepath.WalkDir(root, copying.visit)
}

// copying is a copy of the tree at root into dir.
type copying struct {
	ctx       context.Context
	root, dir string
}

// folderMode is the mode a copied directory is made with: the owner
// writes, everyone reads and enters, defined as 0755 in sys/stat.h's
// bits.
const folderMode = 0o755

// visit copies one entry: a directory is made, a regular file is
// written with its permissions, and anything else is left.
func (copy copying) visit(path string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if err := copy.ctx.Err(); err != nil {
		return err
	}
	// the path is under the root the walk began at, so there is a way
	// from one to the other
	rel, _ := filepath.Rel(copy.root, path)
	to := filepath.Join(copy.dir, rel)
	if entry.IsDir() {
		atRoot := filepath.Dir(path) == copy.root
		if atRoot && (entry.Name() == ".git" || entry.Name() == "bin") {
			return filepath.SkipDir
		}
		return os.MkdirAll(to, folderMode)
	}
	if !entry.Type().IsRegular() {
		return nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// a file just read has a mode; if it is gone it keeps the owner's
	perm := os.FileMode(ownerWrites)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	return os.WriteFile(to, content, perm)
}

// openWorld is the options with the run's folder made, in the place they
// name, and the environment the run's go commands are given. The
// caller's go is asked where its modules are. A variable the caller left
// unset has a default, and the workers need the path.
//
// The run says what its workers can reach as its first words.
func openWorld(opts Options) (Options, error) {
	caller := os.Environ()
	where, err := contain.Locate(caller)
	if err != nil {
		return opts, fmt.Errorf("finding the module cache: %w", err)
	}
	disk := contain.Disk()
	opts.world, err = contain.Make(disk, opts.place, caller, where)
	if err != nil {
		return opts, fmt.Errorf("making the run's folders: %w", err)
	}
	opts.world.Hold(opts.procs)
	opts.house(opts.world.Dir())
	tellWorld(opts)
	return opts, nil
}

// tellWorld says what the workers can reach.
func tellWorld(opts Options) {
	held := ""
	if opts.procs != "" {
		held = "; GOMAXPROCS is " + opts.procs
	}
	opts.say(
		"environment: cleared, the workers keep PATH and go's own "+
			"module paths, fetch settings and toolchain; "+
			"HOME is %s, TMPDIR is a folder of each go test's own "+
			"inside %s, GOCACHE is %s; all go with the run%s",
		opts.world.Home(), opts.world.Dir(), opts.world.Cache(), held,
	)
}

// beside is the directories outside root that the modules' go.mod files
// replace a module with by a relative path, as a stack's members name
// each other: ../puzzlemouth. a worker's tree needs them where go looks.
//
// one that holds the whole tree is refused rather than copied, and so is
// one whose directory is not there. env is the environment go mod edit is
// run in.
func beside(root string, modules, env []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	for _, module := range modules {
		dir := filepath.Join(root, module)
		replaced, err := replaces(dir, env)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", module, err)
		}
		for _, path := range replaced {
			at := filepath.Join(dir, path)
			here := within(root, at)
			if filepath.IsAbs(path) || here || seen[at] {
				continue
			}
			if err := copyable(real, at); err != nil {
				return nil, fmt.Errorf("%s: go.mod replaces a "+
					"module with %s, %w", module, path, err)
			}
			seen[at] = true
			out = append(out, at)
		}
	}
	return out, nil
}

// copyable is why the directory at, which a go.mod replaces a module
// with, cannot be copied beside the tree at real, or nil. a link is
// followed first, as the copy follows it, so one that leads to the tree
// or above it is refused as the tree itself is.
func copyable(real, at string) error {
	led, err := filepath.EvalSymlinks(at)
	if err != nil {
		return fmt.Errorf("which is not there: %v", err)
	}
	if within(led, real) {
		return errors.New("which holds the tree")
	}
	return nil
}

// replaces is the directories a module's go.mod replaces modules with, as
// go mod edit reads it, in the environment given.
func replaces(dir string, env []string) ([]string, error) {
	cmd := exec.Command("go", "mod", "edit", "-json")
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		said := err.Error()
		if errors.As(err, &exit) {
			said = firstLine(exit.Stderr, err)
		}
		return nil, errors.New("go mod edit: " + said)
	}
	var mod struct {
		Replace []struct {
			New struct{ Path, Version string }
		}
	}
	if err := json.Unmarshal(out, &mod); err != nil {
		return nil, fmt.Errorf("go mod edit: %w", err)
	}
	var dirs []string
	for _, each := range mod.Replace {
		// a replacement with a version is a module, not a directory
		if each.New.Version == "" {
			dirs = append(dirs, each.New.Path)
		}
	}
	return dirs, nil
}

// within is whether path is dir or under it. both are absolute and clean.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." &&
		!strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// laid is a directory to copy into each worker's folder: where its links
// lead, and where it lies from the nearest folder holding all of them.
type laid struct {
	from, rel string
}

// layout is root first and then each directory beside it, each with
// where it is copied from and to. The nearest folder holding root and
// everything beside it is where the layout is measured from.
func layout(root string, outside []string) ([]laid, error) {
	common := root
	for _, dir := range outside {
		for !within(common, dir) {
			common = filepath.Dir(common)
		}
	}
	var out []laid
	for _, dir := range append([]string{root}, outside...) {
		from, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return nil, err
		}
		// the common folder holds the directory, so there is a way
		// from one to the other
		rel, _ := filepath.Rel(common, dir)
		out = append(out, laid{from: from, rel: rel})
	}
	return out, nil
}

// workerOf is the folder of the nth worker's copies in the run's folder.
func workerOf(temp string, nth int) string {
	return filepath.Join(temp, fmt.Sprintf("worker%d", nth))
}

// copyTrees makes one tree per worker in the run's folder, with each
// directory in outside laid beside it as it lies beside root, so a
// relative replace finds it. The trees returned are root's copies. The
// run removes the folder.
//
// A copy that fails takes the workers made so far with it, so a report
// is not settled beside half a copy.
func copyTrees(ctx context.Context, root string, outside []string,
	workers int, temp string) ([]string, error) {
	lay, err := layout(root, outside)
	if err != nil {
		return nil, err
	}
	trees := make([]string, max(count.One, workers))
	for i := range trees {
		worker := workerOf(temp, i)
		trees[i] = filepath.Join(worker, lay[count.First].rel)
		err := copyWorker(ctx, worker, lay)
		if err == nil {
			err = os.MkdirAll(scratchOf(trees[i]), folderMode)
		}
		if err != nil {
			cleanup := removeCopies(trees[:i+count.One], os.RemoveAll)
			for made := range trees[:i+count.One] {
				worker := workerOf(temp, made)
				if gone := os.RemoveAll(worker); gone != nil {
					cleanup = errors.Join(cleanup,
						fmt.Errorf("remove %s: %w", worker, gone))
				}
			}
			if cleanup != nil {
				return nil, errors.Join(err, copyCleanupFailure{cleanup})
			}
			return nil, err
		}
	}
	return trees, nil
}

// copyCleanupFailure keeps cleanup trouble distinguishable on cancellation.
type copyCleanupFailure struct{ err error }

// Error describes the cleanup failure.
func (failed copyCleanupFailure) Error() string { return failed.err.Error() }

// Unwrap gives the underlying cleanup failure.
func (failed copyCleanupFailure) Unwrap() error { return failed.err }

// removeCopies removes every partial tree and its scratch, reporting any
// that remain rather than hiding cleanup failures behind the copy error.
func removeCopies(trees []string, remove func(string) error) error {
	var trouble error
	for _, tree := range trees {
		for _, path := range []string{tree, scratchOf(tree)} {
			if err := remove(path); err != nil {
				trouble = errors.Join(trouble,
					fmt.Errorf("remove %s: %w", path, err))
			}
		}
	}
	return trouble
}

// copyWorker copies each directory of the layout into the worker's
// folder.
func copyWorker(ctx context.Context, worker string, lay []laid) error {
	for _, each := range lay {
		err := copyTree(ctx, each.from, filepath.Join(worker, each.rel))
		if err != nil {
			return err
		}
	}
	return nil
}

// scratchOf is the worker's temp folder: a folder beside its tree, inside
// the folder of the run's copies. Each go test is given a folder of its
// own in it, removed when that go test returns; anything left past that
// goes with the copies.
//
// It's beside the tree and not in it, so no mutant sees it.
func scratchOf(tree string) string {
	return filepath.Join(filepath.Dir(tree), "tmp-"+filepath.Base(tree))
}

// ran is what runAll made of the mutants. It holds their outcomes and
// the packages that could not be run. It holds the suites too.
//
// refused is why the run did not go on to the mutants, when it did not.
type ran struct {
	outcomes []Outcome
	broken   []string
	suites   []Suite
	sample   []string
	scores   []Score
	refused  error
}

// suiteMargin is how many times a suite's own time a mutant's timeout
// must be. The suite is timed alone in the first copy.
//
// Mutants' tests run beside the other workers' on a machine that is
// doing other things. The package is built again for each. So they take
// longer than the suite did.
//
// Twice is the least that has held. With six workers a suite of 54s was
// held by a timeout of 120s. On a suite of 1m09s a timeout of 60s timed
// out 273 mutants the tests had not caught.
//
// It's defined here: a judgement from those runs, not a rule of go test.
const suiteMargin = 2

// tooShort is the refusal to start when the timeout is less than
// suiteMargin times the time of the dearest suite. It is nothing when
// the timeout is enough.
//
// Mutants that time out are not known to be killed. Each one the tests
// do not catch would be lost to a timeout that cannot be met.
func tooShort(suites []Suite, timeout time.Duration) error {
	var dear Suite
	for _, suite := range suites {
		if suite.took > dear.took {
			dear = suite
		}
	}
	needed := suiteMargin * dear.took
	if timeout >= needed {
		return nil
	}
	// the timeout to use is said in whole seconds, and never less
	whole := needed.Truncate(time.Second)
	if whole < needed {
		whole += time.Second
	}
	return fmt.Errorf(
		"the unchanged suite of %s took %s and --timeout is %s; "+
			"mutants run beside each other take longer than the "+
			"suite alone, so those the tests do not catch would "+
			"time out and could hide survivors; use --timeout %s "+
			"or more",
		dear.dir,
		About(dear.took),
		About(timeout),
		whole,
	)
}

// unreached is the outcome of each mutant of all as a run stopped before it.
func unreached(all []work) []Outcome {
	var out []Outcome
	for _, job := range all {
		out = append(out, NewOutcome(job.mutant, "stopped", ""))
	}
	return out
}

// runAll runs each suite unchanged in the first tree and says what the
// whole run would cost. Unless this is a bench it then runs the mutants
// of the sound packages over every tree. If the run is stopped while the
// trees are copied then nothing has run. Its mutants are stopped.
func runAll(
	ctx context.Context,
	root string,
	all []work,
	opts Options,
) ran {
	var modules []string
	for _, job := range all {
		if !slices.Contains(modules, job.in.module) {
			modules = append(modules, job.in.module)
		}
	}
	outside, err := beside(root, modules, opts.world.Env(opts.world.Tmp()))
	if err != nil {
		return ran{broken: []string{"copying the tree: " + err.Error()}}
	}
	trees, err := copyTrees(ctx, root, outside, opts.workers,
		opts.world.Dir())
	if err != nil && ctx.Err() != nil {
		return stoppedCopies(all, opts.bench, err)
	}
	if err != nil {
		return ran{broken: []string{"copying the tree: " + err.Error()}}
	}
	opts.copied(root, outside, len(trees))
	first := trees[count.First]
	kept, broken, rest, suites := sound(ctx, first, all, opts)
	if count.Positive(len(kept)) && ctx.Err() == nil {
		bound := Report{suites: suites}.Estimate(len(trees))
		opts.say(
			"estimate: at most about %s, %d mutants at %d workers",
			About(bound),
			len(kept),
			len(trees),
		)
		opts.estimate(len(kept), bound)
	}
	if opts.bench {
		return ran{broken: broken, suites: suites}
	}
	if opts.timeout > noDuration {
		refused := tooShort(suites, opts.timeout)
		if refused != nil {
			return ran{broken: broken, suites: suites, refused: refused}
		}
	} else {
		opts = opts.measured(suites)
	}
	opts.preview(kept)
	made := runKept(ctx, trees, kept, rest, opts)
	made.broken, made.suites = broken, suites
	return made
}

// stoppedCopies preserves cleanup failures when cancellation stops copying.
func stoppedCopies(all []work, bench bool, err error) ran {
	var stopped ran
	if !bench {
		stopped.outcomes = unreached(all)
	}
	var cleanup copyCleanupFailure
	if errors.As(err, &cleanup) {
		stopped.broken = []string{"cleaning copied trees: " + cleanup.Error()}
	}
	return stopped
}

// runKept runs the kept mutants over the trees, in the order the pace
// gives and until it stops, and returns every outcome in listing order
// with its estimate lines and scores. mutants never reached are marked
// stopped; a sample leaves out those it never started.
func runKept(
	ctx context.Context,
	trees []string,
	kept, rest []work,
	opts Options,
) ran {
	outcomes := make([]Outcome, len(kept), len(kept)+len(rest))
	for i, job := range kept {
		outcomes[i] = NewOutcome(job.mutant, "stopped", "")
	}
	for _, job := range rest {
		unreached := NewOutcome(job.mutant, "stopped", "")
		outcomes = append(outcomes, unreached)
	}
	workerCtx, stopWorkers := context.WithCancel(ctx)
	defer stopWorkers()
	running := &running{
		ctx: workerCtx, stop: stopWorkers,
		kept: kept, outcomes: outcomes, opts: opts,
		pace: opts.pacing(kept), next: make(chan int, len(trees)),
		done: make(chan int), took: make([]time.Duration, len(kept)),
		started: make([]bool, len(kept)),
	}
	for _, tree := range trees {
		running.group.Add(count.One)
		go running.worker(tree)
		running.hand()
	}
	go running.finish()
	follow(running.done, outcomes, len(kept), opts, running.finished)
	if opts.sampled {
		outcomes = startedOnly(outcomes, running.started)
	}
	return ran{outcomes: outcomes, sample: running.pace.lines(),
		scores: running.pace.scores()}
}

// startedOnly is the outcomes of the kept mutants that were started,
// and every outcome past them.
func startedOnly(outcomes []Outcome, started []bool) []Outcome {
	var out []Outcome
	for i, made := range outcomes {
		if i >= len(started) || started[i] {
			out = append(out, made)
		}
	}
	return out
}

// running is the mutants being run over the trees: the ones to run,
// where each outcome goes and how long each took, which were started,
// the pace that picks the next, the channel the next index comes on and
// the channel a finished index goes out on.
type running struct {
	ctx      context.Context
	stop     context.CancelFunc
	kept     []work
	outcomes []Outcome
	took     []time.Duration
	started  []bool
	opts     Options
	pace     pace
	next     chan int
	closed   bool
	done     chan int
	group    sync.WaitGroup
}

// worker runs each mutant it is handed in one tree, until next closes.
func (run *running) worker(tree string) {
	defer run.group.Done()
	for index := range run.next {
		made, took, damaged := run.one(tree, index)
		run.outcomes[index], run.took[index] = made, took
		if damaged {
			run.stop()
		}
		run.done <- index
	}
}

// one runs one mutant in a tree. a sample spends time, so there it is
// timed by the run's clock; the census reads the clock no more than it
// did, and takes no time.
func (run *running) one(tree string, index int) (Outcome, time.Duration, bool) {
	job := run.kept[index]
	bound := run.opts.limitOf(job.in.dir)
	if made, standing := run.opts.standing(job.mutant); standing {
		return made, noDuration, false
	}
	files, world := run.opts.files, run.opts.world
	if !run.opts.sampled {
		made, damaged := runOne(run.ctx, tree, job, bound, files, world)
		return made, noDuration, damaged
	}
	began := run.opts.now()
	made, damaged := runOne(run.ctx, tree, job, bound, files, world)
	return made, run.opts.now().Sub(began), damaged
}

// hand starts the next mutant the pace gives. Once there is none, or
// the run is cancelled, next closes and the workers finish what they
// hold. next has room for one a worker, and no more than one a worker
// is ever out, so the hand never waits.
func (run *running) hand() {
	if run.closed {
		return
	}
	index, more := count.Nothing, false
	if run.ctx.Err() == nil {
		index, more = run.pace.next()
	}
	if !more {
		run.closed = true
		close(run.next)
		return
	}
	run.started[index] = true
	run.next <- index
}

// finished gives the pace a finished mutant, and hands out the next in
// its place.
func (run *running) finished(index int) {
	run.pace.record(index, run.outcomes[index], run.took[index])
	run.hand()
}

// finish closes done once every worker has.
func (run *running) finish() {
	run.group.Wait()
	close(run.done)
}

// pace is what decides the order mutants start in and when they stop
// starting: the census, or a sample. The runner asks it for the next
// mutant as a worker frees up, and gives back each outcome.
type pace interface {
	// next is the index of the next mutant to start, and false when no
	// more are to start.
	next() (int, bool)
	// record is what became of a mutant, and how long it ran.
	record(index int, made Outcome, took time.Duration)
	// lines is what the pace has to say of the run once it ends.
	lines() []string
	// scores is each package's score once the run ends.
	scores() []Score
}

// pacing is the pace these options ask for over the kept mutants.
func (asked Options) pacing(kept []work) pace {
	if asked.sampled {
		return drawing(kept, asked)
	}
	return counting(kept, asked.letBy)
}

// census is every mutant, in listing order, never stopping early, and
// each package's tally of what became of them.
type census struct {
	total, at int
	letBy     map[string]string
	// in is the package of each kept index, by its place in packages.
	in       []int
	packages []tallied
}

// next is the mutant after the last, until there is none.
func (every *census) next() (int, bool) {
	if every.at >= every.total {
		return count.Nothing, false
	}
	every.at++
	return count.Last(every.at), true
}

// record tallies a mutant that ran in its package. a census stops for
// nothing, and takes no time.
func (every *census) record(index int, made Outcome, _ time.Duration) {
	fate, did := fateOf(made, every.letBy)
	if !did {
		return
	}
	in := &every.packages[every.in[index]]
	in.run++
	switch fate {
	case sample.Killed:
		in.killed++
	case sample.Survived:
		in.survived++
	}
}

// lines is nothing: a census says its tally and no estimate.
func (*census) lines() []string { return nil }

// the bounds the docs give: a mutant's build as long again as its
// tests, and go test five seconds to let go of its output once it is
// stopped. an unchanged suite has no limit at all.
const (
	buildTimes = 2               // defined by the docs: as long again
	waitDelay  = 5 * time.Second // defined by the docs: five seconds
)

// everyFifty is how often follow speaks by count: every fifty mutants
// done, defined by the docs.
const everyFifty = 50

// follow reads the finished mutants as they come and says how far the
// run has got, every fifty or after thirty quiet seconds, with the time
// so far and about how much is left. each finished index is given to
// finished once it is counted.
func follow(done <-chan int, outcomes []Outcome, total int, opts Options,
	finished func(int)) {
	tick := time.NewTicker(opts.quietFor)
	defer tick.Stop()
	progress := &progress{opts: opts, total: total,
		counts: map[string]int{}, tick: tick}
	progress.start = opts.now()
	progress.last = progress.start
	for {
		select {
		case index, more := <-done:
			if !more {
				return
			}
			progress.finished++
			progress.counts[outcomes[index].state]++
			opts.tellDecided(outcomes[index])
			finished(index)
			if progress.finished%everyFifty == count.Nothing &&
				progress.finished < total {
				progress.report()
			}
		case <-tick.C:
			quiet := opts.now().Sub(progress.last)
			if quiet >= opts.quietFor && progress.finished < total {
				progress.report()
			}
		}
	}
}

// tellDecided gives decided the line of a survivor or timeout, and
// recorded the line of any mutant.
func (asked Options) tellDecided(made Outcome) {
	if asked.recorded != nil {
		asked.recorded(made.line())
	}
	if asked.filed != nil && made.state != stoppedState {
		asked.filed(made)
	}
	if asked.decided == nil {
		return
	}
	if made.state == "survived" || made.state == "timed out" {
		asked.decided(made.line())
	}
}

// progress is how far a run has got: how many are done, by state, and
// when it started and last spoke.
type progress struct {
	opts     Options
	total    int
	finished int
	counts   map[string]int
	start    time.Time
	last     time.Time
	tick     *time.Ticker
}

// report says how far the run has got, and about how much is left at
// the pace so far. a sample may stop before every mutant has run, so
// its estimate is at most that.
func (far *progress) report() {
	elapsed := far.opts.now().Sub(far.start)
	if count.None(far.finished) {
		far.opts.say(
			"mutants: none of %d done yet, %s so far",
			far.total,
			About(elapsed),
		)
	} else {
		left := elapsed / time.Duration(far.finished)
		left *= time.Duration(far.total - far.finished)
		bound := "about"
		if far.opts.sampled {
			bound = "at most"
		}
		far.opts.say(
			"mutants: %d of %d done: killed %d, "+
				"survived %d%s; %s so far, "+
				"%s %s left",
			far.finished,
			far.total,
			far.counts["killed"],
			far.counts["survived"],
			lateOnes(far.counts["timed out"]),
			About(elapsed),
			bound,
			About(left),
		)
	}
	far.last = far.opts.now()
	far.tick.Reset(far.opts.quietFor)
}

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
