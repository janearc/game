package mutants

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/janearc/puzzlemouth/numbers"
	"pgregory.net/rapid"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sample"
)

// numberHeld is a number the tests are held to, by its name in
// testdata/numbers.yaml, as held is for the tests outside the package.
func numberHeld(test *testing.T, name string) float64 {
	test.Helper()
	raw, err := os.ReadFile("testdata/numbers.yaml")
	if err != nil {
		test.Fatal(err)
	}
	from, err := numbers.Read("testdata/numbers.yaml", raw)
	if err != nil {
		test.Fatal(err)
	}
	number, err := from.Get(name)
	if err != nil {
		test.Fatal(err)
	}
	return number.Value()
}

// drawing's kinds of change, as a drawn mutant is given one.
var kinds = [][2]string{{"+", "-"}, {"<", ">"}, {"x", "y"}}

// the states a drawn mutant may end in: every one that ran, and stopped,
// which a cancel gives a mutant that did not.
var states = []string{"killed", "survived", "timed out", "unbuildable",
	"broken", "equivalent"}

const cancelled = "stopped"

// paceProperty is what the pace properties draw from: made-up kept
// mutants over a few packages, each with an outcome, and a run of
// workers that finish in any order. no go test is run.
type paceProperty struct {
	mostMutants, mostPackages, mostWorkers int
	mostMillis, mostSeconds                int
	narrow, widest                         float64
}

// paceHeld is the property's numbers, as testdata/numbers.yaml holds
// them.
func paceHeld(t *testing.T) paceProperty {
	t.Helper()
	return paceProperty{
		mostMutants:  int(numberHeld(t, "drawn-most-mutants")),
		mostPackages: int(numberHeld(t, "drawn-most-packages")),
		mostWorkers:  int(numberHeld(t, "drawn-most-workers")),
		mostMillis:   int(numberHeld(t, "drawn-most-took-millis")),
		mostSeconds:  int(numberHeld(t, "drawn-most-budget-seconds")),
		narrow:       numberHeld(t, "sample-narrow-points"),
		widest:       numberHeld(t, "drawn-widest-points"),
	}
}

// kept draws the kept mutants: one to the most, each in one of a few
// packages, in a function and of a kind of change. its line is its
// place, so no two have one name.
func (prop paceProperty) kept(t *rapid.T) []work {
	many := rapid.IntRange(count.One, prop.mostMutants).Draw(t, "mutants")
	dirs := rapid.IntRange(count.One, prop.mostPackages).Draw(t, "dirs")
	var kept []work
	for at := range many {
		dir := fmt.Sprintf("p%d", rapid.IntRange(count.Nothing,
			count.Last(dirs)).Draw(t, "dir"))
		function := fmt.Sprintf("F%d", rapid.IntRange(count.Nothing,
			count.Last(dirs)).Draw(t, "function"))
		kind := rapid.SampledFrom(kinds).Draw(t, "kind")
		made := NewMutant(dir+"/x.go", function, at+count.One, kind[count.First],
			kind[count.One], nil)
		made.operator = kind[count.First] + kind[count.One]
		kept = append(kept, work{made, pkg{dir: dir}})
	}
	return kept
}

// ending is what became of each kept mutant, and the reasons that let
// some survivors by.
type ending struct {
	outcomes []Outcome
	letBy    map[string]string
}

// ends draws what became of each, a cancel among them if cancel is true.
func (prop paceProperty) ends(t *rapid.T, kept []work, cancel bool) ending {
	made := ending{letBy: map[string]string{}}
	for _, job := range kept {
		state := rapid.SampledFrom(states).Draw(t, "state")
		if cancel && rapid.Bool().Draw(t, "cancelled") {
			state = cancelled
		}
		made.outcomes = append(made.outcomes,
			NewOutcome(job.mutant, state, ""))
		if rapid.Bool().Draw(t, "let by") {
			made.letBy[job.mutant.Name()] = "why"
		}
	}
	return made
}

// took draws how long a mutant ran.
func (prop paceProperty) took(t *rapid.T) time.Duration {
	millis := rapid.IntRange(count.Nothing, prop.mostMillis).Draw(t, "took")
	return time.Duration(millis) * time.Millisecond
}

// asks draws a sample's options: a seed, an interval at least as wide
// as narrow, maybe a budget of seconds, and maybe the whole run as one
// draw.
func (prop paceProperty) asks(t *rapid.T, letBy map[string]string) Options {
	asked := Options{letBy: letBy}.Sampling(rapid.Uint64().Draw(t, "seed"),
		rapid.Float64Range(prop.narrow, prop.widest).Draw(t, "within"))
	seconds := rapid.IntRange(count.Nothing, prop.mostSeconds).
		Draw(t, "budget")
	if count.Positive(seconds) {
		asked = asked.Spending(time.Duration(seconds) * time.Second)
	}
	if rapid.Bool().Draw(t, "whole") {
		asked = asked.Whole()
	}
	return asked
}

// running is a run's workers over a pace: mutants are handed out while
// a worker is free, and the one that finishes next is any of those out.
type handing struct {
	prop     paceProperty
	pace     pace
	ending   ending
	workers  int
	before   func(index int)
	after    func()
	handed   []int
	pending  []int
	finished []int
}

// through runs it to its end: the workers are kept busy and finish in
// an order the property draws.
func (run *handing) through(t *rapid.T) {
	for {
		for len(run.pending) < run.workers {
			index, more := run.pace.next()
			if !more {
				break
			}
			if run.before != nil {
				run.before(index)
			}
			run.handed = append(run.handed, index)
			run.pending = append(run.pending, index)
		}
		if count.None(len(run.pending)) {
			return
		}
		pick := rapid.IntRange(count.Nothing, count.Last(len(run.pending))).
			Draw(t, "finishes")
		index := run.pending[pick]
		run.pending = slices.Delete(run.pending, pick, pick+count.One)
		run.finished = append(run.finished, index)
		run.pace.record(index, run.ending.outcomes[index],
			run.prop.took(t))
		if run.after != nil {
			run.after()
		}
	}
}

// workers draws how many workers there are.
func (prop paceProperty) workersOf(t *rapid.T) int {
	return rapid.IntRange(count.One, prop.mostWorkers).Draw(t, "workers")
}

// tally is what a package's mutants came to, counted from the outcomes
// and the reasons directly, not by a pace.
type tally struct{ killed, survived, run, total int }

// tallies is the tally of each package, by its directory.
func tallies(kept []work, made ending) map[string]tally {
	out := map[string]tally{}
	for index, job := range kept {
		in := out[job.in.dir]
		in.total++
		switch state := made.outcomes[index].state; {
		case state == cancelled:
		case state == "killed" || state == "timed out":
			in.run, in.killed = in.run+count.One, in.killed+count.One
		case state == "survived" &&
			made.letBy[job.mutant.Name()] == "":
			in.run, in.survived = in.run+count.One, in.survived+count.One
		default:
			in.run++
		}
		out[job.in.dir] = in
	}
	return out
}

// pacer is how a property gets the pace it is about: from the kept
// mutants and the options. the sample is given too, when there is one,
// for the property to ask what it has said.
type pacer func(kept []work, asked Options) (pace, *sampling)

// theCensus is the census pace.
func theCensus(kept []work, asked Options) (pace, *sampling) {
	return counting(kept, asked.letBy), nil
}

// aSample is the sample pace.
func aSample(kept []work, asked Options) (pace, *sampling) {
	made := drawing(kept, asked)
	return made, made
}

// countsProperty is the property that a pace that runs every mutant ends
// with the census's counts, whatever order the outcomes were recorded
// in. violation is what is wrong, or nothing.
func (prop paceProperty) countsViolation(t *rapid.T, by pacer) string {
	kept := prop.kept(t)
	made := prop.ends(t, kept, false)
	asked := prop.asks(t, made.letBy)
	// a budget no partial run meets, and no seconds to spend
	asked.budget = sample.Budget{HalfWidth: prop.narrow}
	pace, _ := by(kept, asked)
	run := &handing{prop: prop, pace: pace, ending: made,
		workers: prop.workersOf(t)}
	run.through(t)
	want := tallies(kept, made)
	for _, score := range pace.scores() {
		got := tally{score.made.Killed, score.made.Survived,
			score.made.Run, score.made.Total}
		if got != want[score.dir] {
			return fmt.Sprintf("%s: counted %+v, want %+v, finished %v",
				score.dir, got, want[score.dir], run.finished)
		}
		if said := notExact(score); said != "" {
			return said
		}
	}
	return ""
}

// the census, and a sample that never stops, ended with the same
// counts whatever order the outcomes came in.
func TestEveryMutantRunEndsWithTheCensusCounts(t *testing.T) {
	prop := paceHeld(t)
	rapid.Check(t, func(t *rapid.T) {
		for _, by := range []pacer{theCensus, aSample} {
			if said := prop.countsViolation(t, by); said != "" {
				t.Fatal(said)
			}
		}
	})
}

// TestALossyPaceBreaksTheCountsProperty is the anti-test: a copy of the
// census that forgets some outcomes does not end with the census's
// counts, and the property says so.
func TestALossyPaceBreaksTheCountsProperty(t *testing.T) {
	prop := paceHeld(t)
	lossy := func(kept []work, asked Options) (pace, *sampling) {
		return &forgetting{counting(kept, asked.letBy)}, nil
	}
	seen := false
	rapid.Check(t, func(t *rapid.T) {
		if prop.countsViolation(t, lossy) != "" {
			seen = true
		}
	})
	if !seen {
		t.Error("a census that forgets outcomes ended with the counts")
	}
}

// forgetting is a census that drops the outcome of every odd mutant.
type forgetting struct{ *census }

// record drops an odd index.
func (lost *forgetting) record(index int, made Outcome,
	took time.Duration) {
	if index%2 == count.Nothing {
		lost.census.record(index, made, took)
	}
}

// stoppedAt watches a sample for what it has said: which packages have
// stopped, and whether the run has.
type stoppedAt struct {
	made     *sampling
	package_ map[int]bool
	run      bool
}

// look asks the sample what it says now, and remembers a stop.
func (seen *stoppedAt) look() {
	if seen.made.oneDraw {
		seen.run = seen.run || seen.made.askRun() != sample.Going
		return
	}
	for at := range seen.made.packages {
		if seen.made.ask(at) != sample.Going {
			seen.package_[at] = true
		}
	}
}

// stopped is whether the mutant's package has said stop, or with one
// draw the run has.
func (seen *stoppedAt) stopped(index int) bool {
	if seen.made.oneDraw {
		return seen.run
	}
	return seen.package_[seen.made.in[index]]
}

// handsViolation is the property that a sample never hands out one
// mutant twice, and never one after it said stop for its package, or
// for the run with one draw. violation is what is wrong, or nothing.
func (prop paceProperty) handsViolation(t *rapid.T, by pacer) string {
	kept := prop.kept(t)
	made := prop.ends(t, kept, true)
	pace, drawn := by(kept, prop.asks(t, made.letBy))
	seen := &stoppedAt{made: drawn, package_: map[int]bool{}}
	was := map[int]bool{}
	said := ""
	run := &handing{prop: prop, pace: pace, ending: made,
		workers: prop.workersOf(t)}
	run.before = func(index int) {
		switch {
		case said != "":
		case was[index]:
			said = fmt.Sprintf("mutant %d handed twice", index)
		case seen.stopped(index):
			said = fmt.Sprintf("mutant %d handed after its stop", index)
		}
		was[index] = true
	}
	// each hand is asked after the look: the sample says what it said
	// before the mutant was given
	hands := &looking{pace: pace, seen: seen}
	run.pace = hands
	run.after = seen.look
	run.through(t)
	return said
}

// looking is a pace that is looked at before each hand, so what a
// sample has said is known when it hands out a mutant.
type looking struct {
	pace
	seen *stoppedAt
}

// next looks, then hands.
func (watched *looking) next() (int, bool) {
	watched.seen.look()
	return watched.pace.next()
}

// a sample hands out no mutant twice and none after its package, or
// with one draw its run, has said stop.
func TestASampleHandsNoMutantTwiceNorAfterItsStop(t *testing.T) {
	prop := paceHeld(t)
	rapid.Check(t, func(t *rapid.T) {
		if said := prop.handsViolation(t, aSample); said != "" {
			t.Fatal(said)
		}
	})
}

// repeating is a sample that hands each mutant out a second time.
type repeating struct {
	*sampling
	again []int
}

// next hands the mutant before again, once.
func (twice *repeating) next() (int, bool) {
	if count.Positive(len(twice.again)) {
		index := twice.again[count.First]
		twice.again = twice.again[count.One:]
		return index, true
	}
	index, more := twice.sampling.next()
	if more {
		twice.again = append(twice.again, index)
	}
	return index, more
}

// deaf is a sample that hands out its order and never listens to a
// stop.
type deaf struct{ *sampling }

// next is the next in the order, stopped or not.
func (ignoring *deaf) next() (int, bool) {
	if ignoring.at >= len(ignoring.order) {
		return count.Nothing, false
	}
	index := ignoring.order[ignoring.at]
	ignoring.at++
	return index, true
}

// TestASampleThatRepeatsOrIgnoresAStopBreaksTheHandsProperty is the
// anti-test: a copy that hands a mutant twice, and a copy that hands
// them on after its stop, each fail the property.
func TestASampleThatRepeatsOrIgnoresAStopBreaksTheHandsProperty(t *testing.T) {
	prop := paceHeld(t)
	for name, broken := range map[string]pacer{
		"twice": func(kept []work, asked Options) (pace, *sampling) {
			made := drawing(kept, asked)
			return &repeating{sampling: made}, made
		},
		"deaf": func(kept []work, asked Options) (pace, *sampling) {
			made := drawing(kept, asked)
			return &deaf{made}, made
		},
	} {
		seen := false
		rapid.Check(t, func(t *rapid.T) {
			if prop.handsViolation(t, broken) != "" {
				seen = true
			}
		})
		if !seen {
			t.Errorf("a sample that hands %s kept the property", name)
		}
	}
}

// listingViolation is the property that the census hands out every
// mutant exactly once, in listing order, whatever the workers.
func (prop paceProperty) listingViolation(t *rapid.T, by pacer) string {
	kept := prop.kept(t)
	made := prop.ends(t, kept, true)
	pace, _ := by(kept, Options{letBy: made.letBy})
	run := &handing{prop: prop, pace: pace, ending: made,
		workers: prop.workersOf(t)}
	run.through(t)
	var want []int
	for index := range kept {
		want = append(want, index)
	}
	if !slices.Equal(run.handed, want) {
		return fmt.Sprintf("handed %v, want %v", run.handed, want)
	}
	return ""
}

// the census hands out every mutant once, in listing order, at any
// number of workers.
func TestTheCensusHandsEveryMutantOnceInListingOrder(t *testing.T) {
	prop := paceHeld(t)
	rapid.Check(t, func(t *rapid.T) {
		if said := prop.listingViolation(t, theCensus); said != "" {
			t.Fatal(said)
		}
	})
}

// backwards is a census that hands the mutants last first.
type backwards struct {
	*census
}

// next is the census's next, counted from the end.
func (reversed backwards) next() (int, bool) {
	index, more := reversed.census.next()
	return count.Last(reversed.total) - index, more
}

// TestACensusInAnotherOrderBreaksTheListingProperty is the anti-test: a
// copy that hands the mutants backwards fails the property whenever
// there are two or more.
func TestACensusInAnotherOrderBreaksTheListingProperty(t *testing.T) {
	prop := paceHeld(t)
	reversed := func(kept []work, asked Options) (pace, *sampling) {
		return &backwards{counting(kept, asked.letBy)}, nil
	}
	seen := false
	rapid.Check(t, func(t *rapid.T) {
		if prop.listingViolation(t, reversed) != "" {
			seen = true
		}
	})
	if !seen {
		t.Error("a census that hands them backwards kept the property")
	}
}

// scoresViolation is the property that a score filed for a package never
// has more run than total, a low above the score or a high below it,
// at any point in a run, census or sample.
func (prop paceProperty) scoresViolation(t *rapid.T, by pacer,
	tamper func(*Score)) string {
	kept := prop.kept(t)
	made := prop.ends(t, kept, true)
	asked := prop.asks(t, made.letBy)
	pace, _ := by(kept, asked)
	said := ""
	filed := func() {
		for _, score := range pace.scores() {
			if tamper != nil {
				tamper(&score)
			}
			in := score.made
			if said == "" && (in.Run > in.Total || in.Low > in.Score ||
				in.High < in.Score) {
				said = fmt.Sprintf("%s: %+v", score.dir, in)
			}
		}
	}
	run := &handing{prop: prop, pace: pace, ending: made,
		workers: prop.workersOf(t), after: filed}
	filed()
	run.through(t)
	return said
}

// whatever is recorded and in what order, a score filed for a package
// keeps its run within its total and its score within its interval.
func TestAScoreFiledStaysWithinItsBounds(t *testing.T) {
	prop := paceHeld(t)
	rapid.Check(t, func(t *rapid.T) {
		for _, by := range []pacer{theCensus, aSample} {
			if said := prop.scoresViolation(t, by, nil); said != "" {
				t.Fatal(said)
			}
		}
	})
}

// TestAScoreOutOfBoundsBreaksTheScoreProperty is the anti-test: a score
// with more run than total, one with a low above its score and one
// with a high below it each fail the property.
func TestAScoreOutOfBoundsBreaksTheScoreProperty(t *testing.T) {
	prop := paceHeld(t)
	for name, tamper := range map[string]func(*Score){
		"run past total": func(score *Score) {
			score.made.Run = score.made.Total + count.One
		},
		"low above score": func(score *Score) {
			score.made.Low = score.made.Score + count.One
		},
		"high below score": func(score *Score) {
			score.made.High = score.made.Score - count.One
		},
	} {
		for kind, by := range map[string]pacer{"census": theCensus,
			"sample": aSample} {
			seen := false
			rapid.Check(t, func(t *rapid.T) {
				if prop.scoresViolation(t, by, tamper) != "" {
					seen = true
				}
			})
			if !seen {
				t.Errorf("a %s score with %s kept the property", kind, name)
			}
		}
	}
}

// notExact is what is wrong with a package's score when every mutant
// ran: it is exact, its low and high the score, or there is nothing to
// say when nothing was killed or survived.
func notExact(score Score) string {
	counted := score.made.Killed + score.made.Survived
	if count.None(counted) {
		return ""
	}
	exact := float64(score.made.Killed) / float64(counted) * hundred
	if score.made.Score != exact || score.made.Low != exact ||
		score.made.High != exact {
		return fmt.Sprintf("%s: %+v is not exact %v", score.dir,
			score.made, exact)
	}
	return ""
}
