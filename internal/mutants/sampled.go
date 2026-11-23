package mutants

import (
	"strconv"
	"strings"
	"time"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

// sampling is a sample over the kept mutants: each package's draw, the
// order their draws make one package after another, and a draw over the
// whole run that every outcome is recorded in too. doc/game5-mutants.md
// says how it runs.
//
// with oneDraw the whole run's draw gives the order and the stop, and
// stopped is why the run stopped, or Going. doc/game5-mscore.md says how.
type sampling struct {
	oneDraw bool
	stopped sample.Reason
	budget  sample.Budget
	letBy   map[string]string
	spent   time.Duration
	// order is the kept indices to start, and at is how far in it the
	// run has got.
	order []int
	at    int
	// in is the package of each kept index, by its place in packages.
	in       []int
	packages []drawn
	whole    *sample.Draw
}

// drawn is one package's draw, and why it stopped, or Going.
type drawn struct {
	dir  string
	draw *sample.Draw
	why  sample.Reason
}

// drawing is the sample the options ask for over the kept mutants. a
// mutant's id is its kept index, its function is its file and function,
// and its operator the kind of change it makes.
func drawing(kept []work, asked Options) *sampling {
	in, dirs := placed(kept)
	made := &sampling{budget: asked.budget, letBy: asked.letBy, in: in}
	each := make([][]sample.Mutant, len(dirs))
	for _, dir := range dirs {
		made.packages = append(made.packages, drawn{dir: dir})
	}
	var all []sample.Mutant
	for index, job := range kept {
		one := sample.Mutant{ID: strconv.Itoa(index),
			Function: job.mutant.where(),
			Operator: job.mutant.operator}
		each[in[index]] = append(each[in[index]], one)
		all = append(all, one)
	}
	var ids []string
	for at, mutants := range each {
		made.packages[at].draw = drawOf(mutants, asked.seed)
		ids = append(ids, made.packages[at].draw.Order()...)
	}
	made.whole = drawOf(all, asked.seed)
	if made.oneDraw = asked.whole; made.oneDraw {
		ids = made.whole.Order()
	}
	for _, id := range ids {
		// the id is a kept index, written by Itoa above
		index, _ := strconv.Atoi(id)
		made.order = append(made.order, index)
	}
	return made
}

// drawOf is the draw over these mutants from seed. Their ids are kept
// indices, so none is empty and none is twice, and New takes them.
func drawOf(mutants []sample.Mutant, seed uint64) *sample.Draw {
	population, _ := sample.New(mutants)
	return population.Draw(seed)
}

// next is the next mutant in the order that goes on, and false when
// there is none.
func (made *sampling) next() (int, bool) {
	for made.at < len(made.order) {
		index := made.order[made.at]
		made.at++
		if made.goes(index) {
			return index, true
		}
	}
	return count.Nothing, false
}

// goes is whether the mutant at that kept index may start: its package
// goes on, or with one draw, the run does.
func (made *sampling) goes(index int) bool {
	if made.oneDraw {
		return made.askRun() == sample.Going
	}
	return made.ask(made.in[index]) == sample.Going
}

// askRun is whether the whole run goes on, and why not, as ask is for a
// package.
func (made *sampling) askRun() sample.Reason {
	if made.stopped == sample.Going {
		made.stopped = sample.Stop(made.whole.Estimate(), made.budget,
			made.spent.Seconds())
	}
	return made.stopped
}

// ask is whether the package at that place goes on, and why not. once
// it has stopped it stays stopped, for the reason it first gave.
func (made *sampling) ask(at int) sample.Reason {
	in := &made.packages[at]
	if in.why == sample.Going {
		in.why = sample.Stop(in.draw.Estimate(), made.budget,
			made.spent.Seconds())
	}
	return in.why
}

// record counts the time a mutant took against the budget, records its
// fate in its package's draw and the whole run's, and asks whether its
// package, or with one draw the run, stops. a mutant stopped by a
// cancel has no fate.
func (made *sampling) record(index int, outcome Outcome, took time.Duration) {
	made.spent += took
	fate, ran := fateOf(outcome, made.letBy)
	if !ran {
		return
	}
	id, at := strconv.Itoa(index), made.in[index]
	// the id is known, given once, and the fate is one of the three, so
	// neither draw refuses it
	_ = made.packages[at].draw.Record(id, fate)
	_ = made.whole.Record(id, fate)
	made.goes(index)
}

// lines is each package's estimate, then the whole run's, as
// Estimate.Line says them.
func (made *sampling) lines() []string {
	var out []string
	for _, in := range made.packages {
		out = append(out, "sample: "+in.dir+": "+made.lineOf(in))
	}
	whole := made.whole.Estimate().Line(made.why())
	return append(out, "sample: the run: "+whole)
}

// lineOf is a package's estimate as Estimate.Line says it. with one draw
// a package that has not run every mutant was not stopped on, and its
// line says so in place of a reason.
func (made *sampling) lineOf(in drawn) string {
	why := made.reasonOf(in)
	if !made.oneDraw || why == sample.Every {
		return in.draw.Estimate().Line(why)
	}
	line := in.draw.Estimate().Line(sample.Going)
	return strings.Replace(line, going, notStoppedOn, count.One)
}

// going and notStoppedOn are what a package's line says while it runs,
// as Estimate.Line puts it, and what it says with one draw instead.
const (
	going        = ", running, "
	notStoppedOn = ", so far; not stopped on, "
)

// reasonOf is why a package stopped. with one draw it stopped when the
// run did, unless it ran every mutant first.
func (made *sampling) reasonOf(in drawn) sample.Reason {
	so := in.draw.Estimate()
	switch {
	case !made.oneDraw:
		return in.why
	case so.Run >= so.Total:
		return sample.Every
	}
	return made.stopped
}

// why is why the whole run stopped. with one draw it is the run's own
// stop. otherwise it is going when any package was left going, every
// mutant when every package ran every one, the budget when any stopped
// for it, and the interval otherwise.
func (made *sampling) why() sample.Reason {
	if made.oneDraw {
		return made.stopped
	}
	reasons := map[sample.Reason]int{}
	for _, in := range made.packages {
		reasons[in.why]++
	}
	switch {
	case count.Positive(reasons[sample.Going]):
		return sample.Going
	case reasons[sample.Every] == len(made.packages):
		return sample.Every
	case count.Positive(reasons[sample.Spent]):
		return sample.Spent
	}
	return sample.Interval
}
