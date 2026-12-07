package mutants

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/janearc/game/internal/contain"
	"github.com/janearc/game/internal/count"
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
