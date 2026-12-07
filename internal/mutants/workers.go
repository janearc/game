package mutants

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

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
