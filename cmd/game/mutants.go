package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/lanes"
	"github.com/janearc/game/internal/mutants"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/sample"
	"github.com/janearc/puzzlemouth/pzm"
)

// mutantArgs is what game mutants is told on its line.
type mutantArgs struct {
	only, again, report string
	engine              string
	noCache             bool
	gomutants           gomutantsArgs
	// packages are the directories from the module root the run is
	// limited to, from --package, as the run's own lines name them.
	packages []string
	// newest is --again given with no path: the survivors the store
	// holds, not a report file's.
	newest  bool
	workers int
	timeout time.Duration
	bench   bool
	sampled sampleArgs
}

// againing is whether the run is to run mutants again: --again, with a
// path or without one.
func (told mutantArgs) againing() bool {
	return told.again != "" || told.newest
}

// scoring is whether the run files each package's score: a run narrowed
// by --only or --again has no package's whole score, and a bench none.
func (told mutantArgs) scoring() bool {
	return !told.bench && told.only == "" && !told.againing()
}

// sampleArgs is what game mutants is told of a sample: whether to run
// one, how narrow its interval, its budget and its seed, whether it is
// one draw over the whole run, and which of those were said.
type sampleArgs struct {
	sample, whole    bool
	within           float64
	budget           time.Duration
	seed             uint64
	budgeted, seeded bool
	withinSaid       bool
}

// mutantsAsked reads game mutants' flags from the pzm call. a word that is
// not a flag is refused.
func mutantsAsked(call pzm.Call) (mutantArgs, error) {
	told := mutantArgs{only: call.Value("only"), again: call.Value("again"),
		report: call.Value("report"), workers: defaultWorkers(),
		bench: call.On("bench"), noCache: call.On("no-cache"),
		engine: defaultMutantEngine}
	if call.Given("engine") {
		told.engine = call.Value("engine")
	}
	told.newest = call.Given("again") && told.again == ""
	if call.Given("package") {
		told.packages = call.List("package")
		if len(told.packages) == 0 {
			return told, errors.New("--package requires a directory; " +
				"use . for the module root")
		}
	}
	if word, _, said := verbWord(call.Args()); said {
		return told, fmt.Errorf(
			"mutants takes flags and nothing else; %q is not one",
			word,
		)
	}
	if call.Given("workers") {
		workers, err := strconv.Atoi(call.Value("workers"))
		if err != nil {
			return told, fmt.Errorf(
				"mutants: --workers wants a number, not %q",
				call.Value("workers"))
		}
		told.workers = workers
	}
	if call.Given("timeout") {
		timeout, err := time.ParseDuration(call.Value("timeout"))
		if err != nil {
			return told, fmt.Errorf(
				"mutants: --timeout wants a duration, not %q",
				call.Value("timeout"))
		}
		if timeout <= noTime {
			return told, errors.New(
				"mutants: --timeout wants more than nothing; " +
					"leave it out to give each package " +
					"its measured time")
		}
		told.timeout = timeout
	}
	sampled, err := sampleAsked(call)
	told.sampled = sampled
	if err != nil {
		return told, err
	}
	return told, told.engineOptions(call)
}

// sampleAsked reads the flags that shape a sample. A number that is not
// one is refused, and so is a budget less than nothing or an interval
// of no width.
func sampleAsked(call pzm.Call) (sampleArgs, error) {
	told := sampleArgs{sample: call.On("sample"), whole: call.On("whole"),
		within: sample.DefaultHalfWidth}
	if told.withinSaid = call.Given("within"); told.withinSaid {
		within, err := strconv.ParseFloat(call.Value("within"), 64)
		if err != nil || !(within > count.Nothing) {
			return told, fmt.Errorf(
				"mutants: --within wants points more than "+
					"nothing, not %q", call.Value("within"))
		}
		told.within = within
	}
	if told.budgeted = call.Given("budget"); told.budgeted {
		seconds, err := strconv.ParseFloat(call.Value("budget"), 64)
		if err != nil || seconds < count.Nothing {
			return told, fmt.Errorf(
				"mutants: --budget wants seconds, zero or "+
					"more, not %q", call.Value("budget"))
		}
		told.budget = time.Duration(seconds * float64(time.Second))
	}
	if told.seeded = call.Given("seed"); told.seeded {
		seed, err := strconv.ParseUint(call.Value("seed"), 10, 64)
		if err != nil {
			return told, fmt.Errorf(
				"mutants: --seed wants a whole number, not %q",
				call.Value("seed"))
		}
		told.seed = seed
	}
	return told, nil
}

// the defaults a mutation run takes, as picked here: as many mutants at
// once as the processors game may use, less two, each given the time
// measured for its package, and the whole run tried again at four times
// the workers when the bench estimates it.
const (
	twoWorkers   = 2 // defined here: a laptop's share, for a test
	workerMargin = 2 // defined here: processors left to the machine
	fourTimes    = 4 // defined here: a second guess
)

// defaultWorkers is how many mutants run at once with no --workers: the
// processors game may use (the Go processor count, which the dotfile's
// limit holds) less workerMargin, and one at the least.
func defaultWorkers() int {
	return max(runtime.GOMAXPROCS(count.Nothing)-workerMargin, count.One)
}

// mutate is game mutants. it runs every suite unchanged first, then each
// mutant against its package's tests, and can be interrupted. it writes the
// report where asked, files each package's score and says the verdict.
func mutate(here repo.Repo, cfg config.Config, told mutantArgs,
	call pzm.Call) (result error) {
	out := call.Out()
	opts, err := askedFor(told)
	if err != nil {
		return err
	}
	// the report gets each mutant as it finishes, so a run killed outright
	// has still left every line it finished.
	written, err := openReport(told.report)
	if err != nil {
		return err
	}
	defer func() {
		if err := written.close(); err != nil {
			result = errors.Join(result, fmt.Errorf("--report: close: %w", err))
		}
	}()
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()
	// the first interrupt stops the run and lets it say what it found.
	// a second one ends the program.
	go stopOnce(ctx, stop)
	turn := turnOf{here: here, known: lanesOf(cfg), told: told}
	held, opts, err := turn.wait(ctx, opts, written)
	if err != nil {
		return err
	}
	// the miner settles before it removes its copies, which takes long.
	// killed meanwhile the run has still left its report.
	// what is written then is not written again.
	tell := &settled{ctx: ctx, out: out, path: told.report}
	record := held.counting(written.recordOn(out))
	asked := opts.Settling(tell.settle).Deciding(decidedOn(out)).
		Blaming(here.Runner())
	pending := keyedFor(here, cfg, told)
	keep, asked, err := keepingOutcomes(pending, told, asked, os.Stderr)
	if err != nil {
		held.after(err)
		return err
	}
	defer func() { result = errors.Join(result, keep.finish(out)) }()
	found, err := mutants.Run(ctx, here.Dir(), asked.Recording(record))
	if found != nil && pending != nil && told.scoring() {
		pending.file(found.Scores(), time.Now(), os.Stderr)
	}
	stopped := errors.Is(err, context.Canceled)
	held.after(err)
	if err != nil && !stopped {
		return err
	}
	if told.bench {
		return tellBench(out, *found, told.workers, stopped)
	}
	return tell.verdict(*found, stopped)
}

// keyedFor is what the run files its outcomes and scores by, keyed now,
// before any mutant runs; nil when it files nothing. a bench runs no
// mutant.
func keyedFor(here repo.Repo, cfg config.Config,
	told mutantArgs) *mutationFiling {
	if told.bench || told.noCache {
		return nil
	}
	return beforeMutants(here.Dir(), cfg, nil, os.Stderr)
}

// askedFor is the run's options from what it was told. A bench runs the
// suites alone, and refuses a --report it would have nothing to write in.
func askedFor(told mutantArgs) (mutants.Options, error) {
	if err := sampleRefused(told); err != nil {
		return mutants.Options{}, err
	}
	opts, err := mutantOptions(
		told.only, told.again, told.workers, told.timeout,
	)
	if err != nil {
		return opts, err
	}
	opts = opts.InPackages(told.packages)
	if told.bench && told.report != "" {
		return opts, errors.New(
			"--bench runs no mutants, so there is nothing for " +
				"--report to write",
		)
	}
	if told.bench && told.newest {
		return opts, errors.New(
			"--bench runs no mutants, so there are none for " +
				"--again to run again",
		)
	}
	if told.bench {
		opts = opts.Benchmarking()
	}
	return sampleOptions(opts, told, time.Now), nil
}

// sampleRefused is why the sample flags make no sense together, before
// anything is read: what shapes a sample without one, and a sample
// beside --again or --bench. each says what to do instead.
func sampleRefused(told mutantArgs) error {
	asked := told.sampled
	shaped := asked.withinSaid || asked.budgeted || asked.seeded ||
		asked.whole
	switch {
	case !asked.sample && shaped:
		return errors.New("--within, --budget, --seed and --whole " +
			"shape a sample; add --sample to run one")
	case !asked.sample:
		return nil
	case told.againing():
		return errors.New("--sample draws the mutants to run and " +
			"--again names them; run --again alone on the " +
			"report's survivors")
	case told.bench:
		return errors.New("--bench runs no mutants, so there " +
			"is nothing to sample; run --bench alone")
	}
	return nil
}

// sampleOptions is the options running the sample asked for, if one
// was. A seed not given is taken from the clock, and the run says it.
func sampleOptions(opts mutants.Options, told mutantArgs,
	now func() time.Time) mutants.Options {
	asked := told.sampled
	if !asked.sample {
		return opts
	}
	seed := asked.seed
	if !asked.seeded {
		seed = uint64(now().UnixNano())
	}
	opts = opts.Sampling(seed, asked.within)
	if asked.budgeted {
		opts = opts.Spending(asked.budget)
	}
	if asked.whole {
		opts = opts.Whole()
	}
	return opts
}

// turnOf is a mutation run waiting for its lane: the tree, the lanes the
// config knows, and what the run was told.
type turnOf struct {
	here  repo.Repo
	known laneSet
	told  mutantArgs
}

// wait holds a mutation run until it has a mutants lane. Its report is
// made before, so a path it cannot write is refused before any wait, and
// a run that never had a lane says so in it. The run tells the queue its
// estimate once it has one.
func (turn turnOf) wait(ctx context.Context, opts mutants.Options,
	written *reportFile) (*lane, mutants.Options, error) {
	told := turn.told
	run := lanes.Mutating(turn.here.Dir(), told.workers, told.bench)
	held, err := takeLaneIn(ctx, turn.known, mutantsLane, run, os.Stderr)
	if err != nil {
		if reportErr := written.unrun(err); reportErr != nil {
			err = errors.Join(err,
				fmt.Errorf("--report: mark not run: %w", reportErr))
		}
		return nil, opts, err
	}
	opts = opts.Estimating(held.estimated).Housing(held.leaves)
	return held, opts, nil
}

// settled writes the report and tells the tally once, as the run settles.
// it holds the verdict for when the run returns.
type settled struct {
	ctx    context.Context
	out    io.Writer
	path   string
	done   bool
	result error
}

// settle writes and tells what the run found, as the run settles. the run
// is stopped when its context is done.
func (tell *settled) settle(found mutants.Report) {
	tell.done = true
	tell.result = writeAndTell(tell.out, found, tell.path,
		tell.ctx.Err() != nil)
}

// verdict is the error of the run. it is what settling gave. when the
// miner never settled it is what writing and telling what it returned
// gives.
func (tell *settled) verdict(found mutants.Report, stopped bool) error {
	if tell.done {
		return tell.result
	}
	return writeAndTell(tell.out, found, tell.path, stopped)
}

// writeAndTell writes the report where asked and then tells the tally.
// its error is the exit code, as tellMutants gives it.
func writeAndTell(out io.Writer, found mutants.Report, path string,
	stopped bool) error {
	if path != "" {
		text := reportText(found, stopped)
		err := os.WriteFile(path, []byte(text), ownerWrites)
		if err != nil {
			return err
		}
	}
	return tellMutants(out, found, stopped)
}

// noMutants is the report's one line when nothing ran and nothing was
// broken, so that a report is never empty.
const noMutants = "no mutants ran"

// reportText is the report as the file holds it, one mutant a line,
// after a line for each package that could not be run.
// the report of a stopped run says so on a line of its own before the
// mutants. it says how many were not reached and of how many.
func reportText(found mutants.Report, stopped bool) string {
	var lines []string
	for _, one := range found.Broken() {
		lines = append(lines, fmt.Sprintf("%-10s %s", "broken", one))
	}
	lines = append(lines, found.Lines()...)
	if count.None(len(lines)) {
		lines = []string{noMutants}
	}
	text := strings.Join(lines, "\n") + "\n"
	if sampled := found.Sample(); count.Positive(len(sampled)) {
		text = strings.Join(sampled, "\n") + "\n" + text
	}
	if !stopped {
		return text
	}
	outcomes := found.Outcomes()
	var unreached int
	for _, made := range outcomes {
		if made.State() == "stopped" {
			unreached++
		}
	}
	if count.None(unreached) {
		return text
	}
	return fmt.Sprintf("partial run: %d of %d mutants not reached\n",
		unreached, len(outcomes)) + text
}

// stopOnce lets the signals go once the run is done or interrupted, so
// a second interrupt ends the program.
func stopOnce(ctx context.Context, stop context.CancelFunc) {
	<-ctx.Done()
	stop()
}

// ownerWrites is the mode a report, a table or any other file game
// keeps for its owner is written with: the owner reads and writes and
// no one else does, defined as 0600 in sys/stat.h's bits.
const ownerWrites = 0o600

// quietFor is how long a run may go without a word, defined by the docs
// as thirty seconds.
const quietFor = 30 * time.Second

// mutantOptions reads flags into run options and writes progress to stderr.
func mutantOptions(
	only, again string,
	workers int,
	timeout time.Duration,
) (mutants.Options, error) {
	procs := procsInForce
	if procs == "" {
		procs = os.Getenv(procsName)
	}
	opts := mutants.Ask(workers, timeout).Nowed(time.Now).
		QuietAfter(quietFor).Writing(mutants.Disk()).
		Holding(procs)
	if !count.Positive(workers) {
		return opts, errors.New("--workers wants one or more")
	}
	if timeout < noTime {
		return opts, errors.New("--timeout wants more than nothing")
	}
	if only != "" {
		re, err := regexp.Compile(only)
		if err != nil {
			return opts, fmt.Errorf("--only: %v", err)
		}
		opts = opts.OnlyWhere(re)
	}
	if again != "" {
		text, err := os.ReadFile(again)
		if err != nil {
			return opts, err
		}
		again := mutants.ParseAgain(string(text))
		opts = opts.OnlyAgain(again)
	}
	place, err := chosenPlace()
	if err != nil {
		return opts, err
	}
	return opts.Placing(place).Telling(toStderr), nil
}

// unmeasured is the folders Xcode does not instrument sources under.
// they are the per-user temp folders the system gives every login.
// the system names them /var/folders and /private/var/folders.
//
// tests of Xcode projects measure nothing in a copy under them and fail.
// this was found by running cmd/game's suite in copies there and
// elsewhere.
var unmeasured = []string{"/var/folders", "/private/var/folders"}

// measured says whether Xcode's coverage works on sources in the folder.
// it does in any folder but the unmeasured ones and an empty name.
// the name /var/foldersnot begins like one of them but is another folder.
func measured(dir string) bool {
	if dir == "" {
		return false
	}
	for _, folder := range unmeasured {
		if dir == folder || strings.HasPrefix(dir, folder+"/") {
			return false
		}
	}
	return true
}

// chosenPlace is the folder game mutants makes its copies of the tree in.
// it is the user's own temp folder setting when that names a folder where
// Xcode's coverage works. whoever set it chose.
//
// otherwise it is game/mutants in the user's cache folder
// (~/Library/Caches on macOS). the system's temp folder is one Xcode does
// not measure. the suite of a project with Xcode tests fails in a copy
// there.
//
// the run makes the folder. it makes a folder of its own in it for the
// copies. it removes that when it ends, stopped or not.
func chosenPlace() (string, error) {
	if tmp := os.Getenv("TMPDIR"); measured(tmp) {
		return tmp, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("where to make the copies of the tree: "+
			"%v; set TMPDIR to a folder under your home", err)
	}
	return filepath.Join(cache, "game", "mutants"), nil
}

// tellBench prints what the unchanged suites cost and the most the run
// could take. it gives each package, then all of them. it fails when a
// suite could not be run. it fails for a stale line. it fails when the
// run was interrupted, and the figures are then partial.
func tellBench(
	out io.Writer, found mutants.Report, workers int, stopped bool,
) error {
	suites := slices.Clone(found.Suites())
	slices.SortFunc(suites, dearestFirst)
	fmt.Fprintln(
		out,
		"bench: each suite unchanged, and the most its mutants cost:",
	)
	for _, suite := range suites {
		fmt.Fprintf(
			out,
			"  %-28s %5d mutants  suite %7s  at most %s alone\n",
			suite.Dir(),
			suite.Mutants(),
			mutants.About(suite.Took()),
			mutants.About(suite.Alone()),
		)
	}
	broken := found.Broken()
	for _, one := range broken {
		fmt.Fprintf(out, "  broken: %s\n", one)
	}
	tellWarnings(out, found.Warnings())
	stale := found.Stale()
	tellStale(out, found)
	if stopped {
		fmt.Fprintln(out,
			"bench: stopped before every suite ran; partial")
	}
	more := fourTimes * workers
	atAsked := mutants.About(found.Estimate(workers))
	atMore := mutants.About(found.Estimate(more))
	fmt.Fprintf(out, "bench: at most about %s at %d workers; %s at %d\n",
		atAsked, workers, atMore, more)
	return mutantsVerdict(len(broken), len(stale), nil, stopped)
}

// tellWarnings writes on out what reading the reasons had to say. none
// of it fails the run.
func tellWarnings(out io.Writer, warnings []string) {
	for _, said := range warnings {
		fmt.Fprintf(out, "warning: %s\n", said)
	}
}

// tellStale writes on out the reasons the source has moved on from, each
// with the file it was read from.
func tellStale(out io.Writer, found mutants.Report) {
	for _, name := range found.Stale() {
		fmt.Fprintf(
			out,
			"stale: %s names a change the source no longer "+
				"has: %s\n",
			found.StaleIn(name),
			name,
		)
	}
}

// tellMutants writes on out what could not be run, what survived and what
// timed out. then it writes the tally. its error is the exit code. any of
// those sets it, and so do a stale line and a stopped run.
func tellMutants(
	out io.Writer, found mutants.Report, stopped bool,
) error {
	tellWarnings(out, found.Warnings())
	for _, pkg := range found.Untested() {
		fmt.Fprintf(out, "untested: %s has source and no tests\n", pkg)
	}
	broken := found.Broken()
	for _, one := range broken {
		fmt.Fprintf(out, "broken: %s; nothing of it was run\n", one)
	}
	stale := found.Stale()
	tellStale(out, found)
	outcomes := found.Outcomes()
	counts := map[string]int{}
	for _, made := range outcomes {
		counts[made.State()]++
		if made.State() == "broken" {
			fmt.Fprintf(out, "broken: %s: %s\n",
				made.Mutant().Name(), made.Failing())
		}
	}
	for _, made := range outcomes {
		if made.State() == "survived" {
			fmt.Fprintf(out, "survived: %s\n", where(made.Mutant()))
		}
	}
	for _, made := range outcomes {
		if made.State() == "timed out" {
			fmt.Fprintf(out, "timed out: %s\n",
				where(made.Mutant()))
		}
	}
	ran := len(outcomes) - counts["stopped"]
	fmt.Fprintf(
		out,
		"mutants: %d run; killed %d (%d by timeout), survived %d, "+
			"equivalent %d, would not build %d\n",
		ran,
		counts["killed"]+counts["timed out"],
		counts["timed out"],
		counts["survived"],
		counts["equivalent"],
		counts["unbuildable"],
	)
	for _, line := range found.Sample() {
		fmt.Fprintln(out, line)
	}
	return mutantsVerdict(len(broken), len(stale), counts, stopped)
}

// where is a mutant as the report places it: file, line and name.
func where(mutant mutants.Mutant) string {
	return fmt.Sprintf("%s:%d %s", mutant.File(), mutant.Line(),
		mutant.Name())
}

// mutantsVerdict returns the error with all reasons in one line. it is
// given the packages that could not be run and the stale lines of
// .mutants, as counts. it is given the outcomes tallied by state. stopped
// means the run was interrupted, which is a reason before anything ran.
func mutantsVerdict(broken, stale int, counts map[string]int,
	stopped bool) error {
	var reasons []string
	broken += counts["broken"]
	if count.Positive(broken) {
		reasons = append(reasons, fmt.Sprintf(
			"%d could not be run, so nothing is known there",
			broken,
		))
	}
	if survivors := counts["survived"]; count.Positive(survivors) {
		reasons = append(reasons, fmt.Sprintf(
			"%d survived: each wants a test that fails on it, "+
				"or a line in .mutants saying why the change "+
				"makes no difference",
			survivors,
		))
	}
	if count.Positive(stale) {
		reasons = append(reasons, fmt.Sprintf(
			"%d stale lines in .mutants", stale))
	}
	switch {
	case count.Positive(counts["stopped"]):
		reasons = append(reasons, fmt.Sprintf(
			"stopped with %d not run",
			counts["stopped"],
		))
	case stopped:
		reasons = append(reasons, "the run was interrupted")
	}
	if count.None(len(reasons)) {
		return nil
	}
	return errors.New(strings.Join(reasons, "; "))
}

// noTime is no duration at all.
var noTime time.Duration

// toStderr says one line on stderr, where the run's progress goes.
func toStderr(said string) {
	fmt.Fprintln(os.Stderr, said)
}

// dearestFirst orders suites by what their mutants would cost alone,
// the dearest first, as slices.SortFunc asks.
func dearestFirst(one, other mutants.Suite) int {
	return cmp.Compare(other.Alone(), one.Alone())
}

// runningLine is the report's first line while its run goes on. The
// whole report replaces it when the run settles. ParseAgain reads only
// survived lines, so --again can take a report a run left when it was
// killed.
const runningLine = "running: each mutant is written here as it " +
	"finishes; the whole report replaces this when the run ends"

// reportFile is the report a run writes to as it goes. Its file is nil
// when no report was asked for.
type reportFile struct {
	file *os.File
	// failed is the first error writing to the file. Once there is one,
	// the run says it and writes nothing more to the file.
	failed error
}

// openReport makes the report at path, empty but for runningLine, before
// any mutant runs. It refuses a path it cannot write to, so a run does
// not find that out at its end. No path asks for no report.
func openReport(path string) (*reportFile, error) {
	if path == "" {
		return &reportFile{}, nil
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY,
		ownerWrites)
	if err != nil {
		return nil, fmt.Errorf("--report: %w", err)
	}
	if _, err := fmt.Fprintln(file, runningLine); err != nil {
		return nil, fmt.Errorf("--report: %w", errors.Join(err, file.Close()))
	}
	return &reportFile{file: file}, nil
}

// unrun puts in place of the report's first line why no mutant ran, so
// a report left by a run that never had a lane does not say it is
// running.
//
// With no report asked for there is no file, and the file's own methods
// refuse to write. So does a file that cannot be written, which was said
// to be so already.
func (written *reportFile) unrun(why error) error {
	if written.file == nil {
		return nil
	}
	line := fmt.Sprintf("not run: %v\n", why)
	if err := written.file.Truncate(int64(count.Nothing)); err != nil {
		return err
	}
	_, err := written.file.WriteAt([]byte(line), int64(count.Nothing))
	return err
}

// close closes the report's file, if it has one.
func (written *reportFile) close() error {
	if written.file != nil {
		return written.file.Close()
	}
	return nil
}

// recordOn writes every finished mutant's line to the report as it
// comes, killed ones too. The first write that fails is said on out,
// once, and the run goes on without the file.
func (written *reportFile) recordOn(out io.Writer) func(string) {
	return recorder{out: out, written: written}.record
}

// recorder writes finished lines to a report, and says on out when it
// cannot.
type recorder struct {
	out     io.Writer
	written *reportFile
}

// record writes one line to the report.
func (to recorder) record(line string) {
	written := to.written
	if written.file == nil || written.failed != nil {
		return
	}
	if _, err := fmt.Fprintln(written.file, line); err != nil {
		written.failed = err
		fmt.Fprintf(to.out, "the report stopped being written as the "+
			"run went: %v\n", err)
	}
}

// decidedOn says each decided survivor on out as it comes.
func decidedOn(out io.Writer) func(string) {
	return decidedLines{out: out}.say
}

// decidedLines is where decided lines are said.
type decidedLines struct {
	out io.Writer
}

// say says one line.
func (to decidedLines) say(line string) {
	fmt.Fprintln(to.out, line)
}
